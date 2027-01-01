package cards

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestHTTPCardBlockReferencesAndFutureSchemas(t *testing.T) {
	f := newCardFixture(t)
	card := f.createCard("editor", `{"name":"Enriched","contentBlocks":[{"id":"`+cardBlockID1+`","type":"media","data":{"mediaId":"`+cardMediaID+`"}}]}`, nil)
	base := "/api/v1/worlds/" + cardWorldID + "/cards/" + card.ID
	resolver := &stubMediaResolver{allowed: map[string]bool{}}
	f.service.SetMediaResolver(resolver)
	rec := f.request("PATCH", base+"/content-blocks/"+cardBlockID1, "editor", `{"type":"media","schemaVersion":1,"data":{"mediaId":"`+cardMediaID+`","caption":"Retained"}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != 200 {
		t.Fatalf("retained removed media=%d %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{
		`{"type":"media","schemaVersion":1,"data":{"mediaId":"` + cardMissingMediaID + `"}}`,
		`{"type":"cardReference","schemaVersion":1,"data":{"cardId":"` + cardMissingCardID + `"}}`,
	} {
		rec = f.request("POST", base+"/content-blocks", "editor", body, map[string]string{"If-Match": `"2"`})
		if rec.Code != 404 {
			t.Fatalf("inaccessible reference=%d %s", rec.Code, rec.Body.String())
		}
	}
	current, _ := f.repo.GetCard(context.Background(), cardWorldID, card.ID)
	current.ContentBlocks = append(current.ContentBlocks, ContentBlock{ID: cardBlockID2, Type: "future", SchemaVersion: 8, Data: map[string]any{"future": "preserve"}})
	f.repo.SeedCard(current)
	rec = f.request("POST", base+"/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"New"}}`, map[string]string{"If-Match": `"2"`})
	if rec.Code != 201 {
		t.Fatalf("append alongside future=%d %s", rec.Code, rec.Body.String())
	}
	card = decodeCard(t, rec)
	if card.ContentBlocks[1].SchemaVersion != 8 || card.ContentBlocks[1].Data["future"] != "preserve" {
		t.Fatalf("future overwritten=%+v", card.ContentBlocks)
	}
	rec = f.request("PATCH", base+"/content-blocks/"+cardBlockID2, "editor", `{"type":"text","schemaVersion":1,"data":{"text":"Overwrite"}}`, map[string]string{"If-Match": `"3"`})
	if rec.Code != 409 {
		t.Fatalf("overwrite future=%d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardEnrichmentDocumentAndDependencyFailures(t *testing.T) {
	f := newCardFixture(t)
	card := f.createCard("editor", `{"name":"Enriched","parentDocumentId":"`+cardParentDocID+`"}`, nil)
	base := "/api/v1/worlds/" + cardWorldID + "/cards/" + card.ID
	docs := &stubDocumentAccess{write: map[string]bool{cardParentDocID: false}}
	f.service.SetDocumentAccess(docs)
	for _, operation := range []struct{ method, suffix, body string }{
		{"PATCH", "", `{"aliases":["Alias"]}`},
		{"PATCH", "", `{"coverImage":null}`},
		{"POST", "/content-blocks", `{"type":"text","schemaVersion":1,"data":{"text":"New"}}`},
	} {
		rec := f.request(operation.method, base+operation.suffix, "editor", operation.body, map[string]string{"If-Match": `"1"`})
		if rec.Code != 403 {
			t.Fatalf("read-only document mutation=%d %s", rec.Code, rec.Body.String())
		}
	}
	f.service.SetDocumentAccess(nil)
	rec := f.request("POST", base+"/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"New"}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != 503 {
		t.Fatalf("missing document dependency=%d %s", rec.Code, rec.Body.String())
	}
	f.service.SetDocumentAccess(&stubDocumentAccess{})
	f.service.SetMediaResolver(nil)
	rec = f.request("POST", base+"/content-blocks", "editor", `{"type":"media","schemaVersion":1,"data":{"mediaId":"`+cardMediaID+`"}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != 503 {
		t.Fatalf("missing media dependency=%d %s", rec.Code, rec.Body.String())
	}
	f.service.blocks = nil
	rec = f.request("POST", base+"/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"New"}}`, map[string]string{"If-Match": `"1"`})
	if rec.Code != 503 {
		t.Fatalf("missing registry=%d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardBlockLifecycle(t *testing.T) {
	f := newCardFixture(t)
	card := f.createCard("editor", `{"name":"Enriched"}`, nil)
	base := "/api/v1/worlds/" + cardWorldID + "/cards/" + card.ID
	mutate := func(method, suffix, body string, version int, status int) Card {
		t.Helper()
		rec := f.request(method, base+suffix, "editor", body, map[string]string{"If-Match": etag(version)})
		if rec.Code != status {
			t.Fatalf("%s %s: status=%d body=%s", method, suffix, rec.Code, rec.Body.String())
		}
		if status == 204 {
			if rec.Header().Get("ETag") != etag(version+1) {
				t.Fatalf("delete ETag=%s", rec.Header().Get("ETag"))
			}
			return Card{}
		}
		if rec.Header().Get("ETag") != etag(version+1) {
			t.Fatalf("ETag=%s", rec.Header().Get("ETag"))
		}
		return decodeCard(t, rec)
	}
	card = mutate("POST", "/content-blocks", `{"type":"text","schemaVersion":1,"data":{"text":"First"}}`, 1, 201)
	first := card.ContentBlocks[0].ID
	if first == "" || card.ContentBlocks[0].SchemaVersion != 1 {
		t.Fatalf("block=%+v", card.ContentBlocks[0])
	}
	card = mutate("POST", "/content-blocks", `{"type":"note","schemaVersion":1,"data":{"text":"Second"}}`, 2, 201)
	second := card.ContentBlocks[1].ID
	card = mutate("PATCH", "/content-blocks/"+first, `{"type":"text","schemaVersion":1,"data":{"text":"Edited"}}`, 3, 200)
	if card.ContentBlocks[0].ID != first || card.ContentBlocks[0].Data["text"] != "Edited" {
		t.Fatalf("update lost identity/data: %+v", card.ContentBlocks)
	}
	card = mutate("PUT", "/content-block-order", fmt.Sprintf(`{"blockIds":[%q,%q]}`, second, first), 4, 200)
	if card.ContentBlocks[0].ID != second {
		t.Fatalf("order=%+v", card.ContentBlocks)
	}
	mutate("DELETE", "/content-blocks/"+first, "", 5, 204)
	rec := f.request("GET", base, "viewer", "", nil)
	card = decodeCard(t, rec)
	if len(card.ContentBlocks) != 1 || card.ContentBlocks[0].ID != second || card.Version != 6 {
		t.Fatalf("persisted=%+v", card)
	}
	rec = f.request("DELETE", base+"/content-blocks/"+first, "editor", "", map[string]string{"If-Match": `"6"`})
	if rec.Code != 204 || rec.Header().Get("ETag") != `"6"` {
		t.Fatalf("idempotent delete=%d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPCardBlockMutationFailuresAreAtomic(t *testing.T) {
	f := newCardFixture(t)
	card := f.createCard("editor", `{"name":"Enriched","contentBlocks":[{"id":"`+cardBlockID1+`","type":"text","data":{"text":"Original"}}]}`, nil)
	base := "/api/v1/worlds/" + cardWorldID + "/cards/" + card.ID
	tests := []struct {
		name, method, suffix, token, body, match string
		status                                   int
	}{
		{"missing precondition", "POST", "/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"New"}}`, "", 428},
		{"stale", "DELETE", "/content-blocks/" + cardBlockID1, "editor", "", `"2"`, 412},
		{"viewer", "DELETE", "/content-blocks/" + cardBlockID1, "viewer", "", `"1"`, 403},
		{"missing version", "POST", "/content-blocks", "editor", `{"type":"text","data":{"text":"New"}}`, `"1"`, 422},
		{"future version", "POST", "/content-blocks", "editor", `{"type":"text","schemaVersion":2,"data":{"text":"New"}}`, `"1"`, 422},
		{"unknown type", "POST", "/content-blocks", "editor", `{"type":"script","schemaVersion":1,"data":{}}`, `"1"`, 422},
		{"client id", "POST", "/content-blocks", "editor", `{"id":"` + cardBlockID2 + `","type":"text","schemaVersion":1,"data":{"text":"New"}}`, `"1"`, 400},
		{"unknown data field", "POST", "/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"New","html":"x"}}`, `"1"`, 422},
		{"malicious text", "POST", "/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"<img src=x onerror=alert(1)>"}}`, `"1"`, 422},
		{"nested unsafe config", "POST", "/content-blocks", "editor", `{"type":"map","schemaVersion":1,"data":{"config":{"nested":{"url":"javascript:alert(1)"}}}}`, `"1"`, 422},
		{"unsafe embed", "POST", "/content-blocks", "editor", `{"type":"embed","schemaVersion":1,"data":{"url":"data:text/html,bad"}}`, `"1"`, 422},
		{"missing order IDs", "PUT", "/content-block-order", "editor", `{"blockIds":[]}`, `"1"`, 422},
		{"foreign order ID", "PUT", "/content-block-order", "editor", `{"blockIds":["` + cardBlockID2 + `"]}`, `"1"`, 422},
		{"missing block", "PATCH", "/content-blocks/" + cardBlockID2, "editor", `{"type":"text","schemaVersion":1,"data":{"text":"New"}}`, `"1"`, 404},
		{"oversized collection", "POST", "/content-blocks", "editor", `{"type":"text","schemaVersion":1,"data":{"text":"` + strings.Repeat("界", 90000) + `"}}`, `"1"`, 422},
	}
	before := len(f.repo.AuditEntries())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := map[string]string{}
			if tt.match != "" {
				headers["If-Match"] = tt.match
			}
			rec := f.request(tt.method, base+tt.suffix, tt.token, tt.body, headers)
			if rec.Code != tt.status {
				t.Fatalf("status=%d want=%d body=%s", rec.Code, tt.status, rec.Body.String())
			}
			current := decodeCard(t, f.request(http.MethodGet, base, "editor", "", nil))
			if current.Version != 1 || len(current.ContentBlocks) != 1 || current.ContentBlocks[0].Data["text"] != "Original" {
				t.Fatalf("failed mutation changed card: %+v", current)
			}
			if len(f.repo.AuditEntries()) != before {
				t.Fatal("failed mutation wrote audit")
			}
		})
	}
}

func TestHTTPCardUnicodeAliasesAndCrop(t *testing.T) {
	f := newCardFixture(t)
	for _, aliases := range []string{`["Straße","STRASSE"]`, `["Café","Cafe\u0301"]`, `["Enriched"]`, `["` + strings.Repeat("a", 101) + `"]`} {
		rec := f.request("POST", "/api/v1/worlds/"+cardWorldID+"/cards", "editor", `{"name":"Enriched","aliases":`+aliases+`}`, nil)
		if rec.Code != 422 {
			t.Fatalf("aliases=%s status=%d body=%s", aliases, rec.Code, rec.Body.String())
		}
	}
	card := f.createCard("editor", `{"name":"Enriched","aliases":[" Cafe\u0301 ","Straße"]}`, nil)
	if card.Aliases[0] != "Café" {
		t.Fatalf("aliases not normalized=%v", card.Aliases)
	}
	for _, query := range []string{"Cafe%CC%81", "STRASSE"} {
		rec := f.request("GET", "/api/v1/worlds/"+cardWorldID+"/cards?query="+query, "viewer", "", nil)
		if page := decodeCardPage(t, rec); len(page.Items) != 1 {
			t.Fatalf("query=%s page=%+v", query, page)
		}
	}
	base := "/api/v1/worlds/" + cardWorldID + "/cards/" + card.ID
	for _, body := range []string{`{"name":"STRASSE"}`, `{"coverImage":{"mediaId":"` + cardMediaID + `","crop":{"width":0.5,"height":0.5}}}`} {
		rec := f.request("PATCH", base, "editor", body, map[string]string{"If-Match": `"1"`})
		if rec.Code != 422 {
			t.Fatalf("invalid patch status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
}
