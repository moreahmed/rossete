package contentblocks

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/worlds"
)

type cardAccessFunc func(context.Context, accounts.Principal, string, string) (cards.Card, *cards.ServiceError)

func (f cardAccessFunc) GetCard(ctx context.Context, actor accounts.Principal, worldID, cardID string) (cards.Card, *cards.ServiceError) {
	return f(ctx, actor, worldID, cardID)
}

func mentionNode(id, label string) map[string]any {
	return map[string]any{"type": "cardMention", "attrs": map[string]any{"cardId": id, "label": label}}
}

func mentionData(nodes ...any) json.RawMessage {
	encoded, _ := json.Marshal(map[string]any{"content": map[string]any{
		"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": nodes}},
	}})
	return encoded
}

func TestCardMentionSchema(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing attrs", func(n map[string]any) { delete(n, "attrs") }},
		{"null attrs", func(n map[string]any) { n["attrs"] = nil }},
		{"missing ID", func(n map[string]any) { delete(n["attrs"].(map[string]any), "cardId") }},
		{"invalid UUID", func(n map[string]any) { n["attrs"].(map[string]any)["cardId"] = "invalid" }},
		{"padded UUID", func(n map[string]any) { n["attrs"].(map[string]any)["cardId"] = " " + testUUID(400) }},
		{"missing label", func(n map[string]any) { delete(n["attrs"].(map[string]any), "label") }},
		{"numeric label", func(n map[string]any) { n["attrs"].(map[string]any)["label"] = 1 }},
		{"empty label", func(n map[string]any) { n["attrs"].(map[string]any)["label"] = "" }},
		{"untrimmed label", func(n map[string]any) { n["attrs"].(map[string]any)["label"] = " Alys " }},
		{"too long label", func(n map[string]any) { n["attrs"].(map[string]any)["label"] = strings.Repeat("界", 201) }},
		{"extra World", func(n map[string]any) { n["attrs"].(map[string]any)["worldId"] = testUUID(2) }},
		{"extra property", func(n map[string]any) { n["html"] = "<script>" }},
		{"marks", func(n map[string]any) { n["marks"] = []any{} }},
		{"text", func(n map[string]any) { n["text"] = "Alys" }},
		{"children", func(n map[string]any) { n["content"] = []any{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := mentionNode(testUUID(400), "Alys")
			tc.mutate(node)
			err := NewTextProvider().Validate(ValidationContext{}, 1, mentionData(node))
			assertProblem(t, err, http.StatusUnprocessableEntity, "validation_error")
			if len(err.FieldErrors["data.content"]) == 0 {
				t.Fatalf("missing content field error: %+v", err)
			}
		})
	}
	for _, parent := range []string{"doc", "codeBlock", "bulletList"} {
		t.Run("reject parent "+parent, func(t *testing.T) {
			content := map[string]any{"type": parent, "content": []any{mentionNode(testUUID(400), "Alys")}}
			if parent != "doc" {
				content = map[string]any{"type": "doc", "content": []any{content}}
			}
			data, _ := json.Marshal(map[string]any{"content": content})
			assertProblem(t, NewTextProvider().Validate(ValidationContext{}, 1, data), http.StatusUnprocessableEntity, "validation_error")
		})
	}
	// Labels count Unicode characters rather than UTF-8 bytes; UUID case is
	// preserved in storage and normalized only for lookups/comparison.
	id := "abcdefab-abcd-4abc-8abc-abcdefabcdef"
	data := mentionData(mentionNode(strings.ToUpper(id), strings.Repeat("界", 200)))
	vc := ValidationContext{WorldID: testUUID(1), Cards: cardAccessFunc(func(_ context.Context, _ accounts.Principal, worldID, cardID string) (cards.Card, *cards.ServiceError) {
		if cardID != id {
			t.Fatalf("lookup ID = %s", cardID)
		}
		return cards.Card{ID: id, WorldID: worldID, Status: cards.CardStatusActive}, nil
	})}
	if err := NewTextProvider().Validate(vc, 1, data); err != nil {
		t.Fatalf("valid mention rejected: %+v", err)
	}
	vc.PreviousData = mentionData(mentionNode(id, "Earlier snapshot"))
	vc.Cards = nil
	if err := NewTextProvider().Validate(vc, 1, data); err != nil {
		t.Fatalf("case-only ID change did not preserve historical reference: %+v", err)
	}
}

