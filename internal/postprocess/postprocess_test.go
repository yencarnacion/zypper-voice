package postprocess

import "testing"

func TestApplyEnglish(t *testing.T) {
	got := Apply("hello comma world period left parenthesis test right parenthesis", "en")
	want := "hello, world. (test)"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

func TestApplySpanish(t *testing.T) {
	got := Apply("hola coma mundo punto paréntesis izquierdo prueba paréntesis derecho", "es")
	want := "hola, mundo. (prueba)"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

func TestApplySpanishWithoutAccent(t *testing.T) {
	got := Apply("hola coma mundo punto parentesis izquierdo prueba parentesis derecho", "es-MX")
	want := "hola, mundo. (prueba)"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

func TestApplyUnknownLanguageSupportsBoth(t *testing.T) {
	got := Apply("hello comma world punto", "")
	want := "hello, world."
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}

func TestApplyLanguageScopedRules(t *testing.T) {
	got := Apply("paciente en coma estable", "en")
	want := "paciente en coma estable"
	if got != want {
		t.Fatalf("Apply() = %q, want %q", got, want)
	}
}
