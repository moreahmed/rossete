package cards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/worlds"
	"rossete/internal/platform/httpapi"
)

const (
	cardOwnerID        = "11111111-1111-4111-8111-111111111111"
	cardAdminID        = "22222222-2222-4222-8222-222222222222"
	cardEditorID       = "33333333-3333-4333-8333-333333333333"
	cardViewerID       = "44444444-4444-4444-8444-444444444444"
	cardOutsiderID     = "55555555-5555-4555-8555-555555555555"
	cardSuperAdminID   = "66666666-6666-4666-8666-666666666666"
	cardPlatformAdmin  = "77777777-7777-4777-8777-777777777777"
	cardWorldID        = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	cardOtherWorldID   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	cardMissingWorldID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	cardMediaID        = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	cardMissingMediaID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	cardParentDocID    = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	cardHiddenDocID    = "f0000000-0000-4000-8000-000000000001"
	cardReadOnlyDocID  = "f0000000-0000-4000-8000-000000000002"
	cardWritableDocID  = "f0000000-0000-4000-8000-000000000003"
	cardTargetCardID   = "f0000000-0000-4000-8000-000000000004"
	cardMissingCardID  = "f0000000-0000-4000-8000-000000000005"
	cardBlockID1       = "f0000000-0000-4000-8000-000000000006"
	cardBlockID2       = "f0000000-0000-4000-8000-000000000007"
	cardIdemKey        = "f0000000-0000-4000-8000-000000000008"
	cardIdemKey2       = "f0000000-0000-4000-8000-000000000009"
	cardDeactivatedID  = "f0000000-0000-4000-8000-00000000000a"
)

type cardAuthenticator struct {
	principals map[string]accounts.Principal
}

func (a *cardAuthenticator) Authenticate(_ context.Context, token string) (accounts.Principal, error) {
	principal, ok := a.principals[token]
	if !ok {
		return accounts.Principal{}, accounts.ErrUnauthenticated
	}
	return principal, nil
}

type cardFixture struct {
	t         *testing.T
	repo      *MemoryRepository
	worldRepo *worlds.MemoryRepository
	service   *Service
	root      http.Handler
	events    *RecordingPublisher
	tokens    map[string]string
	clock     time.Time
	seq       int
}

