package stt

import (
	"context"
	"fmt"
	"strings"

	"zypper/internal/config"
)

type Provider interface {
	Name() string
	Transcribe(ctx context.Context, path string) (string, error)
}

func New(cfg config.ProviderConfig) (Provider, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Kind)) {
	case "openai", "openai_compatible":
		return NewOpenAI(cfg)
	default:
		return nil, fmt.Errorf("unsupported provider kind %q", cfg.Kind)
	}
}
