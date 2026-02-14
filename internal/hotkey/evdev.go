package hotkey

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const evKey = 0x01
const activationDebounce = 120 * time.Millisecond

var errXInputUnavailable = errors.New("xinput backend unavailable")
var errEvdevUnavailable = errors.New("evdev backend unavailable")

type inputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

type Watcher struct {
	binding keyBinding
}

type openedInput struct {
	path string
	file *os.File
}

type keyBinding struct {
	trigger      uint16
	requirements []keyRequirement
}

type keyRequirement struct {
	anyOf []uint16
}

func New(key string) (*Watcher, error) {
	binding, err := parseBinding(key)
	if err != nil {
		return nil, err
	}
	return &Watcher{binding: binding}, nil
}

func (w *Watcher) Watch(ctx context.Context, out chan<- struct{}) error {
	debug := strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_DEBUG")) != ""
	forceBackend := strings.ToLower(strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_BACKEND")))

	switch forceBackend {
	case "evdev":
		return w.watchEvdev(ctx, out)
	case "xinput":
		return w.watchXInput(ctx, out)
	}

	// Default to xinput because it follows the active X session and tends to
	// behave more consistently for desktop hotkeys; evdev remains fallback.
	if err := w.watchXInput(ctx, out); err == nil {
		return nil
	} else if !errors.Is(err, errXInputUnavailable) {
		return err
	} else if debug {
		fmt.Fprintf(os.Stderr, "hotkey debug: xinput unavailable, falling back to evdev (%v)\n", err)
	}

	return w.watchEvdev(ctx, out)
}

func (w *Watcher) watchEvdev(ctx context.Context, out chan<- struct{}) error {
	debug := strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_DEBUG")) != ""
	debugAll := debug || strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_DEBUG_ALL")) != ""

	paths, err := filepath.Glob("/dev/input/event*")
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("%w: no /dev/input/event* devices found", errEvdevUnavailable)
	}

	inputs := make([]openedInput, 0, len(paths))
	selectedPaths := make([]string, 0, len(paths))
	for _, path := range paths {
		supports, err := deviceSupportsBinding(path, w.binding)
		if err != nil {
			if debug {
				fmt.Fprintf(os.Stderr, "hotkey debug: skipping %s (capability check failed: %v)\n", path, err)
			}
			continue
		}
		if !supports {
			continue
		}
		selectedPaths = append(selectedPaths, path)
	}
	if len(selectedPaths) == 0 {
		return fmt.Errorf("%w: no keyboard devices matched the configured hotkey", errEvdevUnavailable)
	}

	for _, path := range selectedPaths {
		f, err := os.Open(path)
		if err != nil {
			if debug {
				fmt.Fprintf(os.Stderr, "hotkey debug: unable to open %s: %v\n", path, err)
			}
			continue
		}
		if debug {
			fmt.Fprintf(os.Stderr, "hotkey debug: watching %s\n", path)
		}
		inputs = append(inputs, openedInput{path: path, file: f})
	}
	if len(inputs) == 0 {
		return fmt.Errorf("%w: unable to read keyboard devices (add user to input group)", errEvdevUnavailable)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, len(inputs))
	var stateMu sync.Mutex
	pressedCount := map[uint16]int{}
	var lastActivation time.Time
	comboActive := false

	for _, in := range inputs {
		wg.Add(1)
		go func(path string, file *os.File) {
			defer wg.Done()
			for {
				var event inputEvent
				err := binary.Read(file, binary.LittleEndian, &event)
				if err != nil {
					if err == io.EOF {
						return
					}
					errCh <- err
					return
				}

				if event.Type != evKey {
					continue
				}
				if debugAll {
					fmt.Fprintf(os.Stderr, "hotkey debug all: %s code=%d value=%d\n", path, event.Code, event.Value)
				}
				if event.Value == 2 {
					continue
				}

				stateMu.Lock()
				if event.Value == 1 {
					pressedCount[event.Code]++
				} else if event.Value == 0 {
					if pressedCount[event.Code] > 0 {
						pressedCount[event.Code]--
						if pressedCount[event.Code] == 0 {
							delete(pressedCount, event.Code)
						}
					}
				}

				nowActive := pressedCount[w.binding.trigger] > 0 &&
					requirementsMet(w.binding.requirements, pressedCount)
				activate := nowActive && !comboActive
				comboActive = nowActive

				if debug && isBindingCode(w.binding, event.Code) {
					fmt.Fprintf(
						os.Stderr,
						"hotkey debug: code=%d value=%d trigger_down=%t combo_active=%t activate=%t\n",
						event.Code,
						event.Value,
						pressedCount[w.binding.trigger] > 0,
						nowActive,
						activate,
					)
				}

				if activate {
					now := time.Now()
					if !lastActivation.IsZero() && now.Sub(lastActivation) < activationDebounce {
						activate = false
					} else {
						lastActivation = now
					}
				}
				stateMu.Unlock()

				if !activate {
					continue
				}

				select {
				case out <- struct{}{}:
				case <-ctx.Done():
					return
				default:
					// Drop if the receiver is busy to keep input readers responsive.
				}
			}
		}(in.path, in.file)
	}

	select {
	case <-ctx.Done():
		for _, in := range inputs {
			_ = in.file.Close()
		}
		wg.Wait()
		return nil
	case err := <-errCh:
		for _, in := range inputs {
			_ = in.file.Close()
		}
		wg.Wait()
		return err
	}
}