func newCardFixture(t *testing.T) *cardFixture {
	t.Helper()
	repo := NewMemoryRepository()
	worldRepo := worlds.NewMemoryRepository()
	events := &RecordingPublisher{}
	service := NewService(repo, worldRepo, events)
	service.SetDocumentAccess(&stubDocumentAccess{})
	service.SetMediaResolver(&stubMediaResolver{allowed: map[string]bool{cardMediaID: true, cardMissingMediaID: true}})
	clock := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	}
	f := &cardFixture{
		t:         t,
		repo:      repo,
		worldRepo: worldRepo,
		service:   service,
		events:    events,
		clock:     clock,
	}
	f.service.newID = func() string {
		f.seq++
		return "20000000-0000-4000-8000-" + cardLeftPad12(f.seq)
	}

	seedWorld := func(id, name string) {
		worldRepo.Seed(worlds.World{
			ID:             id,
			OwnerAccountID: cardOwnerID,
			Name:           name,
			Theme:          worlds.DefaultTheme(),
			Status:         worlds.StatusActive,
			CreatedAt:      clock,
			UpdatedAt:      clock,
			Version:        1,
		})
		worldRepo.SeedMembership(worlds.Membership{
			WorldID: id, AccountID: cardOwnerID, RoleID: worlds.RoleOwner, Status: worlds.MembershipActive,
		})
	}
	seedWorld(cardWorldID, "Cards World")
	seedWorld(cardOtherWorldID, "Other Cards World")
	worldRepo.SeedMembership(worlds.Membership{
		WorldID: cardWorldID, AccountID: cardAdminID, RoleID: worlds.RoleAdmin, Status: worlds.MembershipActive,
	})
	worldRepo.SeedMembership(worlds.Membership{
		WorldID: cardWorldID, AccountID: cardEditorID, RoleID: worlds.RoleEditor, Status: worlds.MembershipActive,
	})
	worldRepo.SeedMembership(worlds.Membership{
		WorldID: cardWorldID, AccountID: cardViewerID, RoleID: worlds.RoleViewer, Status: worlds.MembershipActive,
	})

	tokens := map[string]string{
		"owner":       "token-card-owner",
		"admin":       "token-card-admin",
		"editor":      "token-card-editor",
		"viewer":      "token-card-viewer",
		"outsider":    "token-card-outsider",
		"super":       "token-card-super",
		"platform":    "token-card-platform",
		"deactivated": "token-card-deactivated",
	}
	f.tokens = tokens
	auth := &cardAuthenticator{principals: map[string]accounts.Principal{
		tokens["owner"]: {
			AccountID: cardOwnerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["admin"]: {
			AccountID: cardAdminID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["editor"]: {
			AccountID: cardEditorID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["viewer"]: {
			AccountID: cardViewerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["outsider"]: {
			AccountID: cardOutsiderID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
		},
		tokens["super"]: {
			AccountID: cardSuperAdminID, PlatformRole: accounts.RoleSuperAdmin, Status: accounts.StatusActive,
		},
		tokens["platform"]: {
			AccountID: cardPlatformAdmin, PlatformRole: accounts.RolePlatformAdmin, Status: accounts.StatusActive,
		},
		tokens["deactivated"]: {
			AccountID: cardDeactivatedID, PlatformRole: accounts.RoleUser, Status: accounts.StatusDeactivated,
		},
	}}
	handler := NewHandler(service, auth, log.New(io.Discard, "", 0))
	mux := http.NewServeMux()
	handler.Register(mux)
	f.root = httpapi.Correlation(mux)
	return f
}

func cardLeftPad12(n int) string {
	base := "000000000000"
	digits := fmt.Sprintf("%d", n)
	if len(digits) >= len(base) {
		return digits
	}
	return base[:len(base)-len(digits)] + digits
}

func (f *cardFixture) request(method, path, roleOrToken, body string, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if roleOrToken != "" {
		token := roleOrToken
		if mapped, ok := f.tokens[roleOrToken]; ok {
			token = mapped
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	f.root.ServeHTTP(rec, req)
	return rec
}

func decodeCardError(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()
	var payload ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode card error: %v body=%s", err, rec.Body.String())
	}
	return payload
}

func decodeCard(t *testing.T, rec *httptest.ResponseRecorder) Card {
	t.Helper()
	var card Card
	if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
		t.Fatalf("decode card: %v body=%s", err, rec.Body.String())
	}
	return card
}

func decodeCardPage(t *testing.T, rec *httptest.ResponseRecorder) CardPage {
	t.Helper()
	var page CardPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode card page: %v body=%s", err, rec.Body.String())
	}
	return page
}

func decodeCardType(t *testing.T, rec *httptest.ResponseRecorder) CardType {
	t.Helper()
	var cardType CardType
	if err := json.Unmarshal(rec.Body.Bytes(), &cardType); err != nil {
		t.Fatalf("decode card type: %v body=%s", err, rec.Body.String())
	}
	return cardType
}

func decodeCardTypeList(t *testing.T, rec *httptest.ResponseRecorder) []CardType {
	t.Helper()
	var payload struct {
		Items []CardType `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode card type list: %v body=%s", err, rec.Body.String())
	}
	return payload.Items
}

func hasCardFieldError(payload ErrorResponse, field string) bool {
	for _, item := range payload.FieldErrors {
		if item.Field == field {
			return true
		}
	}
	return false
}

func (f *cardFixture) createType(token, body string) CardType {
	f.t.Helper()
	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", token, body, nil)
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("create card type status = %d body=%s", rec.Code, rec.Body.String())
	}
	return decodeCardType(f.t, rec)
}

func (f *cardFixture) fullType() CardType {
	f.t.Helper()
	return f.createType("admin", `{
		"name":"Character",
		"subtypes":[{"name":"Hero"},{"name":"Villain"}],
		"propertyDefinitions":[
			{"key":"title","label":"Title","kind":"text","required":true},
			{"key":"power","label":"Power","kind":"number","required":false},
			{"key":"born","label":"Born","kind":"dateTime","required":false},
			{"key":"alive","label":"Alive","kind":"boolean","required":false},
			{"key":"tier","label":"Tier","kind":"option","required":false,"options":["S","A"]},
			{"key":"mentor","label":"Mentor","kind":"cardReference","required":false}
		]
	}`)
}

func (f *cardFixture) createCard(token, body string, headers map[string]string) Card {
	f.t.Helper()
	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", token, body, headers)
	if rec.Code != http.StatusCreated {
		f.t.Fatalf("create card status = %d body=%s", rec.Code, rec.Body.String())
	}
	return decodeCard(f.t, rec)
}

func TestHTTPCardCreateGetUpdateDelete(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	if cardType.Name != "Character" || len(cardType.Subtypes) != 2 || len(cardType.PropertyDefinitions) != 6 ||
		cardType.Status != CardTypeStatusActive || cardType.Version != 1 {
		t.Fatalf("unexpected card type: %+v", cardType)
	}
	heroSubtype := cardType.Subtypes[0]

	target := f.createCard("editor", fmt.Sprintf(
		`{"name":"Target","typeId":%q,"properties":{"title":"Target"}}`, cardType.ID,
	), nil)
	if target.ID == "" || target.Version != 1 || target.Name != "Target" {
		t.Fatalf("unexpected target card: %+v", target)
	}

	createBody := fmt.Sprintf(`{
		"name":"  Aria  ",
		"aliases":[" A ","B"],
		"typeId":%q,
		"subtypeId":%q,
		"parentDocumentId":%q,
		"coverImage":{"mediaId":%q,"crop":{"x":0,"y":0,"width":0.5,"height":0.5},"rotation":90},
		"properties":{"title":"Hero Title","power":7,"born":"2026-01-02T03:04:05Z","alive":true,"tier":"S","mentor":{"cardId":%q}},
		"contentBlocks":[
			{"id":%q,"type":"text","data":{"text":"Hello"}},
			{"id":%q,"type":"cardReference","data":{"cardId":%q}}
		]
	}`, cardType.ID, heroSubtype.ID, cardParentDocID, cardMediaID, target.ID, cardBlockID1, cardBlockID2, target.ID)
	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", createBody,
		map[string]string{"X-Request-ID": "req-card-create"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create ETag = %q", rec.Header().Get("ETag"))
	}
	if rec.Header().Get("X-Rossete-Can-Create-Cards") != "true" ||
		rec.Header().Get("X-Rossete-Can-Update-Cards") != "true" ||
		rec.Header().Get("X-Rossete-Can-Delete-Cards") != "true" ||
		rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "false" {
		t.Fatalf("unexpected editor capability headers: %v", rec.Header())
	}
	card := decodeCard(t, rec)
	if rec.Header().Get("Location") != "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID {
		t.Fatalf("create Location = %q", rec.Header().Get("Location"))
	}
	if card.WorldID != cardWorldID || card.Name != "Aria" || len(card.Aliases) != 2 || card.Aliases[0] != "A" ||
		card.TypeID == nil || *card.TypeID != cardType.ID || card.SubtypeID == nil || *card.SubtypeID != heroSubtype.ID ||
		card.ParentDocumentID == nil || *card.ParentDocumentID != cardParentDocID ||
		card.CoverImage == nil || card.CoverImage.MediaID != cardMediaID || card.CoverImage.Rotation != 90 ||
		card.CoverImage.Crop == nil || card.CoverImage.Crop.Width == nil || *card.CoverImage.Crop.Width != 0.5 ||
		card.Status != CardStatusActive || card.CreatedBy != cardEditorID || card.UpdatedBy != cardEditorID ||
		card.Version != 1 || card.DeletedAt != nil || card.CreatedAt.IsZero() || !card.CreatedAt.Equal(card.UpdatedAt) {
		t.Fatalf("unexpected created card: %+v", card)
	}
	if card.Properties["title"] != "Hero Title" || card.Properties["power"] != float64(7) ||
		card.Properties["alive"] != true || card.Properties["tier"] != "S" {
		t.Fatalf("unexpected properties: %+v", card.Properties)
	}
	mentor, ok := card.Properties["mentor"].(map[string]any)
	if !ok || mentor["cardId"] != strings.ToLower(target.ID) {
		t.Fatalf("unexpected mentor reference: %+v", card.Properties["mentor"])
	}
	if len(card.ContentBlocks) != 2 || card.ContentBlocks[0].ID != cardBlockID1 ||
		card.ContentBlocks[0].Type != "text" || card.ContentBlocks[1].Type != "cardReference" {
		t.Fatalf("unexpected content blocks: %+v", card.ContentBlocks)
	}
	audits := f.repo.AuditEntries()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != EventCardCreated || lastAudit.ResourceType != "card" || lastAudit.ResourceID != card.ID ||
		lastAudit.ActorID != cardEditorID || lastAudit.WorldID != cardWorldID || lastAudit.CorrelationID != "req-card-create" {
		t.Fatalf("unexpected create audit: %+v", lastAudit)
	}
	changed := map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		changed[field] = true
	}
	for _, field := range []string{"name", "aliases", "typeId", "properties", "contentBlocks", "parentDocumentId", "subtypeId", "coverImage"} {
		if !changed[field] {
			t.Fatalf("create audit missing changed field %q: %+v", field, lastAudit.ChangedFields)
		}
	}
	if len(f.events.Events) == 0 || f.events.Events[len(f.events.Events)-1].Type != EventCardCreated {
		t.Fatalf("missing create event: %+v", f.events.Events)
	}

	// Viewing is available to all active members with role capabilities.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("viewer get status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Create-Cards") != "false" ||
		rec.Header().Get("X-Rossete-Can-Update-Cards") != "false" ||
		rec.Header().Get("X-Rossete-Can-Delete-Cards") != "false" ||
		rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "false" {
		t.Fatalf("unexpected viewer capability headers: %v", rec.Header())
	}
	got := decodeCard(t, rec)
	if got.ID != card.ID || got.Name != "Aria" || got.Version != 1 {
		t.Fatalf("unexpected fetched card: %+v", got)
	}

	// Outsiders cannot infer World existence.
	outsiderActual := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "outsider", "", nil)
	outsiderMissing := f.request(http.MethodGet, "/api/v1/worlds/"+cardMissingWorldID+"/cards/"+card.ID, "outsider", "", nil)
	if outsiderActual.Code != http.StatusNotFound || outsiderMissing.Code != http.StatusNotFound ||
		outsiderActual.Body.String() != outsiderMissing.Body.String() {
		t.Fatalf("outsider responses differ: actual=%d/%s missing=%d/%s", outsiderActual.Code, outsiderActual.Body.String(), outsiderMissing.Code, outsiderMissing.Body.String())
	}
	missingCard := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+cardMissingCardID, "editor", "", nil)
	if missingCard.Code != http.StatusNotFound || decodeCardError(t, missingCard).Code != "card_not_found" {
		t.Fatalf("missing card status = %d body=%s", missingCard.Code, missingCard.Body.String())
	}

	// Concurrency and strict merge-patch rules.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", `{"name":"No Match"}`, nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", `{"name":"Stale"}`,
		map[string]string{"If-Match": `"9"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` ||
		decodeCardError(t, rec).Code != "precondition_failed" {
		t.Fatalf("stale patch status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", `{}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{
		`{"id":"` + card.ID + `"}`,
		`{"worldId":"` + cardWorldID + `"}`,
		`{"status":"deleted"}`,
		`{"version":2}`,
		`{"contentBlocks":[]}`,
	} {
		rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", body,
			map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("immutable patch %s status = %d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", `{"name":"  "}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "name") {
		t.Fatalf("invalid patch status = %d body=%s", rec.Code, rec.Body.String())
	}

	updateBody := fmt.Sprintf(`{
		"name":"Updated Aria",
		"aliases":["C","D"],
		"subtypeId":null,
		"coverImage":null,
		"parentDocumentId":null,
		"properties":{"title":"Updated","tier":"A","mentor":{"cardId":%q}}
	}`, target.ID)
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "admin", updateBody,
		map[string]string{"If-Match": `"1"`, "X-Request-ID": "req-card-update"})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	updated := decodeCard(t, rec)
	if updated.Name != "Updated Aria" || len(updated.Aliases) != 2 || updated.Aliases[0] != "C" ||
		updated.SubtypeID != nil || updated.CoverImage != nil || updated.ParentDocumentID != nil ||
		updated.Version != 2 || updated.CreatedBy != cardEditorID || updated.UpdatedBy != cardAdminID ||
		!updated.CreatedAt.Equal(card.CreatedAt) || !updated.UpdatedAt.After(card.UpdatedAt) {
		t.Fatalf("unexpected updated card: %+v", updated)
	}
	if len(updated.Properties) != 3 || updated.Properties["title"] != "Updated" || updated.Properties["tier"] != "A" {
		t.Fatalf("unexpected updated properties: %+v", updated.Properties)
	}
	updatedMentor, ok := updated.Properties["mentor"].(map[string]any)
	if !ok || updatedMentor["cardId"] != strings.ToLower(target.ID) {
		t.Fatalf("unexpected updated mentor reference: %+v", updated.Properties["mentor"])
	}
	audits = f.repo.AuditEntries()
	lastAudit = audits[len(audits)-1]
	if lastAudit.Action != EventCardUpdated || lastAudit.ResourceID != card.ID || lastAudit.CorrelationID != "req-card-update" {
		t.Fatalf("unexpected update audit: %+v", lastAudit)
	}
	updateChanged := map[string]bool{}
	for _, field := range lastAudit.ChangedFields {
		updateChanged[field] = true
	}
	for _, field := range []string{"name", "aliases", "subtypeId", "coverImage", "parentDocumentId", "properties"} {
		if !updateChanged[field] {
			t.Fatalf("update audit missing changed field %q: %+v", field, lastAudit.ChangedFields)
		}
	}
	if len(f.events.Events) == 0 || f.events.Events[len(f.events.Events)-1].Type != EventCardUpdated {
		t.Fatalf("missing update event: %+v", f.events.Events)
	}

	// Stale writes never overwrite newer server content.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "admin", `{"name":"Overwrite"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("stale update status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if decodeCard(t, rec).Name != "Updated Aria" {
		t.Fatalf("stale update modified card: %s", rec.Body.String())
	}

	// Delete tombstones without cascading references.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+target.ID, "viewer", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+target.ID, "editor", "", nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("delete missing If-Match status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+target.ID, "editor", "", map[string]string{"If-Match": `"7"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("stale delete status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+target.ID, "editor", "", map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Delete-Cards") != "true" {
		t.Fatalf("delete capability header missing: %v", rec.Header())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+target.ID, "viewer", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("deleted card get status = %d body=%s", rec.Code, rec.Body.String())
	}
	stored, err := f.repo.GetCard(context.Background(), cardWorldID, target.ID)
	if err != nil || stored.Status != CardStatusDeleted || stored.DeletedAt == nil || stored.Version != 2 {
		t.Fatalf("tombstone not retained: %+v err=%v", stored, err)
	}
	// A repeated delete is idempotent and does not add another audit entry.
	auditCountBeforeRepeat := len(f.repo.AuditEntries())
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+target.ID, "editor", "", map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusNoContent || len(f.repo.AuditEntries()) != auditCountBeforeRepeat {
		t.Fatalf("repeated delete status = %d audits=%d", rec.Code, len(f.repo.AuditEntries()))
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("parent card hidden after target delete: %d", rec.Code)
	}
	stillReferenced := decodeCard(t, rec)
	ref, ok := stillReferenced.Properties["mentor"].(map[string]any)
	if !ok || ref["cardId"] != strings.ToLower(target.ID) {
		t.Fatalf("reference was not preserved after delete: %+v", stillReferenced.Properties)
	}

	// Delete the remaining card using the latest ETag.
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", "", map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete card status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("deleted card still visible: %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "viewer", "", nil)
	if page := decodeCardPage(t, rec); rec.Code != http.StatusOK || len(page.Items) != 0 || page.NextCursor != nil {
		t.Fatalf("deleted cards leaked into list: %d %+v", rec.Code, page)
	}
}

func TestHTTPCardCreateIdempotency(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	body := fmt.Sprintf(`{"name":"Idempotent","typeId":%q,"properties":{"title":"Once"}}`, cardType.ID)

	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", body, map[string]string{
		"Idempotency-Key": cardIdemKey,
		"X-Request-ID":    "req-idem-1",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("idempotent create status = %d body=%s", rec.Code, rec.Body.String())
	}
	first := decodeCard(t, rec)
	auditCount := len(f.repo.AuditEntries())
	eventCount := len(f.events.Events)

	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", body, map[string]string{
		"Idempotency-Key": cardIdemKey,
		"X-Request-ID":    "req-idem-2",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("idempotent retry status = %d body=%s", rec.Code, rec.Body.String())
	}
	retried := decodeCard(t, rec)
	if retried.ID != first.ID || retried.Version != first.Version || retried.Name != first.Name {
		t.Fatalf("idempotent retry returned different card: first=%+v retry=%+v", first, retried)
	}
	if len(f.repo.AuditEntries()) != auditCount || len(f.events.Events) != eventCount {
		t.Fatalf("idempotent retry produced extra audit/events: audits=%d events=%d", len(f.repo.AuditEntries()), len(f.events.Events))
	}

	// Idempotency keys are scoped per actor and World.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "admin",
		fmt.Sprintf(`{"name":"Admin Idempotent","typeId":%q,"properties":{"title":"Admin"}}`, cardType.ID),
		map[string]string{"Idempotency-Key": cardIdemKey})
	if rec.Code != http.StatusCreated {
		t.Fatalf("different actor idempotent create status = %d body=%s", rec.Code, rec.Body.String())
	}
	otherActor := decodeCard(t, rec)
	if otherActor.ID == first.ID {
		t.Fatalf("idempotency key reused across actors: %+v", otherActor)
	}
	if len(f.repo.AuditEntries()) != auditCount+1 || len(f.events.Events) != eventCount+1 {
		t.Fatalf("different actor create was not audited/published")
	}

	// A malformed key is a bad request.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", body,
		map[string]string{"Idempotency-Key": "not-a-uuid"})
	if rec.Code != http.StatusBadRequest || decodeCardError(t, rec).Code != "invalid_idempotency_key" {
		t.Fatalf("invalid idempotency key status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardListFiltersPaginationAndSearch(t *testing.T) {
	f := newCardFixture(t)
	firstType := f.fullType()
	secondType := f.createType("admin", `{"name":"Location","propertyDefinitions":[]}`)

	cards := make([]Card, 0, 4)
	for index, spec := range []struct {
		name   string
		alias  string
		typeID string
		parent string
	}{
		{"Alpha One", "first", firstType.ID, cardParentDocID},
		{"Beta Two", "second", secondType.ID, ""},
		{"Alpha Three", "third", firstType.ID, ""},
		{"Gamma Four", "fourth", secondType.ID, cardParentDocID},
	} {
		props := "{}"
		if spec.typeID == firstType.ID {
			props = fmt.Sprintf(`{"title":"Title %d"}`, index)
		}
		parentPart := ""
		if spec.parent != "" {
			parentPart = fmt.Sprintf(`,"parentDocumentId":%q`, spec.parent)
		}
		cards = append(cards, f.createCard("editor", fmt.Sprintf(
			`{"name":%q,"aliases":[%q],"typeId":%q,"properties":%s%s}`,
			spec.name, spec.alias, spec.typeID, props, parentPart,
		), nil))
	}

	rec := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?limit=2", "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", rec.Code, rec.Body.String())
	}
	page := decodeCardPage(t, rec)
	if len(page.Items) != 2 || page.NextCursor == nil || page.Items[0].ID != cards[3].ID || page.Items[1].ID != cards[2].ID {
		t.Fatalf("unexpected first page: %+v", page)
	}
	if rec.Header().Get("X-Rossete-Can-Create-Cards") != "false" {
		t.Fatalf("viewer list capability header missing")
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?limit=2&cursor="+*page.NextCursor, "viewer", "", nil)
	page2 := decodeCardPage(t, rec)
	if rec.Code != http.StatusOK || len(page2.Items) != 2 || page2.NextCursor != nil ||
		page2.Items[0].ID != cards[1].ID || page2.Items[1].ID != cards[0].ID {
		t.Fatalf("unexpected second page: %d %+v", rec.Code, page2)
	}

	// Search matches names and aliases case-insensitively.
	for _, query := range []string{"alpha", "FIRST", "three"} {
		rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?query="+query, "viewer", "", nil)
		results := decodeCardPage(t, rec)
		if rec.Code != http.StatusOK || len(results.Items) == 0 {
			t.Fatalf("query %q status = %d page=%+v", query, rec.Code, results)
		}
		for _, item := range results.Items {
			matched := strings.Contains(strings.ToLower(item.Name), strings.ToLower(query))
			for _, alias := range item.Aliases {
				if strings.Contains(strings.ToLower(alias), strings.ToLower(query)) {
					matched = true
				}
			}
			if !matched {
				t.Fatalf("query %q returned non-matching card %+v", query, item)
			}
		}
	}

	// Filter by type and parent document.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?typeId="+firstType.ID, "viewer", "", nil)
	results := decodeCardPage(t, rec)
	if len(results.Items) != 2 {
		t.Fatalf("type filter results = %+v", results)
	}
	for _, item := range results.Items {
		if item.TypeID == nil || *item.TypeID != firstType.ID {
			t.Fatalf("type filter leaked wrong card: %+v", item)
		}
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?parentDocumentId="+cardParentDocID, "viewer", "", nil)
	results = decodeCardPage(t, rec)
	if len(results.Items) != 2 {
		t.Fatalf("parent filter results = %+v", results)
	}
	for _, item := range results.Items {
		if item.ParentDocumentID == nil || *item.ParentDocumentID != cardParentDocID {
			t.Fatalf("parent filter leaked wrong card: %+v", item)
		}
	}

	// No matches return an explicit empty page with null cursor.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?query=zzzz", "viewer", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"nextCursor":null`) ||
		!strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty page body = %s", rec.Body.String())
	}

	// Invalid list parameters are rejected.
	for _, query := range []string{
		"limit=0",
		"limit=101",
		"limit=x",
		"typeId=not-a-uuid",
		"parentDocumentId=not-a-uuid",
		"cursor=not-base64",
		"query=" + strings.Repeat("a", 201),
	} {
		rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards?"+query, "viewer", "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("list ?%s status = %d body=%s", query, rec.Code, rec.Body.String())
		}
	}

	// Outsiders get the same non-disclosing response as a missing World.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "outsider", "", nil)
	missing := f.request(http.MethodGet, "/api/v1/worlds/"+cardMissingWorldID+"/cards", "outsider", "", nil)
	if rec.Code != http.StatusNotFound || missing.Code != http.StatusNotFound || rec.Body.String() != missing.Body.String() {
		t.Fatalf("outsider list responses differ: %d/%s vs %d/%s", rec.Code, rec.Body.String(), missing.Code, missing.Body.String())
	}
}

func TestHTTPCardValidationStrictAndReferences(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	target := f.createCard("editor", fmt.Sprintf(
		`{"name":"Reference Target","typeId":%q,"properties":{"title":"Target"}}`, cardType.ID,
	), nil)

	// Seed a Card and a Card type in another World for cross-World reference checks.
	otherType := CardType{
		ID: "30000000-0000-4000-8000-000000000001", WorldID: testStringPtr(cardOtherWorldID), Name: "Foreign",
		Subtypes: []CardSubtype{}, PropertyDefinitions: []CardPropertyDefinition{},
		Status: CardTypeStatusActive, Version: 1,
	}
	f.repo.SeedCardType(otherType)
	otherCard := Card{
		ID: "30000000-0000-4000-8000-000000000002", WorldID: cardOtherWorldID,
		Name: "Foreign Card", Aliases: []string{}, TypeID: testStringPtr(otherType.ID),
		Properties: map[string]any{}, ContentBlocks: []ContentBlock{}, Status: CardStatusActive,
		CreatedBy: cardOwnerID, UpdatedBy: cardOwnerID, CreatedAt: f.clock, UpdatedAt: f.clock, Version: 1,
	}
	f.repo.SeedCard(otherCard)
	archivedType := CardType{
		ID: "30000000-0000-4000-8000-000000000003", WorldID: testStringPtr(cardWorldID), Name: "Archived",
		Subtypes: []CardSubtype{}, PropertyDefinitions: []CardPropertyDefinition{},
		Status: CardTypeStatusArchived, Version: 1,
	}
	f.repo.SeedCardType(archivedType)
	otherSubtypeType := CardType{
		ID: "30000000-0000-4000-8000-000000000004", WorldID: testStringPtr(cardWorldID), Name: "Other Subtypes",
		Subtypes:            []CardSubtype{{ID: "30000000-0000-4000-8000-000000000005", Name: "Foreign Sub"}},
		PropertyDefinitions: []CardPropertyDefinition{}, Status: CardTypeStatusActive, Version: 1,
	}
	f.repo.SeedCardType(otherSubtypeType)

	base := func() map[string]any {
		return map[string]any{
			"name":   "Valid Card",
			"typeId": cardType.ID,
			"properties": map[string]any{
				"title": "Title",
			},
		}
	}
	tooManyAliases := make([]any, 51)
	for i := range tooManyAliases {
		tooManyAliases[i] = fmt.Sprintf("alias-%d", i)
	}

	cases := []struct {
		name   string
		status int
		field  string
		mutate func(map[string]any)
	}{
		{"missing name", 422, "name", func(b map[string]any) { delete(b, "name") }},
		{"blank name", 422, "name", func(b map[string]any) { b["name"] = "   " }},
		{"long name", 422, "name", func(b map[string]any) { b["name"] = strings.Repeat("a", 201) }},
		{"wrong name type", 422, "name", func(b map[string]any) { b["name"] = 42 }},
		{"omitted type with typed properties", 422, "properties", func(b map[string]any) { delete(b, "typeId") }},
		{"null type with typed properties", 422, "properties", func(b map[string]any) { b["typeId"] = nil }},
		{"invalid type", 422, "typeId", func(b map[string]any) { b["typeId"] = "not-a-uuid" }},
		{"unknown type", 422, "typeId", func(b map[string]any) { b["typeId"] = cardMissingCardID }},
		{"other world type", 422, "typeId", func(b map[string]any) { b["typeId"] = otherType.ID }},
		{"archived type", 422, "typeId", func(b map[string]any) { b["typeId"] = archivedType.ID }},
		{"unknown subtype", 422, "subtypeId", func(b map[string]any) { b["subtypeId"] = cardMissingCardID }},
		{"subtype from another type", 422, "subtypeId", func(b map[string]any) {
			b["subtypeId"] = otherSubtypeType.Subtypes[0].ID
		}},
		{"null aliases", 422, "aliases", func(b map[string]any) { b["aliases"] = nil }},
		{"blank alias", 422, "aliases[0]", func(b map[string]any) { b["aliases"] = []any{"  "} }},
		{"duplicate aliases", 422, "aliases[1]", func(b map[string]any) { b["aliases"] = []any{"One", "one"} }},
		{"too many aliases", 422, "aliases", func(b map[string]any) { b["aliases"] = tooManyAliases }},
		{"invalid parent document", 422, "parentDocumentId", func(b map[string]any) { b["parentDocumentId"] = "nope" }},
		{"invalid cover media", 422, "coverImage.mediaId", func(b map[string]any) {
			b["coverImage"] = map[string]any{"mediaId": "nope", "rotation": 0}
		}},
		{"invalid cover rotation", 422, "coverImage.rotation", func(b map[string]any) {
			b["coverImage"] = map[string]any{"mediaId": cardMediaID, "rotation": 45}
		}},
		{"invalid cover crop", 422, "coverImage.crop.width", func(b map[string]any) {
			b["coverImage"] = map[string]any{"mediaId": cardMediaID, "rotation": 0, "crop": map[string]any{"width": 0}}
		}},
		{"cover crop out of bounds", 422, "coverImage.crop.width", func(b map[string]any) {
			b["coverImage"] = map[string]any{
				"mediaId": cardMediaID, "rotation": 0, "crop": map[string]any{"x": 0.7, "width": 0.5},
			}
		}},
		{"cover unknown field", 422, "coverImage.extra", func(b map[string]any) {
			b["coverImage"] = map[string]any{"mediaId": cardMediaID, "rotation": 0, "extra": true}
		}},
		{"null properties", 422, "properties", func(b map[string]any) { b["properties"] = nil }},
		{"unknown property", 422, "properties.extra", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "extra": "x"}
		}},
		{"wrong text property", 422, "properties.title", func(b map[string]any) {
			b["properties"] = map[string]any{"title": 12}
		}},
		{"required property missing", 422, "properties.title", func(b map[string]any) {
			b["properties"] = map[string]any{}
		}},
		{"wrong number property", 422, "properties.power", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "power": "7"}
		}},
		{"wrong datetime property", 422, "properties.born", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "born": "yesterday"}
		}},
		{"wrong boolean property", 422, "properties.alive", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "alive": "yes"}
		}},
		{"invalid option property", 422, "properties.tier", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "tier": "Z"}
		}},
		{"malformed reference property", 422, "properties.mentor", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "mentor": "not-an-object"}
		}},
		{"missing reference property", 422, "properties.mentor", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "mentor": map[string]any{"cardId": cardMissingCardID}}
		}},
		{"cross world reference property", 422, "properties.mentor", func(b map[string]any) {
			b["properties"] = map[string]any{"title": "T", "mentor": map[string]any{"cardId": otherCard.ID}}
		}},
		{"null content blocks", 422, "contentBlocks", func(b map[string]any) { b["contentBlocks"] = nil }},
		{"bad block type", 422, "contentBlocks[0].type", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{"id": cardBlockID1, "type": "script", "data": map[string]any{}}}
		}},
		{"bad block id", 422, "contentBlocks[0].id", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{"id": "bad", "type": "text", "data": map[string]any{"text": "x"}}}
		}},
		{"duplicate block ids", 422, "contentBlocks[1].id", func(b map[string]any) {
			b["contentBlocks"] = []any{
				map[string]any{"id": cardBlockID1, "type": "text", "data": map[string]any{"text": "x"}},
				map[string]any{"id": cardBlockID1, "type": "text", "data": map[string]any{"text": "y"}},
			}
		}},
		{"missing text block value", 422, "contentBlocks[0].data.text", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{"id": cardBlockID1, "type": "text", "data": map[string]any{}}}
		}},
		{"missing media block id", 422, "contentBlocks[0].data.mediaId", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{"id": cardBlockID1, "type": "media", "data": map[string]any{}}}
		}},
		{"missing card reference block id", 422, "contentBlocks[0].data.cardId", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{"id": cardBlockID1, "type": "cardReference", "data": map[string]any{}}}
		}},
		{"cross world block card reference", 422, "contentBlocks[0].data.cardId", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{
				"id": cardBlockID1, "type": "cardReference", "data": map[string]any{"cardId": otherCard.ID},
			}}
		}},
		{"bad table block rows", 422, "contentBlocks[0].data.rows", func(b map[string]any) {
			b["contentBlocks"] = []any{map[string]any{
				"id": cardBlockID1, "type": "table", "data": map[string]any{"rows": "not-array"},
			}}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := base()
			if tc.mutate != nil {
				tc.mutate(body)
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", string(raw), nil)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.field != "" {
				payload := decodeCardError(t, rec)
				if !hasCardFieldError(payload, tc.field) {
					t.Fatalf("missing field error %q: %+v", tc.field, payload.FieldErrors)
				}
			}
		})
	}

	// A valid Card using all supported content block categories persists in order.
	validBlocks := `{"name":"Block Card","typeId":"` + cardType.ID + `","properties":{"title":"Blocks"},"contentBlocks":[
		{"id":"` + cardBlockID1 + `","type":"text","data":{"text":"Body"}},
		{"id":"` + cardBlockID2 + `","type":"cardReference","data":{"cardId":"` + target.ID + `"}},
		{"id":"` + cardMissingCardID + `","type":"media","data":{"mediaId":"` + cardMediaID + `"}}
	]}`
	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", validBlocks, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid block create status = %d body=%s", rec.Code, rec.Body.String())
	}
	blockCard := decodeCard(t, rec)
	if len(blockCard.ContentBlocks) != 3 || blockCard.ContentBlocks[0].Type != "text" ||
		blockCard.ContentBlocks[1].Type != "cardReference" || blockCard.ContentBlocks[2].Type != "media" {
		t.Fatalf("unexpected block card: %+v", blockCard)
	}

	// Strict syntax/input failures use 400.
	for _, raw := range []string{
		`{"name":`,
		`[]`,
		`null`,
		`{"name":"X","typeId":"` + cardType.ID + `","unknown":true}`,
		`{"name":"X","typeId":"` + cardType.ID + `","id":"` + cardMissingCardID + `"}`,
		`{"name":"X","typeId":"` + cardType.ID + `","worldId":"` + cardWorldID + `"}`,
		`{"name":"X","typeId":"` + cardType.ID + `","status":"active"}`,
		`{"name":"X","typeId":"` + cardType.ID + `","version":1}`,
		`{"name":"X","typeId":"` + cardType.ID + `","deletedAt":null}`,
		`{"name":"X","typeId":"` + cardType.ID + `"}{"name":"Y"}`,
	} {
		rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", raw, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("strict input %s status = %d body=%s", raw, rec.Code, rec.Body.String())
		}
	}

	// Invalid UUID path parameters are 400, and unauthenticated requests are 401.
	rec = f.request(http.MethodGet, "/api/v1/worlds/not-a-uuid/cards", "editor", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid world id status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/not-a-uuid", "editor", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid card id status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "", "", nil)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("unauthenticated list status = %d headers=%v", rec.Code, rec.Header())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "deactivated", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated list status = %d body=%s", rec.Code, rec.Body.String())
	}
}

