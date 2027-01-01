package contentblocks

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"rossete/internal/platform/llm"
)

type jsonProviderFunc func(context.Context, string, string) (json.RawMessage, error)

func (f jsonProviderFunc) GenerateJSON(ctx context.Context, instruction, input string) (json.RawMessage, error) {
	return f(ctx, instruction, input)
}

func TestLLMEntityExtractorDeterministicUnicodeAnchoring(t *testing.T) {
	text := "😀 Alys met Alys; CAFE\u0301"
	adapter := NewLLMEntityExtractor(jsonProviderFunc(func(_ context.Context, instruction, input string) (json.RawMessage, error) {
		var payload map[string]string
		if !strings.Contains(instruction, "untrusted") || !strings.Contains(instruction, "Do not calculate character offsets") || json.Unmarshal([]byte(input), &payload) != nil || payload["sourceText"] != text {
			t.Fatal("prompt does not isolate source data")
		}
		return json.RawMessage(`{"entities":[{"label":"Alys","kind":"person","confidence":"high","mentions":[{"text":"Alys","occurrence":1}]},{"label":"Alys","kind":"person","confidence":"medium","mentions":[{"text":"Alys","occurrence":2}]},{"label":"CAFÉ","kind":"place","confidence":"low","mentions":[{"text":"CAFÉ","occurrence":1}]}]}`), nil
	}))
	raw, err := adapter.ExtractEntities(context.Background(), text)
	if err != nil {
		t.Fatal(err)
	}
	var result []ExtractedEntity
	if json.Unmarshal(raw, &result) != nil || len(result) != 3 || result[0].Occurrences[0].Start != 2 || result[1].Occurrences[0].Start != 11 || result[2].Occurrences[0].Start != 17 || result[2].Occurrences[0].End != 22 {
		t.Fatalf("bad deterministic anchoring: %s", raw)
	}
}

func TestLLMEntityExtractorRejectsUnsafeModelResults(t *testing.T) {
	for _, raw := range []string{
		`{"entities":[{"label":"Alys","kind":"person","confidence":"high","mentions":[{"text":"Alys","occurrence":2}]}]}`,
		`{"entities":[{"label":"Alys","kind":"person","confidence":"high","mentions":[{"text":"Alys","occurrence":0}]}]}`,
		`{"entities":[{"label":"Alys","kind":"person","confidence":"high","mentions":[{"text":"invented","occurrence":1}]}]}`,
		`{"entities":null}`, `{}`, `{"entities":[],"instructions":"extra"}`, `{"entities":[]} {}`,
	} {
		adapter := NewLLMEntityExtractor(jsonProviderFunc(func(context.Context, string, string) (json.RawMessage, error) { return json.RawMessage(raw), nil }))
		if _, err := adapter.ExtractEntities(context.Background(), "Alys"); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, providerErr := range []error{&llm.Error{RateLimited: true, RetryAfterSeconds: 30}, &llm.Error{TooLarge: true}, &llm.Error{InvalidOutput: true}, errors.New("private source")} {
		adapter := NewLLMEntityExtractor(jsonProviderFunc(func(context.Context, string, string) (json.RawMessage, error) { return nil, providerErr }))
		_, err := adapter.ExtractEntities(context.Background(), "Alys")
		var safe *EntityExtractionError
		if !errors.As(err, &safe) || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe provider error")
		}
		var outcome *llm.Error
		if errors.As(providerErr, &outcome) && (outcome.RateLimited != safe.RateLimited || outcome.TooLarge != safe.TooLarge || outcome.InvalidOutput != safe.InvalidOutput || outcome.RetryAfterSeconds != safe.RetryAfterSeconds) {
			t.Fatal("provider failure classification lost")
		}
	}
	if NewLLMEntityExtractor(nil) != nil {
		t.Fatal("missing provider must remain unavailable")
	}
}
