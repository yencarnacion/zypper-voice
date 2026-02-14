package typing

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"zypper/internal/config"
)

func TestResolveMethodAutoPrefersWTypeOnWayland(t *testing.T) {
	binDir := makeFakeBinDir(t, "wtype", "xdotool")
	t.Setenv("PATH", binDir)
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", ":0")

	injector := New(config.OutputConfig{Method: "auto"})
	got, err := injector.resolveMethod()
	if err != nil {
		t.Fatalf("resolveMethod returned error: %v", err)
	}
	if got != "wtype" {
		t.Fatalf("resolveMethod = %q, want %q", got, "wtype")
	}
}

func TestResolveMethodAutoPrefersXdotoolOnX11(t *testing.T) {
	binDir := makeFakeBinDir(t, "wtype", "xdotool")
	t.Setenv("PATH", binDir)
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":0")

	injector := New(config.OutputConfig{Method: "auto"})
	got, err := injector.resolveMethod()
	if err != nil {
		t.Fatalf("resolveMethod returned error: %v", err)
	}
	if got != "xdotool" {
		t.Fatalf("resolveMethod = %q, want %q", got, "xdotool")
	}
}

func TestResolveMethodAutoFallbackWhenSessionUnknown(t *testing.T) {
	binDir := makeFakeBinDir(t, "wtype")
	t.Setenv("PATH", binDir)
	t.Setenv("XDG_SESSION_TYPE", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")

	injector := New(config.OutputConfig{Method: "auto"})
	got, err := injector.resolveMethod()
	if err != nil {
		t.Fatalf("resolveMethod returned error: %v", err)
	}
	if got != "wtype" {
		t.Fatalf("resolveMethod = %q, want %q", got, "wtype")
	}
}

func TestResolveMethodClipboardOnX11(t *testing.T) {
	binDir := makeFakeBinDir(t, "xclip", "xdotool")
	t.Setenv("PATH", binDir)
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":0")

	injector := New(config.OutputConfig{Method: "clipboard"})
	got, err := injector.resolveMethod()
	if err != nil {
		t.Fatalf("resolveMethod returned error: %v", err)
	}
	if got != "clipboard" {
		t.Fatalf("resolveMethod = %q, want %q", got, "clipboard")
	}
}

func TestResolveMethodClipboardOnWayland(t *testing.T) {
	binDir := makeFakeBinDir(t, "wl-copy", "wtype")
	t.Setenv("PATH", binDir)
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", "")

	injector := New(config.OutputConfig{Method: "clipboard"})
	got, err := injector.resolveMethod()
	if err != nil {
		t.Fatalf("resolveMethod returned error: %v", err)
	}
	if got != "clipboard" {
		t.Fatalf("resolveMethod = %q, want %q", got, "clipboard")
	}
}

func TestResolveMethodClipboardMissingDeps(t *testing.T) {
	binDir := makeFakeBinDir(t, "wtype")
	t.Setenv("PATH", binDir)
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("DISPLAY", "")

	injector := New(config.OutputConfig{Method: "clipboard"})
	if _, err := injector.resolveMethod(); err == nil {
		t.Fatal("resolveMethod expected error for missing clipboard deps")
	}
}

func makeFakeBinDir(t *testing.T, names ...string) string {
	t.Helper()

	dir := t.TempDir()
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write fake binary %s: %v", name, err)
		}
	}
	return dir
}

func TestSplitTextByRuneCountASCII(t *testing.T) {
	got := splitTextByRuneCount("abcdefghij", 4)
	want := []string{"abcd", "efgh", "ij"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitTextByRuneCount() = %#v, want %#v", got, want)
	}
}

func TestSplitTextByRuneCountUTF8(t *testing.T) {
	got := splitTextByRuneCount("a🙂b🙂c", 2)
	want := []string{"a🙂", "b🙂", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitTextByRuneCount() = %#v, want %#v", got, want)
	}
}