type stubDocumentAccess struct {
	read   map[string]bool
	write  map[string]bool
	failed bool
}

func (s *stubDocumentAccess) CanReadDocument(_ context.Context, _ accounts.Principal, _, documentID string) (bool, error) {
	if s.failed {
		return false, errors.New("document store unavailable")
	}
	allowed, exists := s.read[documentID]
	if !exists {
		return true, nil
	}
	return allowed, nil
}

func (s *stubDocumentAccess) CanWriteDocument(_ context.Context, _ accounts.Principal, _, documentID string) (bool, error) {
	if s.failed {
		return false, errors.New("document store unavailable")
	}
	allowed, exists := s.write[documentID]
	if !exists {
		return true, nil
	}
	return allowed, nil
}

type stubMediaResolver struct {
	allowed map[string]bool
	failed  bool
}

func (s *stubMediaResolver) ResolveCardMedia(_ context.Context, _, _, mediaID string) error {
	if s.failed {
		return errors.New("media store unavailable")
	}
	allowed, exists := s.allowed[mediaID]
	if !exists {
		return ErrMediaNotFound
	}
	if !allowed {
		return ErrMediaForbidden
	}
	return nil
}

func TestHTTPCardAuthorizationDocumentAndMediaHooks(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	ownerCard := f.createCard("owner", fmt.Sprintf(
		`{"name":"Owned","typeId":%q,"properties":{"title":"Owned"}}`, cardType.ID,
	), nil)

	// Viewer is read-only for Cards and cannot manage Card types.
	rec := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+ownerCard.ID, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer get status = %d", rec.Code)
	}
	for _, tc := range []struct {
		method string
		path   string
		body   string
		header map[string]string
	}{
		{http.MethodPost, "/api/v1/worlds/" + cardWorldID + "/cards", fmt.Sprintf(`{"name":"Nope","typeId":%q}`, cardType.ID), nil},
		{http.MethodPatch, "/api/v1/worlds/" + cardWorldID + "/cards/" + ownerCard.ID, `{"name":"Nope"}`, map[string]string{"If-Match": `"1"`}},
		{http.MethodDelete, "/api/v1/worlds/" + cardWorldID + "/cards/" + ownerCard.ID, "", map[string]string{"If-Match": `"1"`}},
		{http.MethodPost, "/api/v1/worlds/" + cardWorldID + "/card-types", `{"name":"Nope"}`, nil},
		{http.MethodPatch, "/api/v1/worlds/" + cardWorldID + "/card-types/" + cardType.ID, `{"name":"Nope"}`, map[string]string{"If-Match": `"1"`}},
		{http.MethodDelete, "/api/v1/worlds/" + cardWorldID + "/card-types/" + cardType.ID, "", map[string]string{"If-Match": `"1"`}},
	} {
		rec = f.request(tc.method, tc.path, "viewer", tc.body, tc.header)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("viewer %s %s status = %d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Editor can create/update/delete Cards but cannot manage Card types.
	editorCard := f.createCard("editor", fmt.Sprintf(
		`{"name":"Editable","typeId":%q,"properties":{"title":"Editable"}}`, cardType.ID,
	), nil)
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+editorCard.ID, "editor", `{"name":"Edited"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("editor update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "editor", `{"name":"Editor Type"}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor create type status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+editorCard.ID, "editor", "",
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("editor delete status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Outsider and platform admin without membership receive 404; platform admin is not a bypass.
	for _, role := range []string{"outsider", "platform"} {
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodGet, "/api/v1/worlds/" + cardWorldID + "/cards", ""},
			{http.MethodPost, "/api/v1/worlds/" + cardWorldID + "/cards", fmt.Sprintf(`{"name":"Nope","typeId":%q}`, cardType.ID)},
			{http.MethodGet, "/api/v1/worlds/" + cardWorldID + "/cards/" + ownerCard.ID, ""},
		} {
			rec = f.request(tc.method, tc.path, role, tc.body, nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s %s status = %d body=%s", role, tc.method, tc.path, rec.Code, rec.Body.String())
			}
		}
	}
	// Once the platform admin is an active viewer member, role capabilities apply normally.
	f.worldRepo.SeedMembership(worlds.Membership{
		WorldID: cardWorldID, AccountID: cardPlatformAdmin, RoleID: worlds.RoleViewer, Status: worlds.MembershipActive,
	})
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "platform", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("platform viewer list status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "platform",
		fmt.Sprintf(`{"name":"Nope","typeId":%q}`, cardType.ID), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("platform viewer create status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Invited and removed memberships do not grant visibility.
	for _, status := range []string{worlds.MembershipInvited, worlds.MembershipRemoved} {
		f.worldRepo.SeedMembership(worlds.Membership{
			WorldID: cardWorldID, AccountID: cardOutsiderID, RoleID: worlds.RoleEditor, Status: status,
		})
		rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "outsider", "", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s membership list status = %d body=%s", status, rec.Code, rec.Body.String())
		}
	}

	// Super-admin has global World scope and is audited without a membership row.
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "super", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("super list status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Rossete-Can-Create-Cards") != "true" ||
		rec.Header().Get("X-Rossete-Can-Update-Cards") != "true" ||
		rec.Header().Get("X-Rossete-Can-Delete-Cards") != "true" ||
		rec.Header().Get("X-Rossete-Can-Manage-Card-Types") != "true" {
		t.Fatalf("super capability headers = %v", rec.Header())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/card-types", "super", `{"name":"Super Type"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("super create type status = %d body=%s", rec.Code, rec.Body.String())
	}
	superType := decodeCardType(t, rec)
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "super",
		fmt.Sprintf(`{"name":"Super Card","typeId":%q}`, superType.ID),
		map[string]string{"X-Request-ID": "req-super-card"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("super create card status = %d body=%s", rec.Code, rec.Body.String())
	}
	superCard := decodeCard(t, rec)
	if superCard.CreatedBy != cardSuperAdminID {
		t.Fatalf("super card createdBy = %q", superCard.CreatedBy)
	}
	audits := f.repo.AuditEntries()
	last := audits[len(audits)-1]
	if last.ActorID != cardSuperAdminID || last.CorrelationID != "req-super-card" {
		t.Fatalf("super audit mismatch: %+v", last)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardMissingWorldID+"/cards", "super", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("super missing world status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Parent document permissions: hidden Cards are non-disclosing, read-only Cards reject writes.
	docs := &stubDocumentAccess{
		read:  map[string]bool{cardHiddenDocID: false, cardReadOnlyDocID: true, cardWritableDocID: true},
		write: map[string]bool{cardHiddenDocID: false, cardReadOnlyDocID: false, cardWritableDocID: true},
	}
	f.service.SetDocumentAccess(docs)
	seedParentCard := func(id, parentID string) Card {
		parent := parentID
		card := Card{
			ID: id, WorldID: cardWorldID, ParentDocumentID: &parent, Name: "Nested " + id[:4],
			Aliases: []string{}, TypeID: testStringPtr(cardType.ID), Properties: map[string]any{"title": "Nested"},
			ContentBlocks: []ContentBlock{}, Status: CardStatusActive,
			CreatedBy: cardEditorID, UpdatedBy: cardEditorID,
			CreatedAt: f.clock.Add(time.Minute), UpdatedAt: f.clock.Add(time.Minute), Version: 1,
		}
		f.repo.SeedCard(card)
		return card
	}
	hiddenCard := seedParentCard("40000000-0000-4000-8000-000000000001", cardHiddenDocID)
	readOnlyCard := seedParentCard("40000000-0000-4000-8000-000000000002", cardReadOnlyDocID)
	writableCard := seedParentCard("40000000-0000-4000-8000-000000000003", cardWritableDocID)

	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Denied Parent","typeId":%q,"parentDocumentId":%q}`, cardType.ID, cardReadOnlyDocID), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("create in read-only document status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Allowed Parent","typeId":%q,"parentDocumentId":%q,"properties":{"title":"Allowed"}}`, cardType.ID, cardWritableDocID), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create in writable document status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+hiddenCard.ID, "editor", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden parent card get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+hiddenCard.ID, "editor", `{"name":"Nope"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden parent card patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+hiddenCard.ID, "editor", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden parent card delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+readOnlyCard.ID, "editor", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("read-only parent card get status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+readOnlyCard.ID, "editor", `{"name":"Nope"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read-only parent card patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+readOnlyCard.ID, "editor", "",
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read-only parent card delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+writableCard.ID, "editor", `{"name":"Writable Updated"}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("writable parent card patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodDelete, "/api/v1/worlds/"+cardWorldID+"/cards/"+writableCard.ID, "editor", "",
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("writable parent card delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", "", nil)
	page := decodeCardPage(t, rec)
	if rec.Code != http.StatusOK {
		t.Fatalf("document filtered list status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, item := range page.Items {
		if item.ID == hiddenCard.ID {
			t.Fatalf("hidden parent card leaked into list: %+v", item)
		}
	}
	foundReadOnly := false
	for _, item := range page.Items {
		if item.ID == readOnlyCard.ID {
			foundReadOnly = true
		}
	}
	if !foundReadOnly {
		t.Fatalf("readable nested card missing from list: %+v", page)
	}

	docs.failed = true
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+readOnlyCard.ID, "editor", "", nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("document failure get status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	docs.failed = false

	// Media lookup failures are field errors for denied/missing assets and 503 for outages.
	media := &stubMediaResolver{allowed: map[string]bool{cardMediaID: true, cardMissingMediaID: false}}
	f.service.SetMediaResolver(media)
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Cover Allowed","typeId":%q,"properties":{"title":"Cover"},"coverImage":{"mediaId":%q,"rotation":0}}`, cardType.ID, cardMediaID), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("allowed media create status = %d body=%s", rec.Code, rec.Body.String())
	}
	for _, mediaID := range []string{cardMissingMediaID, "50000000-0000-4000-8000-000000000001"} {
		rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
			fmt.Sprintf(`{"name":"Cover Denied","typeId":%q,"properties":{"title":"Cover"},"coverImage":{"mediaId":%q,"rotation":0}}`, cardType.ID, mediaID), nil)
		if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "coverImage.mediaId") {
			t.Fatalf("denied media create status = %d body=%s", rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Media Block Denied","typeId":%q,"properties":{"title":"Blocks"},"contentBlocks":[{"id":%q,"type":"media","data":{"mediaId":%q}}]}`,
			cardType.ID, cardBlockID1, cardMissingMediaID), nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "contentBlocks[0].data.mediaId") {
		t.Fatalf("denied media block status = %d body=%s", rec.Code, rec.Body.String())
	}
	media.failed = true
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Cover Outage","typeId":%q,"properties":{"title":"Cover"},"coverImage":{"mediaId":%q,"rotation":0}}`, cardType.ID, cardMediaID), nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("media outage status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestHTTPCardReplayReauthorizesDowngradedMembership(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	body := fmt.Sprintf(`{"name":"Replayed Card","typeId":%q,"properties":{"title":"Once"}}`, cardType.ID)
	headers := map[string]string{"Idempotency-Key": cardIdemKey}

	created := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", body, headers)
	if created.Code != http.StatusCreated {
		t.Fatalf("initial create status = %d body=%s", created.Code, created.Body.String())
	}
	first := decodeCard(t, created)
	audits := len(f.repo.AuditEntries())
	events := len(f.events.Events)

	// The editor is downgraded to viewer before the queued retry is replayed.
	f.worldRepo.SeedMembership(worlds.Membership{
		WorldID: cardWorldID, AccountID: cardEditorID, RoleID: worlds.RoleViewer, Status: worlds.MembershipActive,
	})
	replay := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", body, headers)
	if replay.Code != http.StatusForbidden {
		t.Fatalf("downgraded replay status = %d body=%s", replay.Code, replay.Body.String())
	}
	if code := decodeCardError(t, replay).Code; code != "forbidden" {
		t.Fatalf("downgraded replay code = %q", code)
	}
	if len(f.repo.AuditEntries()) != audits || len(f.events.Events) != events {
		t.Fatalf("denied replay produced audit/events")
	}

	// Removing membership entirely is non-disclosing, even for a known idempotency key.
	f.worldRepo.SeedMembership(worlds.Membership{
		WorldID: cardWorldID, AccountID: cardEditorID, RoleID: worlds.RoleViewer, Status: worlds.MembershipRemoved,
	})
	removed := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", body, headers)
	if removed.Code != http.StatusNotFound {
		t.Fatalf("removed member replay status = %d body=%s", removed.Code, removed.Body.String())
	}

	// The original reader still observes exactly one created Card.
	viewerGet := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+first.ID, "viewer", "", nil)
	if viewerGet.Code != http.StatusOK {
		t.Fatalf("created card missing after denied replay: %d body=%s", viewerGet.Code, viewerGet.Body.String())
	}
}

func TestHTTPCardTypeChangeRevalidatesProperties(t *testing.T) {
	f := newCardFixture(t)
	firstType := f.createType("admin", `{
		"name":"First",
		"subtypes":[{"name":"First Sub"}],
		"propertyDefinitions":[{"key":"a","label":"A","kind":"text","required":true}]
	}`)
	secondType := f.createType("admin", `{
		"name":"Second",
		"subtypes":[{"name":"Second Sub"}],
		"propertyDefinitions":[{"key":"b","label":"B","kind":"text","required":true}]
	}`)
	card := f.createCard("editor", fmt.Sprintf(
		`{"name":"Switchable","typeId":%q,"subtypeId":%q,"properties":{"a":"value"}}`,
		firstType.ID, firstType.Subtypes[0].ID,
	), nil)

	rec := f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"typeId":%q}`, secondType.ID), map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid type switch status = %d body=%s", rec.Code, rec.Body.String())
	}
	payload := decodeCardError(t, rec)
	if !hasCardFieldError(payload, "properties.a") || !hasCardFieldError(payload, "properties.b") {
		t.Fatalf("type switch field errors = %+v", payload.FieldErrors)
	}

	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"typeId":%q,"properties":{"b":"new value"}}`, secondType.ID),
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("valid type switch status = %d body=%s", rec.Code, rec.Body.String())
	}
	updated := decodeCard(t, rec)
	if updated.TypeID == nil || *updated.TypeID != secondType.ID || updated.SubtypeID != nil ||
		updated.Properties["b"] != "new value" || len(updated.Properties) != 1 {
		t.Fatalf("unexpected type-switched card: %+v", updated)
	}

	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"subtypeId":%q}`, firstType.Subtypes[0].ID), map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "subtypeId") {
		t.Fatalf("mismatched subtype update status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardReferenceVisibilityAuthorization(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	docs := &stubDocumentAccess{
		read:  map[string]bool{cardHiddenDocID: false, cardWritableDocID: true},
		write: map[string]bool{cardHiddenDocID: false, cardWritableDocID: true},
	}
	f.service.SetDocumentAccess(docs)

	hiddenParent := cardHiddenDocID
	hiddenTargetID := "41000000-0000-4000-8000-000000000001"
	f.repo.SeedCard(Card{
		ID: hiddenTargetID, WorldID: cardWorldID, ParentDocumentID: &hiddenParent,
		Name: "Hidden Target", Aliases: []string{}, TypeID: testStringPtr(cardType.ID),
		Properties: map[string]any{"title": "Hidden"}, ContentBlocks: []ContentBlock{},
		Status: CardStatusActive, CreatedBy: cardEditorID, UpdatedBy: cardEditorID,
		CreatedAt: f.clock, UpdatedAt: f.clock, Version: 1,
	})
	visibleTarget := f.createCard("editor", fmt.Sprintf(
		`{"name":"Visible Target","typeId":%q,"parentDocumentId":%q,"properties":{"title":"Visible"}}`,
		cardType.ID, cardWritableDocID,
	), nil)

	// A hidden target cannot be selected through a property or content block.
	rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Hidden Property Ref","typeId":%q,"properties":{"title":"T","mentor":{"cardId":%q}}}`,
			cardType.ID, hiddenTargetID), nil)
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.mentor") {
		t.Fatalf("hidden property reference status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Hidden Block Ref","typeId":%q,"properties":{"title":"T"},"contentBlocks":[{"id":%q,"type":"cardReference","data":{"cardId":%q}}]}`,
			cardType.ID, cardBlockID1, hiddenTargetID), nil)
	if rec.Code != http.StatusUnprocessableEntity ||
		!hasCardFieldError(decodeCardError(t, rec), "contentBlocks[0].data.cardId") {
		t.Fatalf("hidden block reference status = %d body=%s", rec.Code, rec.Body.String())
	}

	card := f.createCard("editor", fmt.Sprintf(
		`{"name":"Visible Reference","typeId":%q,"properties":{"title":"T","mentor":{"cardId":%q}}}`,
		cardType.ID, visibleTarget.ID,
	), nil)
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"properties":{"title":"T","mentor":{"cardId":%q}}}`, hiddenTargetID),
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.mentor") {
		t.Fatalf("hidden reference update status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Unchanged references are not re-resolved, so unrelated property edits remain
	// possible even while document authorization is unavailable.
	docs.failed = true
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"properties":{"title":"Unchanged Ref","mentor":{"cardId":%q}}}`, visibleTarget.ID),
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("unchanged reference update status = %d body=%s", rec.Code, rec.Body.String())
	}

	// New or changed references fail closed when visibility authorization is unavailable.
	rec = f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor",
		fmt.Sprintf(`{"name":"Outage Ref","typeId":%q,"properties":{"title":"T","mentor":{"cardId":%q}}}`,
			cardType.ID, visibleTarget.ID), nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("reference authorization outage status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"properties":{"title":"Outage Ref","mentor":{"cardId":%q}}}`, hiddenTargetID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" {
		t.Fatalf("reference authorization outage update status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardPropertyHistoricalAndReplacementSemantics(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	legacyID := "42000000-0000-4000-8000-000000000001"
	f.repo.SeedCard(Card{
		ID: legacyID, WorldID: cardWorldID, Name: "Legacy", Aliases: []string{},
		TypeID: testStringPtr(cardType.ID), Properties: map[string]any{
			"title": "Legacy Title", "legacyFlag": true, "legacyText": "keep",
		},
		ContentBlocks: []ContentBlock{}, Status: CardStatusActive,
		CreatedBy: cardEditorID, UpdatedBy: cardEditorID,
		CreatedAt: f.clock, UpdatedAt: f.clock, Version: 1,
	})

	rec := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy card get status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := decodeCard(t, rec).Properties; got["legacyFlag"] != true || got["legacyText"] != "keep" {
		t.Fatalf("legacy properties not returned: %+v", got)
	}

	// Unrelated edits leave historical property values untouched.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "editor",
		`{"name":"Legacy Renamed"}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("legacy unrelated edit status = %d body=%s", rec.Code, rec.Body.String())
	}
	renamed := decodeCard(t, rec)
	if renamed.Properties["title"] != "Legacy Title" || renamed.Properties["legacyFlag"] != true ||
		renamed.Properties["legacyText"] != "keep" {
		t.Fatalf("unrelated edit rewrote legacy properties: %+v", renamed.Properties)
	}
	audits := f.repo.AuditEntries()
	last := audits[len(audits)-1]
	if len(last.ChangedFields) != 1 || last.ChangedFields[0] != "name" {
		t.Fatalf("unrelated edit changed fields = %+v", last.ChangedFields)
	}

	// Unchanged historical keys may pass through an explicit replacement map.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "editor",
		`{"properties":{"title":"Updated Title","legacyFlag":true,"legacyText":"keep"}}`,
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("historical retained properties update status = %d body=%s", rec.Code, rec.Body.String())
	}
	updated := decodeCard(t, rec)
	if len(updated.Properties) != 3 || updated.Properties["title"] != "Updated Title" ||
		updated.Properties["legacyFlag"] != true || updated.Properties["legacyText"] != "keep" {
		t.Fatalf("unexpected retained properties: %+v", updated.Properties)
	}

	// Historical keys cannot be added or modified as new input.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "editor",
		`{"properties":{"title":"Updated Title","legacyFlag":false,"legacyText":"keep"}}`,
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.legacyFlag") {
		t.Fatalf("modified historical property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "editor",
		`{"properties":{"title":"Updated Title","injected":"new"}}`,
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.injected") {
		t.Fatalf("new unknown property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "editor",
		`{"properties":{"legacyFlag":true,"legacyText":"keep"}}`,
		map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.title") {
		t.Fatalf("missing required property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "editor",
		`{"properties":{"title":null}}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.title") {
		t.Fatalf("null property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+legacyID, "viewer", "", nil)
	if got := decodeCard(t, rec); got.Version != 3 {
		t.Fatalf("rejected property updates mutated card: %+v", got)
	}
}

func TestHTTPCardPropertyReplacementAndConcurrency(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	target := f.createCard("editor", fmt.Sprintf(
		`{"name":"Target","typeId":%q,"properties":{"title":"Target"}}`, cardType.ID,
	), nil)
	card := f.createCard("editor", fmt.Sprintf(
		`{"name":"Card","typeId":%q,"properties":{"title":"T","power":7,"born":"2026-01-02T03:04:05Z","alive":true,"tier":"S","mentor":{"cardId":%q}}}`,
		cardType.ID, target.ID,
	), nil)

	// Supplying properties replaces the complete map and removes omitted optionals.
	rec := f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		`{"properties":{"title":"Only Title"}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("replacement update status = %d body=%s", rec.Code, rec.Body.String())
	}
	replaced := decodeCard(t, rec)
	if len(replaced.Properties) != 1 || replaced.Properties["title"] != "Only Title" {
		t.Fatalf("replacement properties = %+v", replaced.Properties)
	}
	auditCount := len(f.repo.AuditEntries())
	last := f.repo.AuditEntries()[auditCount-1]
	if len(last.ChangedFields) != 1 || last.ChangedFields[0] != "properties" {
		t.Fatalf("replacement audit changed fields = %+v", last.ChangedFields)
	}

	// An equivalent repeated update is a no-op with no version or audit increment.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		`{"properties":{"title":"Only Title"}}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` ||
		len(f.repo.AuditEntries()) != auditCount {
		t.Fatalf("idempotent property update status = %d audits=%d body=%s", rec.Code, len(f.repo.AuditEntries()), rec.Body.String())
	}

	// Stale property writes reject without partial mutation or audit records.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		`{"properties":{"title":"Stale"}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusPreconditionFailed || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("stale property update status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if got := decodeCard(t, rec); got.Version != 2 || got.Properties["title"] != "Only Title" ||
		len(f.repo.AuditEntries()) != auditCount {
		t.Fatalf("stale property update mutated card: %+v", got)
	}

	// Omitting properties keeps values unchanged and only records the edited field.
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		`{"name":"Renamed"}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("omitted properties update status = %d body=%s", rec.Code, rec.Body.String())
	}
	last = f.repo.AuditEntries()[len(f.repo.AuditEntries())-1]
	if len(last.ChangedFields) != 1 || last.ChangedFields[0] != "name" {
		t.Fatalf("omitted properties audit changed fields = %+v", last.ChangedFields)
	}

	// Null values, null maps, and invalid numbers are field-specific 422 errors.
	for _, tc := range []struct {
		body  string
		field string
	}{
		{`{"properties":null}`, "properties"},
		{`{"properties":{"title":"T","power":1e400}}`, "properties.power"},
		{`{"properties":{"title":null}}`, "properties.title"},
		{`{"properties":{"title":"T","power":"7"}}`, "properties.power"},
	} {
		rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
			tc.body, map[string]string{"If-Match": `"3"`})
		if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), tc.field) {
			t.Fatalf("invalid property %s status = %d body=%s", tc.body, rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "viewer", "", nil)
	if got := decodeCard(t, rec); got.Version != 3 || got.Properties["title"] != "Only Title" {
		t.Fatalf("invalid property updates mutated card: %+v", got)
	}
}

func TestHTTPCardSubtypeChangeValidatesProperties(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.createType("admin", `{
		"name":"Subtyped",
		"subtypes":[{"name":"First"},{"name":"Second"}],
		"propertyDefinitions":[{"key":"title","label":"Title","kind":"text","required":true}]
	}`)
	card := f.createCard("editor", fmt.Sprintf(
		`{"name":"Subtype Card","typeId":%q,"subtypeId":%q,"properties":{"title":"T"}}`,
		cardType.ID, cardType.Subtypes[0].ID,
	), nil)
	rec := f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor",
		fmt.Sprintf(`{"subtypeId":%q}`, cardType.Subtypes[1].ID), map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("subtype change status = %d body=%s", rec.Code, rec.Body.String())
	}
	changed := decodeCard(t, rec)
	if changed.SubtypeID == nil || *changed.SubtypeID != cardType.Subtypes[1].ID ||
		changed.Properties["title"] != "T" {
		t.Fatalf("unexpected subtype-changed card: %+v", changed)
	}

	// A subtype change revalidates the resulting property map.
	invalidID := "43000000-0000-4000-8000-000000000001"
	f.repo.SeedCard(Card{
		ID: invalidID, WorldID: cardWorldID, Name: "Invalid Subtype Card", Aliases: []string{},
		TypeID: testStringPtr(cardType.ID), SubtypeID: testStringPtr(cardType.Subtypes[0].ID),
		Properties: map[string]any{}, ContentBlocks: []ContentBlock{}, Status: CardStatusActive,
		CreatedBy: cardEditorID, UpdatedBy: cardEditorID,
		CreatedAt: f.clock, UpdatedAt: f.clock, Version: 1,
	})
	rec = f.request(http.MethodPatch, "/api/v1/worlds/"+cardWorldID+"/cards/"+invalidID, "editor",
		fmt.Sprintf(`{"subtypeId":%q}`, cardType.Subtypes[1].ID), map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties.title") {
		t.Fatalf("invalid subtype property revalidation status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardPropertyReferenceShapeAndLimits(t *testing.T) {
	f := newCardFixture(t)
	cardType := f.fullType()
	target := f.createCard("editor", fmt.Sprintf(
		`{"name":"Target","typeId":%q,"properties":{"title":"Target"}}`, cardType.ID,
	), nil)

	for _, tc := range []struct {
		name string
		body string
	}{
		{"reference extra key", fmt.Sprintf(
			`{"name":"X","typeId":%q,"properties":{"title":"T","mentor":{"cardId":%q,"extra":true}}}`,
			cardType.ID, target.ID)},
		{"reference missing cardId", fmt.Sprintf(
			`{"name":"X","typeId":%q,"properties":{"title":"T","mentor":{}}}`, cardType.ID)},
		{"reference bad UUID", fmt.Sprintf(
			`{"name":"X","typeId":%q,"properties":{"title":"T","mentor":{"cardId":"not-a-uuid"}}}`, cardType.ID)},
		{"option exact case", fmt.Sprintf(
			`{"name":"X","typeId":%q,"properties":{"title":"T","tier":"s"}}`, cardType.ID)},
		{"null known property", fmt.Sprintf(
			`{"name":"X","typeId":%q,"properties":{"title":null,"power":7}}`, cardType.ID)},
	} {
		rec := f.request(http.MethodPost, "/api/v1/worlds/"+cardWorldID+"/cards", "editor", tc.body, nil)
		field := "properties.mentor"
		if strings.HasPrefix(tc.name, "option") {
			field = "properties.tier"
		} else if strings.HasPrefix(tc.name, "null") {
			field = "properties.title"
		}
		if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), field) {
			t.Fatalf("%s status = %d body=%s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// The 200-property limit reports a collection-level field error.
	service := NewService(NewMemoryRepository(), worlds.NewMemoryRepository())
	values := make(map[string]any, maxProperties+1)
	for index := 0; index <= maxProperties; index++ {
		values[fmt.Sprintf("p%03d", index)] = "x"
	}
	_, fields, svcErr := service.validateProperties(
		context.Background(),
		accounts.Principal{AccountID: cardEditorID, Status: accounts.StatusActive},
		cardWorldID, nil, values, nil, nil,
	)
	if svcErr != nil || len(fields) == 0 || fields[0].Field != "properties" {
		t.Fatalf("max property validation errors = %+v svcErr=%v", fields, svcErr)
	}

	// Programmatic non-finite numbers are rejected by the finite-number guard.
	for _, nonFinite := range []any{math.NaN(), math.Inf(1), math.Inf(-1)} {
		_, fields, svcErr = service.validateProperties(
			context.Background(),
			accounts.Principal{AccountID: cardEditorID, Status: accounts.StatusActive},
			cardWorldID,
			[]CardPropertyDefinition{{Key: "n", Label: "N", Kind: PropertyKindNumber}},
			map[string]any{"n": nonFinite}, nil, nil,
		)
		if svcErr != nil || len(fields) != 1 || fields[0].Field != "properties.n" ||
			!strings.Contains(fields[0].Message, "finite") {
			t.Fatalf("non-finite number validation errors = %+v svcErr=%v", fields, svcErr)
		}
	}
}

func TestHTTPCardUntypedLifecycleAndAtomicConversion(t *testing.T) {
	f := newCardFixture(t)
	base := "/api/v1/worlds/" + cardWorldID + "/cards"

	rec := f.request(http.MethodPost, base, "editor", fmt.Sprintf(`{
		"name":"  Loose Note  ",
		"aliases":["Note"],
		"properties":{},
		"contentBlocks":[{"id":%q,"type":"text","data":{"text":"Freeform"}}]
	}`, cardBlockID1), nil)
	if rec.Code != http.StatusCreated || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("create untyped card status = %d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	untyped := decodeCard(t, rec)
	if untyped.TypeID != nil || untyped.SubtypeID != nil || untyped.Name != "Loose Note" ||
		untyped.Properties == nil || len(untyped.Properties) != 0 || len(untyped.Aliases) != 1 ||
		len(untyped.ContentBlocks) != 1 || untyped.ContentBlocks[0].Data["text"] != "Freeform" {
		t.Fatalf("unexpected untyped card: %+v", untyped)
	}

	// An explicit null typeId is equivalent to omitting it.
	rec = f.request(http.MethodPost, base, "editor",
		`{"name":"Null Typed Note","typeId":null,"subtypeId":null,"properties":{}}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create null-type card status = %d body=%s", rec.Code, rec.Body.String())
	}
	if nullTyped := decodeCard(t, rec); nullTyped.TypeID != nil || nullTyped.SubtypeID != nil ||
		nullTyped.Properties == nil || len(nullTyped.Properties) != 0 {
		t.Fatalf("unexpected null-type card: %+v", nullTyped)
	}

	cardType := f.fullType()
	rec = f.request(http.MethodGet, base, "viewer", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list cards with untyped status = %d body=%s", rec.Code, rec.Body.String())
	}
	page := decodeCardPage(t, rec)
	foundUntyped := false
	for _, item := range page.Items {
		if item.ID == untyped.ID {
			foundUntyped = true
			if item.TypeID != nil {
				t.Fatalf("listed untyped card has type: %+v", item)
			}
		}
	}
	if !foundUntyped {
		t.Fatalf("untyped card missing from unfiltered list: %+v", page.Items)
	}
	rec = f.request(http.MethodGet, base+"?typeId="+cardType.ID, "viewer", "", nil)
	if filtered := decodeCardPage(t, rec); rec.Code != http.StatusOK || len(filtered.Items) != 0 {
		t.Fatalf("typed filter included untyped cards: %d %+v", rec.Code, filtered.Items)
	}

	// Untyped Cards retain ordinary mutable fields.
	rec = f.request(http.MethodPatch, base+"/"+untyped.ID, "editor",
		`{"name":"Renamed Note","aliases":["Updated"],"properties":{}}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("update untyped card status = %d body=%s", rec.Code, rec.Body.String())
	}
	updatedUntyped := decodeCard(t, rec)
	if updatedUntyped.Name != "Renamed Note" || updatedUntyped.TypeID != nil || updatedUntyped.SubtypeID != nil ||
		updatedUntyped.Properties == nil || len(updatedUntyped.Properties) != 0 {
		t.Fatalf("unexpected updated untyped card: %+v", updatedUntyped)
	}

	rec = f.request(http.MethodPatch, base+"/"+untyped.ID, "editor",
		fmt.Sprintf(`{"subtypeId":%q}`, cardType.Subtypes[0].ID),
		map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "subtypeId") {
		t.Fatalf("untyped subtype rejection status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, base+"/"+untyped.ID, "editor",
		`{"properties":{"title":"Not allowed"}}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != http.StatusUnprocessableEntity || !hasCardFieldError(decodeCardError(t, rec), "properties") {
		t.Fatalf("untyped property rejection status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodGet, base+"/"+untyped.ID, "viewer", "", nil)
	if got := decodeCard(t, rec); rec.Code != http.StatusOK || got.Version != 2 ||
		got.Name != "Renamed Note" || len(got.Properties) != 0 {
		t.Fatalf("invalid untyped updates changed card: %d %+v", rec.Code, got)
	}

	typed := f.createCard("editor", fmt.Sprintf(
		`{"name":"Typed Card","typeId":%q,"subtypeId":%q,"properties":{"title":"Typed Title"}}`,
		cardType.ID, cardType.Subtypes[0].ID,
	), nil)
	typedPath := base + "/" + typed.ID
	for _, body := range []string{
		`{"typeId":null}`,
		`{"typeId":null,"subtypeId":null}`,
		`{"typeId":null,"properties":{}}`,
		`{"typeId":null,"subtypeId":null,"properties":{"title":"Typed Title"}}`,
	} {
		rec = f.request(http.MethodPatch, typedPath, "editor", body, map[string]string{"If-Match": `"1"`})
		if rec.Code != http.StatusConflict {
			t.Fatalf("incomplete conversion %s status = %d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	rec = f.request(http.MethodGet, typedPath, "viewer", "", nil)
	if unchanged := decodeCard(t, rec); rec.Code != http.StatusOK || unchanged.Version != 1 ||
		unchanged.TypeID == nil || *unchanged.TypeID != cardType.ID ||
		unchanged.SubtypeID == nil || *unchanged.SubtypeID != cardType.Subtypes[0].ID ||
		unchanged.Properties["title"] != "Typed Title" {
		t.Fatalf("conflicted conversion modified card: %d %+v", rec.Code, unchanged)
	}

	rec = f.request(http.MethodPatch, typedPath, "editor",
		`{"typeId":null,"subtypeId":null,"properties":{}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("atomic conversion status = %d body=%s", rec.Code, rec.Body.String())
	}
	converted := decodeCard(t, rec)
	if converted.TypeID != nil || converted.SubtypeID != nil ||
		converted.Properties == nil || len(converted.Properties) != 0 || converted.Version != 2 {
		t.Fatalf("unexpected converted card: %+v", converted)
	}

	// A typed Card with no stored properties may convert without an explicit
	// properties patch, but subtypeId must still be explicitly nulled.
	emptyType := f.createType("admin", `{"name":"Plain"}`)
	emptyTyped := f.createCard("editor", fmt.Sprintf(
		`{"name":"Empty Typed","typeId":%q,"properties":{}}`, emptyType.ID,
	), nil)
	emptyPath := base + "/" + emptyTyped.ID
	rec = f.request(http.MethodPatch, emptyPath, "editor", `{"typeId":null}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusConflict {
		t.Fatalf("conversion without subtypeId status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.request(http.MethodPatch, emptyPath, "editor", `{"typeId":null,"subtypeId":null}`,
		map[string]string{"If-Match": `"1"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("empty-property conversion status = %d body=%s", rec.Code, rec.Body.String())
	}
	emptyConverted := decodeCard(t, rec)
	if emptyConverted.TypeID != nil || emptyConverted.SubtypeID != nil || len(emptyConverted.Properties) != 0 {
		t.Fatalf("unexpected empty-property converted card: %+v", emptyConverted)
	}
}

func testStringPtr(value string) *string {
	return &value
}
