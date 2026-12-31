package search

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/documents"
)

const testWorld = "11111111-1111-4111-8111-111111111111"
const testID = "22222222-2222-4222-8222-222222222222"
const testSecret = "stable-search-signing-secret-32-bytes-long"

type scopeStub struct {
	nodes []documents.Node
	err   *documents.ServiceError
}

func (s scopeStub) SearchScope(context.Context, accounts.Principal, string) ([]documents.Node, *documents.ServiceError) {
	return s.nodes, s.err
}

type repoStub struct {
	items  []Result
	ids    []string
	called bool
	err    error
}

func (r *repoStub) Search(_ context.Context, _ string, _ Filter, ids []string, _ pageCursor) ([]Result, bool, error) {
	r.called = true
	r.ids = ids
	return r.items, false, r.err
}
func (r *repoStub) ValidCardType(context.Context, string, string) (bool, error) { return true, nil }

func TestValidation(t *testing.T) {
	for _, f := range []Filter{{Query: " "}, {Query: strings.Repeat("猫", 201)}, {Query: "ok", Kinds: []string{"media"}}, {Query: "ok", Kinds: []string{"card", "card"}}, {Query: "ok", CardTypeID: testID, Kinds: []string{"folder"}}, {Query: "ok", Limit: 51}} {
		if _, e := normalize(f); e == nil {
			t.Fatalf("accepted invalid filter %#v", f)
		}
	}
	f, e := normalize(Filter{Query: "  猫  "})
	if e != nil || f.Query != "猫" || f.Limit != 20 {
		t.Fatal(f, e)
	}
}

func TestCursorBindingAndTampering(t *testing.T) {
	s := NewService(nil, nil, testSecret)
	actor := accounts.Principal{AccountID: testID}
	f, _ := normalize(Filter{Query: "river"})
	binding := s.binding(actor, testWorld, f)
	encoded := s.encode(pageCursor{Binding: binding, Score: 1.25, Kind: "card", ID: testID})
	if _, ok := s.decode(encoded, binding); !ok {
		t.Fatal("valid cursor rejected")
	}
	for _, value := range []string{encoded + "x", "broken", encoded[:len(encoded)-3]} {
		if _, ok := s.decode(value, binding); ok {
			t.Fatal("tampered cursor accepted")
		}
	}
	for _, changed := range []string{"world", "caller", "query", "filters"} {
		otherActor := actor
		otherWorld := testWorld
		otherFilter := f
		switch changed {
		case "world":
			otherWorld = testID
		case "caller":
			otherActor.AccountID = testWorld
		case "query":
			otherFilter.Query = "sea"
		case "filters":
			otherFilter.Kinds = []string{"card"}
		}
		if _, ok := s.decode(encoded, s.binding(otherActor, otherWorld, otherFilter)); ok {
			t.Fatal("cursor accepted changed", changed)
		}
	}
}

func TestAuthorizationBeforeRepositoryAndPagination(t *testing.T) {
	actor := accounts.Principal{AccountID: testID, Status: accounts.StatusActive}
	repo := &repoStub{}
	s := NewService(repo, scopeStub{err: &documents.ServiceError{Status: 503, Code: "service_unavailable"}}, testSecret)
	if _, e := s.Search(context.Background(), actor, testWorld, Filter{Query: "river"}); e == nil || e.Status != 503 || repo.called {
		t.Fatal("authorization did not fail closed")
	}
	repo.items = []Result{{ID: testID, Kind: "card", Score: 2}, {ID: testWorld, Kind: "folder", Score: 1}}
	s.documents = scopeStub{nodes: []documents.Node{{ID: testID}}}
	page, e := s.Search(context.Background(), actor, testWorld, Filter{Query: "river", Limit: 1})
	if e != nil || !page.HasMore || page.NextCursor == nil || len(page.Items) != 1 || len(repo.ids) != 1 || repo.ids[0] != testID {
		t.Fatal(page, e, repo.ids)
	}
	repo.err = errors.New("dependency failed")
	if _, e := s.Search(context.Background(), actor, testWorld, Filter{Query: "river"}); e == nil || e.Status != 503 {
		t.Fatal("repository failure not surfaced")
	}
}

func TestPreviousRankingCursorRequiresFreshSearch(t *testing.T) {
	actor := accounts.Principal{AccountID: testID, Status: accounts.StatusActive}
	repo := &repoStub{}
	s := NewService(repo, scopeStub{}, testSecret)
	f, _ := normalize(Filter{Query: "river"})
	raw, _ := json.Marshal([]any{"search-v1", actor.AccountID, testWorld, f.Query, f.Kinds, f.CardTypeID, f.Limit})
	oldHash := sha256.Sum256(raw)
	f.Cursor = s.encode(pageCursor{Binding: hex.EncodeToString(oldHash[:]), Score: 101.2, Kind: "card", ID: testID})
	if _, err := s.Search(context.Background(), actor, testWorld, f); err == nil || err.Status != 400 || err.Code != "invalid_cursor" || repo.called {
		t.Fatal("previous ranking cursor was not rejected before search", err)
	}
}

func TestAllowListedExtraction(t *testing.T) {
	card := cards.Card{Properties: map[string]any{"bio": "visible biography", "secret": "hidden secret", "reference": map[string]any{"cardId": "secret-id"}}, ContentBlocks: []cards.ContentBlock{{Type: "text", Data: map[string]any{"text": "<b>readable</b>", "internal": "private"}}, {Type: "opaque", Data: map[string]any{"text": "private opaque"}}}}
	typ := cards.CardType{Status: cards.CardTypeStatusActive, PropertyDefinitions: []cards.CardPropertyDefinition{{Key: "bio", Kind: cards.PropertyKindText}, {Key: "reference", Kind: cards.PropertyKindCardReference}}}
	text := cardText(card, typ)
	if !strings.Contains(text, "visible biography") || !strings.Contains(text, "readable") || strings.Contains(text, "private") || strings.Contains(text, "secret") || strings.Contains(text, "<b>") {
		t.Fatal(text)
	}
	pm := map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "ocean", "attrs": map[string]any{"secret": "hidden"}}, map[string]any{"type": "opaque", "text": "hidden"}}}}}
	if text := proseText(pm, 0); strings.TrimSpace(text) != "ocean" {
		t.Fatal(text)
	}
}