func (w *Watcher) watchXInput(ctx context.Context, out chan<- struct{}) error {
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" {
		return fmt.Errorf("%w: DISPLAY is empty", errXInputUnavailable)
	}
	if _, err := exec.LookPath("xinput"); err != nil {
		return fmt.Errorf("%w: xinput not found in PATH", errXInputUnavailable)
	}

	debug := strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_DEBUG")) != ""

	deviceID, err := findKeyboardDeviceID()
	if err != nil {
		if debug {
			fmt.Fprintf(os.Stderr, "hotkey debug: no concrete xinput keyboard id found, falling back to xi2 root (%v)\n", err)
		}
		return w.watchXInputXI2Root(ctx, out)
	}

	if err := w.watchXInputByDeviceID(ctx, out, deviceID); err == nil {
		return nil
	} else if debug {
		fmt.Fprintf(os.Stderr, "hotkey debug: xinput test id=%d failed, falling back to xi2 root (%v)\n", deviceID, err)
	}

	return w.watchXInputXI2Root(ctx, out)
}

func (w *Watcher) watchXInputByDeviceID(ctx context.Context, out chan<- struct{}, deviceID int) error {
	debug := strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_DEBUG")) != ""
	cmd := exec.CommandContext(ctx, "xinput", "test", strconv.Itoa(deviceID))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%w: %v", errXInputUnavailable, err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", errXInputUnavailable, err)
	}

	if debug {
		fmt.Fprintf(os.Stderr, "hotkey debug: using xinput backend on keyboard id=%d\n", deviceID)
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 256), 64*1024)
	pressedCount := map[int]int{}
	var lastActivation time.Time
	comboActive := false
	var tail []string

	for scanner.Scan() {
		line := scanner.Text()
		tail = appendTail(tail, strings.TrimSpace(line), 8)

		code, eventKind, ok := parseXInputKeyEvent(line)
		if !ok {
			continue
		}

		if eventKind == 1 {
			pressedCount[code]++
		} else {
			if pressedCount[code] > 0 {
				pressedCount[code]--
				if pressedCount[code] == 0 {
					delete(pressedCount, code)
				}
			}
		}

		trigger := x11Code(w.binding.trigger)
		nowActive := pressedCount[trigger] > 0 &&
			requirementsMetX11(w.binding.requirements, pressedCount)
		activate := nowActive && !comboActive
		comboActive = nowActive

		if debug && isBindingCodeX11(w.binding, code) {
			fmt.Fprintf(
				os.Stderr,
				"hotkey debug: xinput code=%d kind=%d trigger_down=%t combo_active=%t activate=%t\n",
				code,
				eventKind,
				pressedCount[trigger] > 0,
				nowActive,
				activate,
			)
		}

		if activate {
			now := time.Now()
			if !lastActivation.IsZero() && now.Sub(lastActivation) < activationDebounce {
				activate = false
			} else {
				lastActivation = now
			}
		}

		if !activate {
			continue
		}

		select {
		case out <- struct{}{}:
		case <-ctx.Done():
			_ = cmd.Wait()
			return nil
		default:
			// Drop if the receiver is busy to keep xinput output draining.
		}
	}

	if err := scanner.Err(); err != nil {
		_ = cmd.Wait()
		return fmt.Errorf("%w: xinput scan error: %v", errXInputUnavailable, err)
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		detail := strings.TrimSpace(strings.Join(tail, " | "))
		if detail != "" {
			return fmt.Errorf("%w: xinput exited: %v (%s)", errXInputUnavailable, err, detail)
		}
		return fmt.Errorf("%w: xinput exited: %v", errXInputUnavailable, err)
	}
	return nil
}