type mentionDocumentAccess struct{ readable bool }

func (d *mentionDocumentAccess) CanReadDocument(context.Context, accounts.Principal, string, string) (bool, error) {
	return d.readable, nil
}

func (d *mentionDocumentAccess) CanWriteDocument(context.Context, accounts.Principal, string, string) (bool, error) {
	return d.readable, nil
}

func mentionCardService(f *testFixture) (*cards.Service, *cards.MemoryRepository, *mentionDocumentAccess) {
	worldRepo := worlds.NewMemoryRepository()
	for _, worldID := range []string{f.worldID, f.otherWorldID} {
		worldRepo.Seed(worlds.World{ID: worldID, OwnerAccountID: f.ownerID, Status: worlds.StatusActive})
	}
	repo := cards.NewMemoryRepository()
	service := cards.NewService(repo, worldRepo)
	docAccess := &mentionDocumentAccess{readable: true}
	service.SetDocumentAccess(docAccess)
	f.service.SetCardAccess(service)
	return service, repo, docAccess
}

func TestCardMentionSaveAuthorizationAndHistoricalLifecycle(t *testing.T) {
	f := newTestFixture()
	_, cardRepo, docAccess := mentionCardService(f)
	id, otherID, hiddenID := testUUID(400), testUUID(401), testUUID(402)
	parentID := testUUID(403)
	card := cards.Card{ID: id, WorldID: f.worldID, Name: "Alys", Status: cards.CardStatusActive}
	cardRepo.SeedCard(card) // Untyped Cards are valid targets.
	cardRepo.SeedCard(cards.Card{ID: otherID, WorldID: f.otherWorldID, Name: "Other World secret", Status: cards.CardStatusActive})
	cardRepo.SeedCard(cards.Card{ID: hiddenID, WorldID: f.worldID, Name: "Hidden secret", ParentDocumentID: &parentID, Status: cards.CardStatusActive})
	draft := mentionData(map[string]any{"type": "text", "text": "Meet "}, mentionNode(id, "Alys"))
	created := mustCreate(t, f, f.owner, versionTag(1), testUUID(410), CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: draft})
	if created.Version != 2 || !reflect.DeepEqual(created.Block.Data, draft) {
		t.Fatalf("mention changed during persistence: %+v", created)
	}
	// Missing, cross-World, and hidden targets fail without disclosing names;
	// a document write permission alone never authorizes Card insertion.
	docAccess.readable = false
	for _, target := range []string{testUUID(499), otherID, hiddenID} {
		_, err := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(2), UpdateRequest{Data: mentionData(mentionNode(target, "snapshot"))})
		assertProblem(t, err, http.StatusUnprocessableEntity, "validation_error")
		if len(err.FieldErrors["data.content.content[0].content[0].attrs.cardId"]) == 0 || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe or unmapped validation error: %+v", err)
		}
	}
	// A rename does not rewrite the saved snapshot on read.
	card.Name = "Queen Alys"
	cardRepo.SeedCard(card)
	got, err := f.service.Get(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID)
	if err != nil || !reflect.DeepEqual(got.Block.Data, draft) {
		t.Fatalf("read rewrote mention: %+v error=%+v", got, err)
	}
	// Later deletion keeps the persisted reference saveable, but new creates
	// and retargets to deleted Cards remain invalid.
	card.Status = cards.CardStatusDeleted
	cardRepo.SeedCard(card)
	_, err = f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(2), "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: draft})
	assertProblem(t, err, http.StatusUnprocessableEntity, "validation_error")
	if len(f.repo.Audits()) != 1 || mustList(t, f, f.owner, f.worldID, f.docID).Version != 2 {
		t.Fatal("failed validation changed audit or collection version")
	}
	replay := mustCreate(t, f, f.owner, versionTag(1), testUUID(410), CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: draft})
	if replay.Block.ID != created.Block.ID || replay.Version != 2 {
		t.Fatalf("idempotent replay rejected historical mention: %+v", replay)
	}
	updatedDraft := mentionData(map[string]any{"type": "text", "text": "Remember "}, mentionNode(id, "Alys"))
	updated, err := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(2), UpdateRequest{Data: updatedDraft})
	if err != nil || updated.Version != 3 || !reflect.DeepEqual(updated.Block.Data, updatedDraft) {
		t.Fatalf("historical mention update: %+v error=%+v", updated, err)
	}
	// Existing references also survive later read-access loss.
	card.Status, card.ParentDocumentID = cards.CardStatusActive, &parentID
	cardRepo.SeedCard(card)
	_, err = f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(3), UpdateRequest{Data: updatedDraft})
	if err != nil {
		t.Fatalf("historical inaccessible mention rejected: %+v", err)
	}
}

