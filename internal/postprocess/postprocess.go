package postprocess

import (
	"regexp"
	"strings"
)

type replacementRule struct {
	pattern *regexp.Regexp
	value   string
}

var englishRules = []replacementRule{
	{pattern: regexp.MustCompile(`(?i)\bleft[ \t]+parenthesis\b`), value: "("},
	{pattern: regexp.MustCompile(`(?i)\bright[ \t]+parenthesis\b`), value: ")"},
	{pattern: regexp.MustCompile(`(?i)\bcomma\b`), value: ","},
	{pattern: regexp.MustCompile(`(?i)\bperiod\b`), value: "."},
}

var spanishRules = []replacementRule{
	{pattern: regexp.MustCompile(`(?i)\bpar[ée]ntesis[ \t]+izquierdo\b`), value: "("},
	{pattern: regexp.MustCompile(`(?i)\bpar[ée]ntesis[ \t]+derecho\b`), value: ")"},
	{pattern: regexp.MustCompile(`(?i)\bcoma\b`), value: ","},
	{pattern: regexp.MustCompile(`(?i)\bpunto\b`), value: "."},
}

var (
	spaceBeforePunctuation = regexp.MustCompile(`[ \t]+([,.;:!?])`)
	spaceAfterOpenParen    = regexp.MustCompile(`\([ \t]+`)
	spaceBeforeCloseParen  = regexp.MustCompile(`[ \t]+\)`)
)

func Apply(text, language string) string {
	processed := strings.TrimSpace(text)
	if processed == "" {
		return ""
	}

	for _, rule := range rulesForLanguage(language) {
		processed = rule.pattern.ReplaceAllString(processed, rule.value)
	}

	processed = spaceBeforePunctuation.ReplaceAllString(processed, `$1`)
	processed = spaceAfterOpenParen.ReplaceAllString(processed, "(")
	processed = spaceBeforeCloseParen.ReplaceAllString(processed, ")")

	return strings.TrimSpace(processed)
}

func rulesForLanguage(language string) []replacementRule {
	normalized := strings.ToLower(strings.TrimSpace(language))
	switch {
	case strings.HasPrefix(normalized, "en"):
		return englishRules
	case strings.HasPrefix(normalized, "es"):
		return spanishRules
	default:
		out := make([]replacementRule, 0, len(englishRules)+len(spanishRules))
		out = append(out, englishRules...)
		out = append(out, spanishRules...)
		return out
	}
}