func (w *Watcher) watchXInputXI2Root(ctx context.Context, out chan<- struct{}) error {
	debug := strings.TrimSpace(os.Getenv("ZYPPER_HOTKEY_DEBUG")) != ""
	cmd := exec.CommandContext(ctx, "xinput", "test-xi2", "--root")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%w: %v", errXInputUnavailable, err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", errXInputUnavailable, err)
	}

	if debug {
		fmt.Fprintln(os.Stderr, "hotkey debug: using xinput xi2 root fallback")
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 4096), 1024*1024)
	pressedCount := map[int]int{}
	var lastActivation time.Time
	comboActive := false
	var tail []string
	eventKind := 0 // 1=press, -1=release, 0=ignore

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		tail = appendTail(tail, line, 8)

		if strings.HasPrefix(line, "EVENT type") {
			switch {
			case strings.Contains(line, "RawKeyPress"), strings.Contains(line, "(KeyPress)"):
				eventKind = 1
			case strings.Contains(line, "RawKeyRelease"), strings.Contains(line, "(KeyRelease)"):
				eventKind = -1
			default:
				eventKind = 0
			}
			continue
		}

		if eventKind == 0 || !strings.HasPrefix(line, "detail:") {
			continue
		}

		detail := strings.TrimSpace(strings.TrimPrefix(line, "detail:"))
		fields := strings.Fields(detail)
		if len(fields) == 0 {
			continue
		}
		code, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}

		if eventKind == 1 {
			pressedCount[code]++
		} else {
			if pressedCount[code] > 0 {
				pressedCount[code]--
				if pressedCount[code] == 0 {
					delete(pressedCount, code)
				}
			}
		}

		trigger := x11Code(w.binding.trigger)
		nowActive := pressedCount[trigger] > 0 &&
			requirementsMetX11(w.binding.requirements, pressedCount)
		activate := nowActive && !comboActive
		comboActive = nowActive

		if debug && isBindingCodeX11(w.binding, code) {
			fmt.Fprintf(
				os.Stderr,
				"hotkey debug: xinput-xi2 code=%d kind=%d trigger_down=%t combo_active=%t activate=%t\n",
				code,
				eventKind,
				pressedCount[trigger] > 0,
				nowActive,
				activate,
			)
		}

		if activate {
			now := time.Now()
			if !lastActivation.IsZero() && now.Sub(lastActivation) < activationDebounce {
				activate = false
			} else {
				lastActivation = now
			}
		}

		if !activate {
			continue
		}

		select {
		case out <- struct{}{}:
		case <-ctx.Done():
			_ = cmd.Wait()
			return nil
		default:
			// Drop if the receiver is busy to keep xinput output draining.
		}
	}

	if err := scanner.Err(); err != nil {
		_ = cmd.Wait()
		return fmt.Errorf("%w: xinput xi2 scan error: %v", errXInputUnavailable, err)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		detail := strings.TrimSpace(strings.Join(tail, " | "))
		if detail != "" {
			return fmt.Errorf("%w: xinput xi2 exited: %v (%s)", errXInputUnavailable, err, detail)
		}
		return fmt.Errorf("%w: xinput xi2 exited: %v", errXInputUnavailable, err)
	}
	return nil
}

func findKeyboardDeviceID() (int, error) {
	out, err := exec.Command("xinput", "list", "--short").Output()
	if err != nil {
		return 0, err
	}
	lines := strings.Split(string(out), "\n")

	// Prefer a concrete keyboard device over virtual master nodes.
	for _, line := range lines {
		if !strings.Contains(strings.ToLower(line), "slave keyboard") {
			continue
		}
		if id, ok := parseXInputDeviceID(line); ok {
			return id, nil
		}
	}

	for _, line := range lines {
		if !strings.Contains(strings.ToLower(line), "master keyboard") {
			continue
		}
		if strings.Contains(strings.ToLower(line), "virtual core keyboard") {
			continue
		}
		if id, ok := parseXInputDeviceID(line); ok {
			return id, nil
		}
	}

	// Last resort: any master keyboard entry.
	for _, line := range lines {
		if !strings.Contains(strings.ToLower(line), "master keyboard") {
			continue
		}
		if id, ok := parseXInputDeviceID(line); ok {
			return id, nil
		}
	}
	return 0, errors.New("unable to find a keyboard device from xinput")
}

