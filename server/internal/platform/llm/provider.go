// Package llm owns provider-neutral JSON generation and HTTP LLM integrations.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultGroqBaseURL = "https://api.groq.com/openai/v1"
const DefaultGroqModel = "openai/gpt-oss-20b"
const MaxResponseBytes = 1 << 20

// JSONProvider is independent of any vendor's SDK, message types, or transport.
// Other providers can implement this interface without changing feature code.
type JSONProvider interface {
	GenerateJSON(ctx context.Context, instruction, input string) (json.RawMessage, error)
}

type Config struct{ Provider, APIKey, Model, BaseURL string }

// Error carries safe outcomes only. Provider bodies, credentials and network
// error strings must never enter errors returned from this package.
type Error struct {
	RateLimited, InvalidOutput, TooLarge bool
	RetryAfterSeconds                    int
}

func (*Error) Error() string { return "LLM request failed" }

// New supports Groq initially and explicitly configured OpenAI-compatible APIs.
// A missing key yields no provider so ordinary non-AI work remains available.
func New(cfg Config) (JSONProvider, error) {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	if cfg.Provider == "" {
		cfg.Provider = "groq"
	}
	switch cfg.Provider {
	case "groq":
		if cfg.BaseURL == "" {
			cfg.BaseURL = DefaultGroqBaseURL
		}
		if cfg.Model == "" {
			cfg.Model = DefaultGroqModel
		}
	case "openai-compatible":
		if cfg.Model == "" || cfg.BaseURL == "" {
			return nil, errors.New("openai-compatible LLM requires ROSSETE_LLM_MODEL and ROSSETE_LLM_BASE_URL")
		}
	default:
		return nil, errors.New("ROSSETE_LLM_PROVIDER must be groq or openai-compatible")
	}
	parsed, err := url.Parse(cfg.BaseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return nil, errors.New("ROSSETE_LLM_BASE_URL must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1")) {
		return nil, errors.New("ROSSETE_LLM_BASE_URL requires HTTPS except on loopback")
	}
	if strings.ContainsAny(cfg.APIKey, "\r\n") {
		return nil, errors.New("ROSSETE_LLM_API_KEY must not contain newlines")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, nil
	}
	client := &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &chatProvider{apiKey: cfg.APIKey, model: cfg.Model, endpoint: strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions", client: client}, nil
}

type chatProvider struct {
	apiKey, model, endpoint string
	client                  *http.Client
}

func (p *chatProvider) GenerateJSON(ctx context.Context, instruction, input string) (json.RawMessage, error) {
	requestBody, err := json.Marshal(struct {
		Model          string              `json:"model"`
		Messages       []map[string]string `json:"messages"`
		ResponseFormat map[string]string   `json:"response_format"`
		Temperature    int                 `json:"temperature"`
		MaxTokens      int                 `json:"max_completion_tokens"`
	}{p.model, []map[string]string{{"role": "system", "content": instruction}, {"role": "user", "content": input}}, map[string]string{"type": "json_object"}, 0, 8192})
	if err != nil {
		return nil, &Error{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return nil, &Error{}
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	response, err := p.client.Do(req)
	if err != nil {
		return nil, &Error{}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return nil, &Error{RateLimited: true, RetryAfterSeconds: retryAfter(response.Header.Get("Retry-After"), time.Now())}
	}
	if response.StatusCode == http.StatusRequestEntityTooLarge {
		return nil, &Error{TooLarge: true}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, &Error{}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, &Error{}
	}
	if len(raw) > MaxResponseBytes {
		return nil, &Error{TooLarge: true}
	}
	var envelope struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Choices) != 1 {
		return nil, &Error{InvalidOutput: true}
	}
	choice := envelope.Choices[0]
	if choice.FinishReason == "length" {
		return nil, &Error{TooLarge: true}
	}
	if choice.FinishReason != "stop" || choice.Message.Refusal != "" || !json.Valid([]byte(choice.Message.Content)) || !strings.HasPrefix(strings.TrimSpace(choice.Message.Content), "{") {
		return nil, &Error{InvalidOutput: true}
	}
	return json.RawMessage(choice.Message.Content), nil
}

func retryAfter(value string, now time.Time) int {
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		if when, dateErr := http.ParseTime(value); dateErr == nil {
			seconds = int(math.Ceil(when.Sub(now).Seconds()))
		} else {
			seconds = 5
		}
	}
	if seconds < 0 {
		return 0
	}
	if seconds > 3600 {
		return 3600
	}
	return seconds
}