func TestCardMentionLookupFailureAndDeduplication(t *testing.T) {
	f := newTestFixture()
	id := testUUID(400)
	calls := 0
	f.service.SetCardAccess(cardAccessFunc(func(_ context.Context, actor accounts.Principal, worldID, cardID string) (cards.Card, *cards.ServiceError) {
		calls++
		if actor != f.owner || worldID != f.worldID || cardID != id {
			t.Fatalf("incorrect lookup scope: actor=%+v world=%s card=%s", actor, worldID, cardID)
		}
		return cards.Card{}, &cards.ServiceError{Status: 503, Code: "service_unavailable", Message: "private dependency detail"}
	}))
	data := mentionData(mentionNode(id, "Alys"), mentionNode(id, "Alys"))
	_, err := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(1), "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: data})
	assertProblem(t, err, 503, "service_unavailable")
	if strings.Contains(err.Error(), "private") || mustList(t, f, f.owner, f.worldID, f.docID).Version != 1 || len(f.repo.Audits()) != 0 {
		t.Fatalf("lookup failure leaked details or mutated state: %+v", err)
	}
	calls = 0
	f.service.SetCardAccess(cardAccessFunc(func(_ context.Context, _ accounts.Principal, worldID, cardID string) (cards.Card, *cards.ServiceError) {
		calls++
		return cards.Card{ID: cardID, WorldID: worldID, Status: cards.CardStatusActive}, nil
	}))
	created := mustCreate(t, f, f.owner, versionTag(1), "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: data})
	if calls != 1 {
		t.Fatalf("duplicate target lookups = %d, want 1", calls)
	}
	// Historical IDs remain saveable during a dependency outage without doing
	// any target lookup.
	f.service.SetCardAccess(nil)
	_, err = f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(2), UpdateRequest{Data: data})
	if err != nil {
		t.Fatalf("unchanged mention depended on lookup: %+v", err)
	}
}