func appendTail(lines []string, line string, max int) []string {
	if line == "" || max <= 0 {
		return lines
	}
	lines = append(lines, line)
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return lines
}

func parseXInputDeviceID(line string) (int, bool) {
	start := strings.Index(line, "id=")
	if start < 0 {
		return 0, false
	}
	rest := line[start+3:]
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return 0, false
	}
	id, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, false
	}
	return id, true
}

func parseXInputKeyEvent(line string) (int, int, bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 3 || !strings.EqualFold(fields[0], "key") {
		return 0, 0, false
	}

	eventKind := 0
	if strings.EqualFold(fields[1], "press") {
		eventKind = 1
	} else if strings.EqualFold(fields[1], "release") {
		eventKind = -1
	}
	if eventKind == 0 {
		return 0, 0, false
	}

	code, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, 0, false
	}
	return code, eventKind, true
}

func isBindingCode(binding keyBinding, code uint16) bool {
	if code == binding.trigger {
		return true
	}
	for _, req := range binding.requirements {
		for _, c := range req.anyOf {
			if c == code {
				return true
			}
		}
	}
	return false
}

func x11Code(evdevCode uint16) int {
	// X11 keycodes are typically evdev keycodes + 8.
	return int(evdevCode) + 8
}

func isBindingCodeX11(binding keyBinding, xcode int) bool {
	if xcode == x11Code(binding.trigger) {
		return true
	}
	for _, req := range binding.requirements {
		for _, c := range req.anyOf {
			if xcode == x11Code(c) {
				return true
			}
		}
	}
	return false
}

func requirementsMetX11(reqs []keyRequirement, pressedCount map[int]int) bool {
	for _, req := range reqs {
		match := false
		for _, code := range req.anyOf {
			if pressedCount[x11Code(code)] > 0 {
				match = true
				break
			}
		}
		if !match {
			return false
		}
	}
	return true
}

