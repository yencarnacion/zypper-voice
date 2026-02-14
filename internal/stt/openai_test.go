package stt

import (
	"strings"
	"testing"
)

func TestExtractTextFallback(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "text",
			raw:  `{"text":"hello world"}`,
			want: "hello world",
		},
		{
			name: "transcript",
			raw:  `{"transcript":"hello world"}`,
			want: "hello world",
		},
		{
			name: "nested result",
			raw:  `{"result":{"output_text":"hello world"}}`,
			want: "hello world",
		},
		{
			name: "nested array data",
			raw:  `{"data":[{"type":"transcript","text":"hello world"}]}`,
			want: "hello world",
		},
		{
			name: "missing",
			raw:  `{"ok":true}`,
			want: "",
		},
	}

	for _, tc := range tests {
		got := extractTextFallback([]byte(tc.raw))
		if got != tc.want {
			t.Fatalf("%s: extractTextFallback() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestResolvePostProcessPromptEnglish(t *testing.T) {
	got := resolvePostProcessPrompt("", "en")
	if !strings.Contains(got, "You are an editor whose task is to make the text look good.") {
		t.Fatalf("english prompt missing editor instruction: %q", got)
	}
}

func TestResolvePostProcessPromptSpanish(t *testing.T) {
	got := resolvePostProcessPrompt("", "es-MX")
	if !strings.Contains(got, "Eres un editor cuya tarea es hacer que el texto se vea bien.") {
		t.Fatalf("spanish prompt missing editor instruction: %q", got)
	}
}

func TestResolvePostProcessPromptPreservesCustom(t *testing.T) {
	want := "custom prompt"
	got := resolvePostProcessPrompt(want, "en")
	if got != want {
		t.Fatalf("resolvePostProcessPrompt() = %q, want %q", got, want)
	}
}

func TestResolvePostProcessPromptBilingualFallback(t *testing.T) {
	got := resolvePostProcessPrompt("", "")
	if !strings.Contains(got, "You are an editor whose task is to make the text look good.") {
		t.Fatalf("fallback prompt missing english instruction: %q", got)
	}
	if !strings.Contains(got, "Eres un editor cuya tarea es hacer que el texto se vea bien.") {
		t.Fatalf("fallback prompt missing spanish instruction: %q", got)
	}
}
