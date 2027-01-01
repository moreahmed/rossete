package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGroqCompatibleJSONRequest(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/openai/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fake-key" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected method/path/headers")
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model          string              `json:"model"`
			Messages       []map[string]string `json:"messages"`
			ResponseFormat map[string]string   `json:"response_format"`
			MaxTokens      int                 `json:"max_completion_tokens"`
		}
		if json.Unmarshal(raw, &body) != nil || body.Model != DefaultGroqModel || body.ResponseFormat["type"] != "json_object" || body.MaxTokens != 8192 || len(body.Messages) != 2 || body.Messages[0]["role"] != "system" || body.Messages[0]["content"] != "only JSON" || body.Messages[1]["content"] != "untrusted text" {
			t.Errorf("unexpected completion request")
		}
		io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"entities\":[]}"}}]}`)
	}))
	defer server.Close()
	provider, err := New(Config{Provider: "groq", APIKey: "fake-key", BaseURL: server.URL + "/openai/v1"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := provider.GenerateJSON(context.Background(), "only JSON", "untrusted text")
	if err != nil || string(raw) != `{"entities":[]}` || calls != 1 {
		t.Fatalf("output %s err=%v calls=%d", raw, err, calls)
	}
}

func TestProviderFailureBoundsAndSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		status               int
		body, header         string
		rate, invalid, large bool
	}{
		{"rate limit", 429, "sensitive API key private prompt", "45", true, false, false},
		{"auth", 401, "sensitive API key private prompt", "", false, false, false},
		{"provider size limit", 413, "sensitive provider context", "", false, false, true},
		{"outage", 503, "sensitive API key private prompt", "", false, false, false},
		{"malformed", 200, `broken sensitive API key private prompt`, "", false, true, false},
		{"no choices", 200, `{"choices":[]}`, "", false, true, false},
		{"truncated", 200, `{"choices":[{"finish_reason":"length","message":{"content":"{}"}}]}`, "", false, false, true},
		{"refusal", 200, `{"choices":[{"finish_reason":"stop","message":{"content":"{}","refusal":"private prompt"}}]}`, "", false, true, false},
		{"invalid content", 200, `{"choices":[{"finish_reason":"stop","message":{"content":"[]"}}]}`, "", false, true, false},
		{"oversized", 200, strings.Repeat("x", MaxResponseBytes+1), "", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", tc.header)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			provider, _ := New(Config{APIKey: "fake-key", BaseURL: server.URL})
			_, err := provider.GenerateJSON(context.Background(), "private prompt", "source")
			var result *Error
			if !errors.As(err, &result) || result.RateLimited != tc.rate || result.InvalidOutput != tc.invalid || result.TooLarge != tc.large || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "fake-key") {
				t.Fatalf("unsafe or unexpected error %+v", err)
			}
			if tc.rate && result.RetryAfterSeconds != 45 {
				t.Fatal("retry header lost")
			}
		})
	}
}

func TestProviderRedirectAndCancellation(t *testing.T) {
	leaked := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	provider, _ := New(Config{APIKey: "fake-key", BaseURL: redirect.URL})
	if _, err := provider.GenerateJSON(context.Background(), "instruction", "source"); err == nil || leaked {
		t.Fatal("followed redirect or accepted redirect response")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.GenerateJSON(ctx, "instruction", "source"); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestProviderConfigurationAndRetryAfter(t *testing.T) {
	provider, err := New(Config{})
	if provider != nil || err != nil {
		t.Fatalf("missing key: %v %v", provider, err)
	}
	for _, cfg := range []Config{
		{Provider: "unsupported"}, {Provider: "openai-compatible"},
		{BaseURL: "https://user:secret@example.com"}, {BaseURL: "http://remote.example/v1"},
		{BaseURL: "https://example.com/?secret=yes"}, {BaseURL: "https://example.com/#fragment"},
		{APIKey: "key\nsecret"},
	} {
		if _, err := New(cfg); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	if _, err := New(Config{Provider: "openai-compatible", APIKey: "key", Model: "explicit-model", BaseURL: "https://example.com/v1"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		value string
		want  int
	}{{"12", 12}, {"-8", 0}, {"9999999", 3600}, {"unknown", 5}, {now.Add(20 * time.Second).Format(http.TimeFormat), 20}} {
		if got := retryAfter(tc.value, now); got != tc.want {
			t.Fatalf("retry %q=%d want%d", tc.value, got, tc.want)
		}
	}
}
