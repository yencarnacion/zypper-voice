package indicator

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

//go:embed appindicator.py
var appIndicatorScript string

type Indicator interface {
	SetRecording(recording bool) error
	Close() error
}

type processIndicator struct {
	cmd       *exec.Cmd
	waitErr   chan error
	script    string
	stateFile string
	mu        sync.Mutex
	closed    bool
}

var gnomeAppIndicatorExtensionIDs = []string{
	"ubuntu-appindicators@ubuntu.com",
	"appindicatorsupport@rgcjonas.gmail.com",
}

func Start(ctx context.Context) (Indicator, error) {
	if err := ensureGnomePanelIndicatorReady(); err != nil {
		return nil, err
	}

	if strings.TrimSpace(appIndicatorScript) == "" {
		return nil, fmt.Errorf("embedded appindicator script is empty")
	}

	scriptPath, err := writeScriptFile(appIndicatorScript)
	if err != nil {
		return nil, err
	}
	statePath, err := writeStateFile("idle")
	if err != nil {
		_ = os.Remove(scriptPath)
		return nil, err
	}

	pythonBin := resolveIndicatorPython()
	cmd := exec.CommandContext(ctx, pythonBin, "-u", scriptPath, "--state-file", statePath)
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = os.Remove(scriptPath)
		_ = os.Remove(statePath)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		_ = os.Remove(statePath)
		return nil, err
	}

	ind := &processIndicator{
		cmd:       cmd,
		waitErr:   make(chan error, 1),
		script:    scriptPath,
		stateFile: statePath,
	}

	stderrBytes := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(stderrPipe)
		stderrBytes <- strings.TrimSpace(string(raw))
	}()

	go func() {
		ind.waitErr <- cmd.Wait()
	}()

	select {
	case err := <-ind.waitErr:
		_ = os.Remove(scriptPath)
		_ = os.Remove(statePath)
		stderrText := ""
		select {
		case stderrText = <-stderrBytes:
		case <-time.After(100 * time.Millisecond):
		}
		if stderrText != "" {
			return nil, fmt.Errorf("indicator failed to start: %w (%s)", err, stderrText)
		}
		return nil, fmt.Errorf("indicator failed to start: %w", err)
	case <-time.After(300 * time.Millisecond):
		return ind, nil
	}
}

func ensureGnomePanelIndicatorReady() error {
	if !isGnomeDesktop() {
		return nil
	}
	if !commandExists("gnome-extensions") {
		return fmt.Errorf("GNOME panel indicator requires gnome-extensions and package gnome-shell-extension-appindicator")
	}

	enabled, err := listGnomeExtensions("--enabled")
	if err == nil && containsAny(enabled, gnomeAppIndicatorExtensionIDs) {
		return nil
	}

	all, err := listGnomeExtensions("")
	if err != nil {
		return fmt.Errorf("failed to query GNOME extensions: %w", err)
	}

	for _, id := range gnomeAppIndicatorExtensionIDs {
		if contains(all, id) {
			if err := runCommand("gnome-extensions", "enable", id); err != nil {
				return fmt.Errorf("failed enabling GNOME AppIndicator extension %q: %w", id, err)
			}
			return nil
		}
	}

	return fmt.Errorf("GNOME AppIndicator extension not installed; install package gnome-shell-extension-appindicator")
}

func isGnomeDesktop() bool {
	desktop := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	session := strings.ToLower(strings.TrimSpace(os.Getenv("DESKTOP_SESSION")))
	return strings.Contains(desktop, "gnome") || strings.Contains(session, "gnome")
}

func listGnomeExtensions(mode string) ([]string, error) {
	args := []string{"list"}
	if strings.TrimSpace(mode) != "" {
		args = append(args, mode)
	}
	out, err := exec.Command("gnome-extensions", args...).CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed != "" {
			return nil, fmt.Errorf("%w (%s)", err, trimmed)
		}
		return nil, err
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	exts := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			exts = append(exts, line)
		}
	}
	return exts, nil
}

func containsAny(haystack []string, needles []string) bool {
	for _, n := range needles {
		if contains(haystack, n) {
			return true
		}
	}
	return false
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func runCommand(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed != "" {
			return fmt.Errorf("%w (%s)", err, trimmed)
		}
		return err
	}
	return nil
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func resolveIndicatorPython() string {
	// Prefer system Python because apt-provided gi/AppIndicator bindings are installed there.
	if _, err := os.Stat("/usr/bin/python3"); err == nil {
		return "/usr/bin/python3"
	}
	return "python3"
}

func (p *processIndicator) SetRecording(recording bool) error {
	state := "idle"
	if recording {
		state = "recording"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	return os.WriteFile(p.stateFile, []byte(state+"\n"), 0o600)
}

func (p *processIndicator) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	proc := p.cmd.Process
	p.mu.Unlock()

	if proc != nil {
		_ = proc.Kill()
	}

	select {
	case <-p.waitErr:
	case <-time.After(500 * time.Millisecond):
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
			select {
			case <-p.waitErr:
			case <-time.After(200 * time.Millisecond):
			}
		}
	}

	_ = os.Remove(p.script)
	_ = os.Remove(p.stateFile)
	return nil
}

func writeScriptFile(contents string) (string, error) {
	f, err := os.CreateTemp("", "zypper-indicator-*.py")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := io.WriteString(f, contents); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	if err := os.Chmod(path, 0o700); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func writeStateFile(initial string) (string, error) {
	f, err := os.CreateTemp("", "zypper-indicator-state-*.txt")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	if err := os.WriteFile(path, []byte(initial+"\n"), 0o600); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}
