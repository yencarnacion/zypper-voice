package stt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zypper/internal/config"
)

type OpenAIProvider struct {
	name     string
	apiKey   string
	baseURL  string
	model    string
	language string
	prompt   string
	client   *http.Client
}

const defaultPostProcessPromptEN = "You are an editor whose task is to make the text look good. Preserve meaning, fix punctuation/capitalization, and convert spoken punctuation words (for example: comma, period, left parenthesis, right parenthesis) into symbols."
const defaultPostProcessPromptES = "Eres un editor cuya tarea es hacer que el texto se vea bien. Conserva el significado, corrige puntuacion/mayusculas y convierte palabras de puntuacion habladas (por ejemplo: coma, punto, parentesis izquierdo, parentesis derecho) en simbolos."
const defaultPostProcessPromptBilingual = defaultPostProcessPromptEN + " " + defaultPostProcessPromptES

type openAIResp struct {
	Text string `json:"text"`
}

func NewOpenAI(cfg config.ProviderConfig) (*OpenAIProvider, error) {
	key, err := cfg.ResolveAPIKey()
	if err != nil {
		return nil, err
	}

	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}

	return &OpenAIProvider{
		name:     cfg.Kind,
		apiKey:   key,
		baseURL:  baseURL,
		model:    cfg.Model,
		language: cfg.Language,
		prompt:   resolvePostProcessPrompt(cfg.Prompt, cfg.Language),
		client:   &http.Client{Timeout: 120 * time.Second},
	}, nil
}

func (p *OpenAIProvider) Name() string {
	return p.name
}

func (p *OpenAIProvider) Transcribe(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	bodyReader, contentType := p.multipartStream(path, file)

	endpoint := p.baseURL + "/audio/transcriptions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bodyReader)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", contentType)

	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode >= 300 {
		trimmed := strings.TrimSpace(string(respBody))
		if len(trimmed) > 500 {
			trimmed = trimmed[:500] + "..."
		}
		return "", fmt.Errorf("transcription request failed: status=%d body=%s", resp.StatusCode, trimmed)
	}

	var parsed openAIResp
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("decode transcription response: %w", err)
	}

	text := strings.TrimSpace(parsed.Text)
	if text == "" {
		text = strings.TrimSpace(extractTextFallback(respBody))
	}
	if text == "" {
		trimmed := strings.TrimSpace(string(respBody))
		if len(trimmed) > 500 {
			trimmed = trimmed[:500] + "..."
		}
		return "", fmt.Errorf("transcription response did not include text (body=%s)", trimmed)
	}
	return text, nil
}

func (p *OpenAIProvider) multipartStream(path string, file *os.File) (io.Reader, string) {
	pipeReader, pipeWriter := io.Pipe()
	writer := multipart.NewWriter(pipeWriter)

	go func() {
		defer file.Close()

		if err := writer.WriteField("model", p.model); err != nil {
			_ = pipeWriter.CloseWithError(err)
			return
		}
		if p.language != "" {
			if err := writer.WriteField("language", p.language); err != nil {
				_ = pipeWriter.CloseWithError(err)
				return
			}
		}
		if p.prompt != "" {
			if err := writer.WriteField("prompt", p.prompt); err != nil {
				_ = pipeWriter.CloseWithError(err)
				return
			}
		}

		part, err := writer.CreateFormFile("file", filepath.Base(path))
		if err != nil {
			_ = pipeWriter.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, file); err != nil {
			_ = pipeWriter.CloseWithError(err)
			return
		}
		if err := writer.Close(); err != nil {
			_ = pipeWriter.CloseWithError(err)
			return
		}
		_ = pipeWriter.Close()
	}()

	return pipeReader, writer.FormDataContentType()
}

func extractTextFallback(raw []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	for _, key := range []string{"text", "transcript", "output_text"} {
		if v, ok := payload[key]; ok {
			if s := strings.TrimSpace(asString(v)); s != "" {
				return s
			}
		}
	}

	if v, ok := payload["data"]; ok {
		if s := strings.TrimSpace(findTextLike(v)); s != "" {
			return s
		}
	}
	if v, ok := payload["output"]; ok {
		if s := strings.TrimSpace(findTextLike(v)); s != "" {
			return s
		}
	}
	if v, ok := payload["result"]; ok {
		if s := strings.TrimSpace(findTextLike(v)); s != "" {
			return s
		}
	}
	return ""
}

func findTextLike(v any) string {
	switch vv := v.(type) {
	case map[string]any:
		for _, key := range []string{"text", "transcript", "output_text"} {
			if raw, ok := vv[key]; ok {
				if s := strings.TrimSpace(asString(raw)); s != "" {
					return s
				}
			}
		}
		for _, nested := range vv {
			if s := strings.TrimSpace(findTextLike(nested)); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range vv {
			if s := strings.TrimSpace(findTextLike(item)); s != "" {
				return s
			}
		}
	default:
		return asString(v)
	}
	return ""
}

func asString(v any) string {
	switch vv := v.(type) {
	case string:
		return vv
	case []byte:
		return string(vv)
	default:
		return ""
	}
}

func resolvePostProcessPrompt(rawPrompt, language string) string {
	if strings.TrimSpace(rawPrompt) != "" {
		return rawPrompt
	}

	normalized := strings.ToLower(strings.TrimSpace(language))
	switch {
	case strings.HasPrefix(normalized, "en"):
		return defaultPostProcessPromptEN
	case strings.HasPrefix(normalized, "es"):
		return defaultPostProcessPromptES
	default:
		return defaultPostProcessPromptBilingual
	}
}
