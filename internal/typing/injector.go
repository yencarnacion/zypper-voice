package typing

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"zypper/internal/config"
)

type Injector struct {
	cfg config.OutputConfig
}

const (
	maxTypingChunkRunes = 180
	largeTextRunes      = 600
	typingChunkPause    = 10 * time.Millisecond
	xdotoolShortDelayMS = "0"
	xdotoolLongDelayMS  = "1"

	clipboardStabilizationDelay = 50 * time.Millisecond
	clipboardRestoreDelay       = 100 * time.Millisecond
)

func New(cfg config.OutputConfig) *Injector {
	return &Injector{cfg: cfg}
}

func (i *Injector) Type(text string) error {
	if i.cfg.AppendSpace {
		text += " "
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")

	if i.cfg.DryRun {
		fmt.Fprintln(os.Stdout, text)
		return nil
	}

	method, err := i.resolveMethod()
	if err != nil {
		return err
	}
	configuredMethod := strings.ToLower(strings.TrimSpace(i.cfg.Method))
	if (configuredMethod == "" || configuredMethod == "auto") &&
		(method == "wtype" || method == "xdotool") &&
		utf8.RuneCountInString(text) > largeTextRunes {
		if _, err := resolveClipboardBackend(); err == nil {
			return i.typeViaClipboard(text)
		}
	}

	switch method {
	case "none":
		fmt.Fprintln(os.Stdout, text)
		return nil
	case "clipboard":
		return i.typeViaClipboard(text)
	case "wtype", "xdotool":
		return i.typeChunked(method, text)
	default:
		return fmt.Errorf("unsupported output method %q", method)
	}
}

func (i *Injector) typeViaClipboard(text string) error {
	backend, err := resolveClipboardBackend()
	if err != nil {
		return err
	}

	previousClipboard, hasPreviousClipboard := readClipboardBestEffort(backend)

	if err := writeClipboard(backend, text); err != nil {
		return err
	}
	time.Sleep(clipboardStabilizationDelay)

	if err := triggerClipboardPaste(backend); err != nil {
		if hasPreviousClipboard {
			_ = writeClipboard(backend, previousClipboard)
		}
		return err
	}

	if hasPreviousClipboard {
		time.Sleep(clipboardRestoreDelay)
		_ = writeClipboard(backend, previousClipboard)
	}

	return nil
}

func (i *Injector) typeChunked(method, text string) error {
	chunks := splitTextByRuneCount(text, maxTypingChunkRunes)
	longText := len(chunks) > 1

	for idx, chunk := range chunks {
		if err := i.typeChunk(method, chunk, longText); err != nil {
			return err
		}
		if longText && idx < len(chunks)-1 {
			time.Sleep(typingChunkPause)
		}
	}
	return nil
}

func (i *Injector) typeChunk(method, chunk string, longText bool) error {
	switch method {
	case "wtype":
		cmd := exec.Command("wtype", chunk)
		return cmd.Run()
	case "xdotool":
		delay := xdotoolShortDelayMS
		if longText {
			delay = xdotoolLongDelayMS
		}
		cmd := exec.Command("xdotool", "type", "--clearmodifiers", "--delay", delay, chunk)
		return cmd.Run()
	default:
		return fmt.Errorf("unsupported output method %q", method)
	}
}

func splitTextByRuneCount(text string, maxRunes int) []string {
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return []string{text}
	}

	chunks := make([]string, 0, (utf8.RuneCountInString(text)+maxRunes-1)/maxRunes)
	start := 0
	runeCount := 0

	for idx := range text {
		if runeCount == maxRunes {
			chunks = append(chunks, text[start:idx])
			start = idx
			runeCount = 0
		}
		runeCount++
	}
	chunks = append(chunks, text[start:])

	return chunks
}

type clipboardBackend string

const (
	clipboardBackendWayland clipboardBackend = "wayland"
	clipboardBackendX11     clipboardBackend = "x11"
)

