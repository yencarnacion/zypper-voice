package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultBaseURL = "https://api.openai.com/v1"
	defaultModel   = "gpt-4o-mini-transcribe"
)

type Config struct {
	Provider  ProviderConfig  `json:"provider"`
	Recording RecordingConfig `json:"recording"`
	Output    OutputConfig    `json:"output"`
	Hotkey    HotkeyConfig    `json:"hotkey"`
	Debug     bool            `json:"debug"`
}

type ProviderConfig struct {
	Kind      string `json:"kind"`
	BaseURL   string `json:"base_url"`
	APIKey    string `json:"api_key"`
	APIKeyEnv string `json:"api_key_env"`
	Model     string `json:"model"`
	Language  string `json:"language"`
	Prompt    string `json:"prompt"`
}

type RecordingConfig struct {
	SampleRate int    `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Device     string `json:"device"`
	TempDir    string `json:"temp_dir"`
}

type OutputConfig struct {
	Method      string `json:"method"`
	AppendSpace bool   `json:"append_space"`
	DryRun      bool   `json:"dry_run"`
}

type HotkeyConfig struct {
	Key string `json:"key"`
}

func Default() Config {
	return Config{
		Provider: ProviderConfig{
			Kind:      "openai",
			BaseURL:   defaultBaseURL,
			APIKeyEnv: "OPENAI_API_KEY",
			Model:     defaultModel,
		},
		Recording: RecordingConfig{
			SampleRate: 16000,
			Channels:   1,
		},
		Output: OutputConfig{
			Method:      "clipboard",
			AppendSpace: false,
		},
		Hotkey: HotkeyConfig{Key: "F8"},
	}
}

func ConfigPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "zypper", "config.json"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "zypper", "config.json"), nil
}

func EnsureDir(path string) error {
	dir := filepath.Dir(path)
	return os.MkdirAll(dir, 0o755)
}

func Save(path string, cfg Config) error {
	cfg.normalize()

	if err := EnsureDir(path); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	return os.WriteFile(path, data, 0o600)
}

func Load(path string) (Config, error) {
	cfg := Default()

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}

	cfg.normalize()
	return cfg, nil
}

func InitIfMissing(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}

	if err := Save(path, Default()); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Config) normalize() {
	defaults := Default()

	if strings.TrimSpace(c.Provider.Kind) == "" {
		c.Provider.Kind = defaults.Provider.Kind
	}
	if strings.TrimSpace(c.Provider.BaseURL) == "" {
		c.Provider.BaseURL = defaults.Provider.BaseURL
	}
	if strings.TrimSpace(c.Provider.APIKeyEnv) == "" {
		c.Provider.APIKeyEnv = defaults.Provider.APIKeyEnv
	}
	if strings.TrimSpace(c.Provider.Model) == "" {
		c.Provider.Model = defaults.Provider.Model
	}
	if c.Recording.SampleRate <= 0 {
		c.Recording.SampleRate = defaults.Recording.SampleRate
	}
	if c.Recording.Channels <= 0 {
		c.Recording.Channels = defaults.Recording.Channels
	}
	if strings.TrimSpace(c.Output.Method) == "" {
		c.Output.Method = defaults.Output.Method
	}
	if strings.TrimSpace(c.Hotkey.Key) == "" {
		c.Hotkey.Key = defaults.Hotkey.Key
	}
}

func (p ProviderConfig) ResolveAPIKey() (string, error) {
	if key := strings.TrimSpace(p.APIKey); key != "" {
		return key, nil
	}
	if env := strings.TrimSpace(p.APIKeyEnv); env != "" {
		if key := strings.TrimSpace(os.Getenv(env)); key != "" {
			return key, nil
		}
		return "", fmt.Errorf("missing API key in env %q", env)
	}
	return "", errors.New("missing API key: set provider.api_key or provider.api_key_env")
}