func deviceSupportsBinding(eventPath string, binding keyBinding) (bool, error) {
	bits, bitsPerWord, err := readKeyBitmap(eventPath)
	if err != nil {
		return false, err
	}

	if !hasKeyCode(bits, bitsPerWord, binding.trigger) {
		return false, nil
	}
	for _, req := range binding.requirements {
		ok := false
		for _, code := range req.anyOf {
			if hasKeyCode(bits, bitsPerWord, code) {
				ok = true
				break
			}
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func readKeyBitmap(eventPath string) ([]uint64, int, error) {
	eventName := filepath.Base(eventPath)
	capsPath := filepath.Join("/sys/class/input", eventName, "device", "capabilities", "key")
	raw, err := os.ReadFile(capsPath)
	if err != nil {
		return nil, 0, err
	}
	words := strings.Fields(strings.TrimSpace(string(raw)))
	if len(words) == 0 {
		return nil, 0, fmt.Errorf("empty key capability bitmap for %s", eventName)
	}

	bitsPerWord := 64
	if len(words[0]) <= 8 {
		bitsPerWord = 32
	}

	out := make([]uint64, 0, len(words))
	for _, word := range words {
		v, err := strconv.ParseUint(word, 16, 64)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, bitsPerWord, nil
}

func hasKeyCode(bitmap []uint64, bitsPerWord int, code uint16) bool {
	idx := int(code) / bitsPerWord
	if idx < 0 || idx >= len(bitmap) {
		return false
	}
	bit := uint(code) % uint(bitsPerWord)
	mask := uint64(1) << bit

	// Sysfs key capability words can be printed in either word order, depending
	// on architecture/kernel representation. Accept either to avoid false negatives.
	if bitmap[idx]&mask != 0 {
		return true
	}
	revIdx := len(bitmap) - 1 - idx
	return revIdx >= 0 && revIdx < len(bitmap) && bitmap[revIdx]&mask != 0
}

func requirementsMet(reqs []keyRequirement, pressedCount map[uint16]int) bool {
	for _, req := range reqs {
		match := false
		for _, code := range req.anyOf {
			if pressedCount[code] > 0 {
				match = true
				break
			}
		}
		if !match {
			return false
		}
	}
	return true
}

func parseBinding(raw string) (keyBinding, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return keyBinding{}, fmt.Errorf("hotkey is empty")
	}

	parts := strings.Split(s, "+")
	if len(parts) == 1 {
		trigger, err := parseKeyCode(parts[0])
		if err != nil {
			return keyBinding{}, err
		}
		return keyBinding{trigger: trigger}, nil
	}

	requirements := make([]keyRequirement, 0, len(parts)-1)
	for i := 0; i < len(parts)-1; i++ {
		token := strings.TrimSpace(parts[i])
		if token == "" {
			return keyBinding{}, fmt.Errorf("invalid hotkey %q", raw)
		}
		if codes, ok := modifierAliases[token]; ok {
			requirements = append(requirements, keyRequirement{anyOf: codes})
			continue
		}
		code, err := parseKeyCode(token)
		if err != nil {
			return keyBinding{}, err
		}
		requirements = append(requirements, keyRequirement{anyOf: []uint16{code}})
	}

	triggerToken := strings.TrimSpace(parts[len(parts)-1])
	if triggerToken == "" {
		return keyBinding{}, fmt.Errorf("invalid hotkey %q", raw)
	}
	trigger, err := parseKeyCode(triggerToken)
	if err != nil {
		return keyBinding{}, err
	}
	return keyBinding{trigger: trigger, requirements: requirements}, nil
}

func parseKeyCode(raw string) (uint16, error) {
	s := normalizeKeyToken(raw)
	if s == "" {
		return 0, fmt.Errorf("hotkey is empty")
	}

	if strings.HasPrefix(s, "KEY_") {
		if code, ok := keyNameMap[s]; ok {
			return code, nil
		}
	}

	if n, err := strconv.Atoi(s); err == nil {
		if n < 0 || n > 65535 {
			return 0, fmt.Errorf("invalid numeric key code %d", n)
		}
		return uint16(n), nil
	}

	return 0, fmt.Errorf("unsupported hotkey %q; use F8, KEY_F8, or numeric code", raw)
}

func normalizeKeyToken(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if s == "$" {
		return "KEY_4"
	}
	if s == `\` {
		return "KEY_BACKSLASH"
	}
	if len(s) == 1 && s[0] >= 'A' && s[0] <= 'Z' {
		return "KEY_" + s
	}
	if len(s) == 1 && s[0] >= '0' && s[0] <= '9' {
		return "KEY_" + s
	}
	if strings.HasPrefix(s, "F") {
		if _, err := strconv.Atoi(s[1:]); err == nil {
			return "KEY_" + s
		}
	}
	if _, err := strconv.Atoi(s); err == nil {
		return s
	}
	if !strings.HasPrefix(s, "KEY_") {
		return "KEY_" + s
	}
	return s
}

var keyNameMap = map[string]uint16{
	"KEY_E":          18,
	"KEY_Y":          21,
	"KEY_0":          11,
	"KEY_1":          2,
	"KEY_2":          3,
	"KEY_3":          4,
	"KEY_4":          5,
	"KEY_5":          6,
	"KEY_6":          7,
	"KEY_7":          8,
	"KEY_8":          9,
	"KEY_9":          10,
	"KEY_BACKSLASH":  43,
	"KEY_F1":         59,
	"KEY_F2":         60,
	"KEY_F3":         61,
	"KEY_F4":         62,
	"KEY_F5":         63,
	"KEY_F6":         64,
	"KEY_F7":         65,
	"KEY_F8":         66,
	"KEY_F9":         67,
	"KEY_F10":        68,
	"KEY_F11":        87,
	"KEY_F12":        88,
	"KEY_LEFTCTRL":   29,
	"KEY_RIGHTCTRL":  97,
	"KEY_LEFTALT":    56,
	"KEY_RIGHTALT":   100,
	"KEY_LEFTSHIFT":  42,
	"KEY_RIGHTSHIFT": 54,
	"KEY_CAPSLOCK":   58,
	"KEY_LEFTMETA":   125,
	"KEY_RIGHTMETA":  126,
}

var modifierAliases = map[string][]uint16{
	"CTRL":    {29, 97},
	"CONTROL": {29, 97},
	"ALT":     {56, 100},
	"OPTION":  {56, 100},
	"SHIFT":   {42, 54},
	"META":    {125, 126},
	"SUPER":   {125, 126},
	"WIN":     {125, 126},
	"CMD":     {125, 126},
	"COMMAND": {125, 126},
}