func resolveClipboardBackend() (clipboardBackend, error) {
	sessionType := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")))
	isWayland := sessionType == "wayland" || strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
	isX11 := sessionType == "x11" || strings.TrimSpace(os.Getenv("DISPLAY")) != ""

	hasWaylandClipboard := exists("wl-copy")
	hasWaylandPasteKey := exists("wtype")
	hasX11Clipboard := exists("xclip")
	hasX11PasteKey := exists("xdotool")

	if isWayland {
		if hasWaylandClipboard && hasWaylandPasteKey {
			return clipboardBackendWayland, nil
		}
		if isX11 && hasX11Clipboard && hasX11PasteKey {
			return clipboardBackendX11, nil
		}
		return "", fmt.Errorf("clipboard mode requires wl-copy+wtype on Wayland (or xclip+xdotool on XWayland)")
	}

	if isX11 {
		if hasX11Clipboard && hasX11PasteKey {
			return clipboardBackendX11, nil
		}
		return "", fmt.Errorf("clipboard mode requires xclip+xdotool on X11")
	}

	if hasWaylandClipboard && hasWaylandPasteKey {
		return clipboardBackendWayland, nil
	}
	if hasX11Clipboard && hasX11PasteKey {
		return clipboardBackendX11, nil
	}

	return "", fmt.Errorf("clipboard mode requires wl-copy+wtype or xclip+xdotool")
}

func readClipboardBestEffort(backend clipboardBackend) (string, bool) {
	cmd := clipboardReadCommand(backend)
	if cmd == nil {
		return "", false
	}
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}

func writeClipboard(backend clipboardBackend, text string) error {
	cmd := clipboardWriteCommand(backend)
	if cmd == nil {
		return fmt.Errorf("clipboard backend %q not supported", backend)
	}
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("write clipboard: %w", err)
	}
	return nil
}

func triggerClipboardPaste(backend clipboardBackend) error {
	cmd := clipboardPasteCommand(backend)
	if cmd == nil {
		return fmt.Errorf("clipboard backend %q not supported", backend)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		trimmed := strings.TrimSpace(string(bytes.TrimSpace(out)))
		if trimmed != "" {
			return fmt.Errorf("trigger paste: %w (%s)", err, trimmed)
		}
		return fmt.Errorf("trigger paste: %w", err)
	}
	return nil
}

func clipboardReadCommand(backend clipboardBackend) *exec.Cmd {
	switch backend {
	case clipboardBackendWayland:
		if !exists("wl-paste") {
			return nil
		}
		return exec.Command("wl-paste")
	case clipboardBackendX11:
		return exec.Command("xclip", "-selection", "clipboard", "-o")
	default:
		return nil
	}
}

func clipboardWriteCommand(backend clipboardBackend) *exec.Cmd {
	switch backend {
	case clipboardBackendWayland:
		return exec.Command("wl-copy")
	case clipboardBackendX11:
		return exec.Command("xclip", "-selection", "clipboard", "-in")
	default:
		return nil
	}
}

func clipboardPasteCommand(backend clipboardBackend) *exec.Cmd {
	switch backend {
	case clipboardBackendWayland:
		return exec.Command("wtype", "-M", "ctrl", "v", "-m", "ctrl")
	case clipboardBackendX11:
		return exec.Command("xdotool", "key", "--clearmodifiers", "ctrl+v")
	default:
		return nil
	}
}

func (i *Injector) resolveMethod() (string, error) {
	method := strings.ToLower(strings.TrimSpace(i.cfg.Method))
	if method == "" || method == "auto" {
		sessionType := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")))
		isWayland := sessionType == "wayland" || strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
		isX11 := sessionType == "x11" || strings.TrimSpace(os.Getenv("DISPLAY")) != ""

		if isWayland {
			if exists("wtype") {
				return "wtype", nil
			}
			if isX11 && exists("xdotool") {
				return "xdotool", nil
			}
			return "", fmt.Errorf("no typing backend found: install wtype (preferred) or xdotool")
		}
		if isX11 && exists("xdotool") {
			return "xdotool", nil
		}
		if exists("wtype") {
			return "wtype", nil
		}
		if exists("xdotool") {
			return "xdotool", nil
		}
		return "", fmt.Errorf("no typing backend found: install xdotool or wtype")
	}

	switch method {
	case "none", "wtype", "xdotool", "clipboard":
		if method == "clipboard" {
			if _, err := resolveClipboardBackend(); err != nil {
				return "", err
			}
			return method, nil
		}
		if method == "wtype" && !exists("wtype") {
			return "", fmt.Errorf("wtype not found in PATH")
		}
		if method == "xdotool" && !exists("xdotool") {
			return "", fmt.Errorf("xdotool not found in PATH")
		}
		return method, nil
	default:
		return "", fmt.Errorf("invalid output method %q", method)
	}
}

func exists(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}
