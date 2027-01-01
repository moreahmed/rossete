package cards

import (
	"context"
	"net/http"
	"rossete/internal/features/accounts"
	"testing"
)

func TestRelationshipCardAuthorizationAndCapabilityHint(t *testing.T) {
	f := newCardFixture(t)
	card := f.createCard("editor", `{"name":"Endpoint"}`, nil)
	doc := cardWritableDocID
	card.ParentDocumentID = &doc
	f.repo.SeedCard(card)
	access := &stubDocumentAccess{write: map[string]bool{doc: false}}
	f.service.SetDocumentAccess(access)
	actor := accounts.Principal{AccountID: cardEditorID, Status: accounts.StatusActive}
	for _, principal := range []accounts.Principal{
		{AccountID: cardViewerID, Status: accounts.StatusActive},
		{AccountID: cardOutsiderID, Status: accounts.StatusActive},
		{AccountID: cardEditorID, Status: accounts.StatusDeactivated},
	} {
		if _, e := f.service.AuthorizeRelationshipCard(context.Background(), principal, cardWorldID, card.ID, true); e == nil {
			t.Fatalf("unauthorized principal accepted: %+v", principal)
		}
	}
	if _, e := f.service.AuthorizeRelationshipCard(context.Background(), actor, cardWorldID, card.ID, true); e == nil || e.Status != 403 {
		t.Fatal(e)
	}
	rec := f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", "", nil)
	if rec.Code != 200 || rec.Header().Get("X-Rossete-Can-Update-Cards") != "false" {
		t.Fatalf("status=%d hint=%s", rec.Code, rec.Header().Get("X-Rossete-Can-Update-Cards"))
	}
	access.write[doc] = true
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", "", nil)
	if rec.Code != 200 || rec.Header().Get("X-Rossete-Can-Update-Cards") != "true" {
		t.Fatal(rec.Code, rec.Header())
	}
	access.failed = true
	if _, e := f.service.AuthorizeRelationshipCard(context.Background(), actor, cardWorldID, card.ID, true); e == nil || e.Status != 503 {
		t.Fatal(e)
	}
	rec = f.request(http.MethodGet, "/api/v1/worlds/"+cardWorldID+"/cards/"+card.ID, "editor", "", nil)
	if rec.Code != 503 || rec.Header().Get("X-Rossete-Can-Update-Cards") == "true" {
		t.Fatal("permission outage did not fail closed", rec.Code)
	}
}
