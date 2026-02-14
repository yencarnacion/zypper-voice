package hotkey

import "testing"

func TestParseBindingSingleKey(t *testing.T) {
	binding, err := parseBinding("F8")
	if err != nil {
		t.Fatalf("parseBinding returned error: %v", err)
	}

	if binding.trigger != keyNameMap["KEY_F8"] {
		t.Fatalf("trigger = %d, want %d", binding.trigger, keyNameMap["KEY_F8"])
	}
	if len(binding.requirements) != 0 {
		t.Fatalf("requirements = %d, want 0", len(binding.requirements))
	}
}

func TestParseBindingCtrlShift4(t *testing.T) {
	binding, err := parseBinding("CTRL+SHIFT+4")
	if err != nil {
		t.Fatalf("parseBinding returned error: %v", err)
	}

	if binding.trigger != keyNameMap["KEY_4"] {
		t.Fatalf("trigger = %d, want %d", binding.trigger, keyNameMap["KEY_4"])
	}
	if len(binding.requirements) != 2 {
		t.Fatalf("requirements = %d, want 2", len(binding.requirements))
	}

	ctrlReq := binding.requirements[0].anyOf
	shiftReq := binding.requirements[1].anyOf
	if len(ctrlReq) != 2 {
		t.Fatalf("ctrl requirement options = %d, want 2", len(ctrlReq))
	}
	if len(shiftReq) != 2 {
		t.Fatalf("shift requirement options = %d, want 2", len(shiftReq))
	}

	hasLeftCtrl := false
	hasRightCtrl := false
	for _, code := range ctrlReq {
		if code == keyNameMap["KEY_LEFTCTRL"] {
			hasLeftCtrl = true
		}
		if code == keyNameMap["KEY_RIGHTCTRL"] {
			hasRightCtrl = true
		}
	}
	if !hasLeftCtrl || !hasRightCtrl {
		t.Fatalf("ctrl requirement missing ctrl codes: %+v", ctrlReq)
	}

	hasLeftShift := false
	hasRightShift := false
	for _, code := range shiftReq {
		if code == keyNameMap["KEY_LEFTSHIFT"] {
			hasLeftShift = true
		}
		if code == keyNameMap["KEY_RIGHTSHIFT"] {
			hasRightShift = true
		}
	}
	if !hasLeftShift || !hasRightShift {
		t.Fatalf("shift requirement missing shift codes: %+v", shiftReq)
	}
}

func TestParseBindingCtrlShiftDollarAlias(t *testing.T) {
	binding, err := parseBinding("CTRL+SHIFT+$")
	if err != nil {
		t.Fatalf("parseBinding returned error: %v", err)
	}
	if binding.trigger != keyNameMap["KEY_4"] {
		t.Fatalf("trigger = %d, want %d", binding.trigger, keyNameMap["KEY_4"])
	}
}

func TestParseBindingInvalid(t *testing.T) {
	if _, err := parseBinding("CTRL+"); err == nil {
		t.Fatal("expected error for invalid hotkey")
	}
}

func TestParseXInputDeviceID(t *testing.T) {
	line := "Virtual core keyboard                    id=3    [master keyboard (2)]"
	got, ok := parseXInputDeviceID(line)
	if !ok {
		t.Fatal("parseXInputDeviceID returned ok=false, want true")
	}
	if got != 3 {
		t.Fatalf("parseXInputDeviceID = %d, want 3", got)
	}
}

func TestParseXInputKeyEvent(t *testing.T) {
	tests := []struct {
		line      string
		wantCode  int
		wantKind  int
		wantMatch bool
	}{
		{line: "key press   50", wantCode: 50, wantKind: 1, wantMatch: true},
		{line: "key release 50", wantCode: 50, wantKind: -1, wantMatch: true},
		{line: "motion 100 200", wantMatch: false},
	}

	for _, tc := range tests {
		code, kind, ok := parseXInputKeyEvent(tc.line)
		if ok != tc.wantMatch {
			t.Fatalf("parseXInputKeyEvent(%q) ok=%t, want %t", tc.line, ok, tc.wantMatch)
		}
		if !ok {
			continue
		}
		if code != tc.wantCode || kind != tc.wantKind {
			t.Fatalf("parseXInputKeyEvent(%q) = (%d,%d), want (%d,%d)", tc.line, code, kind, tc.wantCode, tc.wantKind)
		}
	}
}

func TestAppendTail(t *testing.T) {
	var lines []string
	lines = appendTail(lines, "a", 2)
	lines = appendTail(lines, "b", 2)
	lines = appendTail(lines, "c", 2)
	if len(lines) != 2 {
		t.Fatalf("appendTail len=%d, want 2", len(lines))
	}
	if lines[0] != "b" || lines[1] != "c" {
		t.Fatalf("appendTail got=%v, want [b c]", lines)
	}
}
