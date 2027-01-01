package worlds

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestHTTPWorldCreateIdempotency(t *testing.T) {
	f := newWorldFixture(t)
	key := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	headers := map[string]string{"Idempotency-Key": key}

	first := f.request(http.MethodPost, "/api/v1/worlds", "owner", `{"name":"Replayed"}`, headers)
	if first.Code != http.StatusCreated {
		t.Fatalf("first create status = %d body=%s", first.Code, first.Body.String())
	}
	created := decodeWorld(t, first)

	second := f.request(http.MethodPost, "/api/v1/worlds", "owner", `{"name":"Replayed"}`, headers)
	if second.Code != http.StatusCreated {
		t.Fatalf("replay status = %d body=%s", second.Code, second.Body.String())
	}
	replayed := decodeWorld(t, second)
	if replayed.ID != created.ID || replayed.Version != created.Version {
		t.Fatalf("replay returned different world: first=%+v replay=%+v", created, replayed)
	}
	if second.Header().Get("ETag") != `"1"` {
		t.Fatalf("replay ETag = %q", second.Header().Get("ETag"))
	}
	if len(f.repo.AuditEntries()) != 1 {
		t.Fatalf("replay wrote extra audit entries: %d", len(f.repo.AuditEntries()))
	}

	// Keys are scoped per actor: another account using the same key gets its own World.
	other := f.request(http.MethodPost, "/api/v1/worlds", "admin", `{"name":"Other"}`, headers)
	if other.Code != http.StatusCreated {
		t.Fatalf("other actor create status = %d body=%s", other.Code, other.Body.String())
	}
	if decodeWorld(t, other).ID == created.ID {
		t.Fatal("idempotency key leaked across actors")
	}

	invalid := f.request(http.MethodPost, "/api/v1/worlds", "owner", `{"name":"Bad"}`, map[string]string{
		"Idempotency-Key": "not-a-uuid",
	})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid idempotency key status = %d body=%s", invalid.Code, invalid.Body.String())
	}
	var payload ErrorResponse
	if err := json.Unmarshal(invalid.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if payload.Code != "invalid_idempotency_key" {
		t.Fatalf("invalid idempotency key code = %q", payload.Code)
	}
}

func TestMemoryWorldCreateIdempotencyExpires(t *testing.T) {
	f := newWorldFixture(t)
	key := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	headers := map[string]string{"Idempotency-Key": key}
	first := f.request(http.MethodPost, "/api/v1/worlds", "owner", `{"name":"Expiring"}`, headers)
	if first.Code != http.StatusCreated {
		t.Fatalf("first create status = %d", first.Code)
	}
	// Move the service clock beyond the retention window and reuse the key.
	f.service.now = func() time.Time { return f.clock.Add(WorldCreationIdempotencyRetention + time.Hour) }
	second := f.request(http.MethodPost, "/api/v1/worlds", "owner", `{"name":"Expiring"}`, headers)
	if second.Code != http.StatusCreated {
		t.Fatalf("expired key create status = %d", second.Code)
	}
	if decodeWorld(t, second).ID == decodeWorld(t, first).ID {
		t.Fatal("expired idempotency key unexpectedly replayed old world")
	}
	if len(f.repo.AuditEntries()) != 2 {
		t.Fatalf("expected 2 audit entries, got %d", len(f.repo.AuditEntries()))
	}
}
