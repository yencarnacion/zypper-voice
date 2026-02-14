package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"zypper/internal/config"
)

type Check struct {
	Name   string
	OK     bool
	Detail string
}

func RunDoctor(cfg config.Config) []Check {
	checks := []Check{}

	checks = append(checks, hasBinary("parecord"))
	checks = append(checks, typingCheck(cfg.Output.Method))
	checks = append(checks, indicatorCheck())
	checks = append(checks, inputDeviceCheck())
	checks = append(checks, apiKeyCheck(cfg.Provider))

	session := strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE"))
	if session == "" {
		session = "unknown"
	}
	checks = append(checks, Check{Name: "Desktop Session", OK: true, Detail: session})

	return checks
}

func indicatorCheck() Check {
	session := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_CURRENT_DESKTOP")))
	desktopSession := strings.ToLower(strings.TrimSpace(os.Getenv("DESKTOP_SESSION")))
	isGnome := strings.Contains(session, "gnome") || strings.Contains(desktopSession, "gnome")
	if !isGnome {
		return Check{Name: "Top Bar Indicator", OK: true, Detail: "non-GNOME desktop (GNOME extension not required)"}
	}

	if _, err := exec.LookPath("gnome-extensions"); err != nil {
		return Check{
			Name:   "Top Bar Indicator",
			OK:     false,
			Detail: "missing gnome-extensions; install gnome-shell-extension-appindicator",
		}
	}

	enabled, _ := gnomeExtensionsList("--enabled")
	if containsExtension(enabled, "ubuntu-appindicators@ubuntu.com") || containsExtension(enabled, "appindicatorsupport@rgcjonas.gmail.com") {
		return Check{Name: "Top Bar Indicator", OK: true, Detail: "GNOME AppIndicator extension enabled"}
	}

	all, err := gnomeExtensionsList("")
	if err != nil {
		return Check{Name: "Top Bar Indicator", OK: false, Detail: "unable to query GNOME extensions"}
	}
	if containsExtension(all, "ubuntu-appindicators@ubuntu.com") || containsExtension(all, "appindicatorsupport@rgcjonas.gmail.com") {
		return Check{Name: "Top Bar Indicator", OK: false, Detail: "GNOME AppIndicator extension installed but disabled"}
	}
	return Check{Name: "Top Bar Indicator", OK: false, Detail: "install gnome-shell-extension-appindicator"}
}

func gnomeExtensionsList(mode string) ([]string, error) {
	args := []string{"list"}
	if strings.TrimSpace(mode) != "" {
		args = append(args, mode)
	}
	out, err := exec.Command("gnome-extensions", args...).Output()
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	extensions := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			extensions = append(extensions, line)
		}
	}
	return extensions, nil
}

func containsExtension(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func hasBinary(name string) Check {
	path, err := exec.LookPath(name)
	if err != nil {
		return Check{Name: name, OK: false, Detail: "not found in PATH"}
	}
	return Check{Name: name, OK: true, Detail: path}
}

func typingCheck(method string) Check {
	m := strings.ToLower(strings.TrimSpace(method))
	switch m {
	case "", "auto":
		xdotool := hasBinary("xdotool")
		wtype := hasBinary("wtype")
		if xdotool.OK || wtype.OK {
			return Check{Name: "Typing Backend", OK: true, Detail: fmt.Sprintf("xdotool=%t wtype=%t", xdotool.OK, wtype.OK)}
		}
		return Check{Name: "Typing Backend", OK: false, Detail: "install xdotool (X11) or wtype (Wayland)"}
	case "xdotool":
		c := hasBinary("xdotool")
		c.Name = "Typing Backend"
		return c
	case "wtype":
		c := hasBinary("wtype")
		c.Name = "Typing Backend"
		return c
	case "none":
		return Check{Name: "Typing Backend", OK: true, Detail: "none (stdout only)"}
	case "clipboard":
		return clipboardTypingCheck()
	default:
		return Check{Name: "Typing Backend", OK: false, Detail: "invalid output.method in config"}
	}
}

func clipboardTypingCheck() Check {
	sessionType := strings.ToLower(strings.TrimSpace(os.Getenv("XDG_SESSION_TYPE")))
	isWayland := sessionType == "wayland" || strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
	isX11 := sessionType == "x11" || strings.TrimSpace(os.Getenv("DISPLAY")) != ""

	hasWlCopy := hasBinary("wl-copy")
	hasWtype := hasBinary("wtype")
	hasXclip := hasBinary("xclip")
	hasXdotool := hasBinary("xdotool")

	if isWayland {
		if hasWlCopy.OK && hasWtype.OK {
			return Check{Name: "Typing Backend", OK: true, Detail: "clipboard (wl-copy + wtype)"}
		}
		if isX11 && hasXclip.OK && hasXdotool.OK {
			return Check{Name: "Typing Backend", OK: true, Detail: "clipboard (xclip + xdotool via XWayland)"}
		}
		return Check{Name: "Typing Backend", OK: false, Detail: "clipboard mode on Wayland requires wl-copy + wtype"}
	}

	if isX11 {
		if hasXclip.OK && hasXdotool.OK {
			return Check{Name: "Typing Backend", OK: true, Detail: "clipboard (xclip + xdotool)"}
		}
		return Check{Name: "Typing Backend", OK: false, Detail: "clipboard mode on X11 requires xclip + xdotool"}
	}

	if hasWlCopy.OK && hasWtype.OK {
		return Check{Name: "Typing Backend", OK: true, Detail: "clipboard (wl-copy + wtype)"}
	}
	if hasXclip.OK && hasXdotool.OK {
		return Check{Name: "Typing Backend", OK: true, Detail: "clipboard (xclip + xdotool)"}
	}
	return Check{Name: "Typing Backend", OK: false, Detail: "clipboard mode requires wl-copy + wtype or xclip + xdotool"}
}

func inputDeviceCheck() Check {
	paths, err := filepath.Glob("/dev/input/event*")
	if err != nil {
		return Check{Name: "Global Hotkey Devices", OK: false, Detail: err.Error()}
	}
	if len(paths) == 0 {
		return Check{Name: "Global Hotkey Devices", OK: false, Detail: "no /dev/input/event* found"}
	}

	for _, p := range paths {
		f, err := os.Open(p)
		if err == nil {
			_ = f.Close()
			return Check{Name: "Global Hotkey Devices", OK: true, Detail: "readable"}
		}
	}

	return Check{Name: "Global Hotkey Devices", OK: false, Detail: "not readable; add user to input group"}
}

func apiKeyCheck(provider config.ProviderConfig) Check {
	_, err := provider.ResolveAPIKey()
	if err != nil {
		return Check{Name: "STT API Key", OK: false, Detail: err.Error()}
	}
	return Check{Name: "STT API Key", OK: true, Detail: "configured"}
}
