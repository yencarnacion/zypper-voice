package config

import "testing"

func TestDefaultHotkeyIsF8(t *testing.T) {
	cfg := Default()
	if cfg.Hotkey.Key != "F8" {
		t.Fatalf("default hotkey = %q, want %q", cfg.Hotkey.Key, "F8")
	}
}

func TestNormalizeHotkeyFallsBackToDefault(t *testing.T) {
	cfg := Config{}
	cfg.normalize()
	if cfg.Hotkey.Key != "F8" {
		t.Fatalf("normalized hotkey = %q, want %q", cfg.Hotkey.Key, "F8")
	}
}

func TestDefaultOutputMethodIsClipboard(t *testing.T) {
	cfg := Default()
	if cfg.Output.Method != "clipboard" {
		t.Fatalf("default output method = %q, want %q", cfg.Output.Method, "clipboard")
	}
}

func TestNormalizeOutputMethodFallsBackToDefault(t *testing.T) {
	cfg := Config{}
	cfg.normalize()
	if cfg.Output.Method != "clipboard" {
		t.Fatalf("normalized output method = %q, want %q", cfg.Output.Method, "clipboard")
	}
}