func TestCardMentionHTTPRoundTripAndErrors(t *testing.T) {
	f := newHandlerFixture()
	_, repo, _ := mentionCardService(f.testFixture)
	id := testUUID(400)
	card := cards.Card{ID: id, WorldID: f.worldID, Name: "Alys", Status: cards.CardStatusActive}
	repo.SeedCard(card)
	draft := mentionData(mentionNode(id, "Alys"))
	body, _ := json.Marshal(map[string]any{"type": "text", "schemaVersion": 1, "data": draft})
	created := f.request(t, http.MethodPost, f.base, string(body), map[string]string{"If-Match": versionTag(1)})
	if created.Code != http.StatusCreated || created.Header().Get("ETag") != versionTag(2) {
		t.Fatalf("create status=%d etag=%s body=%s", created.Code, created.Header().Get("ETag"), created.Body.String())
	}
	var block Block
	decodeBody(t, created, &block)
	got := f.request(t, http.MethodGet, f.base+"/"+block.ID, "", nil)
	var read Block
	decodeBody(t, got, &read)
	if got.Code != 200 || string(read.Data) != string(draft) {
		t.Fatalf("mention did not round-trip: status=%d body=%s", got.Code, got.Body.String())
	}
	body, _ = json.Marshal(map[string]any{"data": mentionData(mentionNode(testUUID(499), "Unavailable"))})
	invalid := f.request(t, http.MethodPatch, f.base+"/"+block.ID, string(body), map[string]string{"If-Match": versionTag(2)})
	var problem ServiceError
	decodeBody(t, invalid, &problem)
	if invalid.Code != 422 || problem.Code != "validation_error" || len(problem.FieldErrors) == 0 {
		t.Fatalf("missing mention error envelope: status=%d body=%s", invalid.Code, invalid.Body.String())
	}
	// A deleted target does not break normal HTTP saves of persisted mentions.
	card.Status = cards.CardStatusDeleted
	repo.SeedCard(card)
	body, _ = json.Marshal(map[string]any{"data": draft})
	saved := f.request(t, http.MethodPatch, f.base+"/"+block.ID, string(body), map[string]string{"If-Match": versionTag(2)})
	if saved.Code != 200 || saved.Header().Get("ETag") != versionTag(3) {
		t.Fatalf("historical mention save: status=%d body=%s", saved.Code, saved.Body.String())
	}
	stale := f.request(t, http.MethodPatch, f.base+"/"+block.ID, string(body), map[string]string{"If-Match": versionTag(2)})
	if stale.Code != 412 || stale.Header().Get("ETag") != versionTag(3) {
		t.Fatalf("stale mention save: status=%d etag=%s body=%s", stale.Code, stale.Header().Get("ETag"), stale.Body.String())
	}
}

func TestCardMentionConcurrentRetargetUsesPersistedVersion(t *testing.T) {
	f := newTestFixture()
	_, cardRepo, _ := mentionCardService(f)
	a, b := testUUID(400), testUUID(401)
	for _, id := range []string{a, b} {
		cardRepo.SeedCard(cards.Card{ID: id, WorldID: f.worldID, Status: cards.CardStatusActive})
	}
	created := mustCreate(t, f, f.owner, versionTag(1), "", CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: mentionData(mentionNode(a, "A"))})
	start := make(chan struct{})
	results := make(chan *ServiceError, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(2), UpdateRequest{Data: mentionData(mentionNode(b, "B"))})
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if err.Status == 412 {
			conflicts++
		} else {
			t.Fatalf("unexpected concurrent result: %+v", err)
		}
	}
	if successes != 1 || conflicts != 1 || len(f.repo.Audits()) != 2 {
		t.Fatalf("successes=%d conflicts=%d audits=%d", successes, conflicts, len(f.repo.Audits()))
	}
	// A is no longer persisted. A stale writer cannot claim it as historical,
	// and even a writer with the latest ETag must now validate A again.
	cardRepo.SeedCard(cards.Card{ID: a, WorldID: f.worldID, Status: cards.CardStatusDeleted})
	for _, version := range []int{2, 3} {
		_, err := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(version), UpdateRequest{Data: mentionData(mentionNode(a, "A"))})
		if version == 2 {
			assertProblem(t, err, 412, "precondition_failed")
		} else {
			assertProblem(t, err, 422, "validation_error")
		}
	}
	if mustList(t, f, f.owner, f.worldID, f.docID).Version != 3 || len(f.repo.Audits()) != 2 {
		t.Fatal("conflict/validation failure changed persisted state")
	}
}
