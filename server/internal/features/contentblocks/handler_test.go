package contentblocks

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rossete/internal/features/accounts"
)

type fakeAuthenticator struct {
	actor accounts.Principal
}

func (a fakeAuthenticator) Authenticate(_ context.Context, token string) (accounts.Principal, error) {
	if token != "valid-token" {
		return accounts.Principal{}, accounts.ErrUnauthenticated
	}
	return a.actor, nil
}

type handlerFixture struct {
	*testFixture
	handler *Handler
	mux     *http.ServeMux
	base    string
}

func newHandlerFixture() *handlerFixture {
	f := newTestFixture()
	handler := NewHandler(f.service, fakeAuthenticator{actor: f.owner}, nil)
	mux := http.NewServeMux()
	handler.Register(mux)
	return &handlerFixture{
		testFixture: f,
		handler:     handler,
		mux:         mux,
		base:        "/api/v1/worlds/" + f.worldID + "/documents/" + f.docID + "/content-blocks",
	}
}

func (f *handlerFixture) request(t *testing.T, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer valid-token")
	for key, value := range headers {
		if value == "\x00remove" {
			req.Header.Del(key)
			continue
		}
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	f.mux.ServeHTTP(recorder, req)
	return recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), target); err != nil {
		t.Fatalf("decode response body %q: %v", recorder.Body.String(), err)
	}
}

func TestHandlerContentBlockContract(t *testing.T) {
	f := newHandlerFixture()

	unauthorized := httptest.NewRequest(http.MethodGet, f.base, nil)
	unauthorizedRecorder := httptest.NewRecorder()
	f.mux.ServeHTTP(unauthorizedRecorder, unauthorized)
	if unauthorizedRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d body=%s", unauthorizedRecorder.Code, unauthorizedRecorder.Body.String())
	}
	if unauthorizedRecorder.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("missing WWW-Authenticate header")
	}

	listResponse := f.request(t, http.MethodGet, f.base, "", nil)
	if listResponse.Code != http.StatusOK || listResponse.Header().Get("ETag") != `"1"` {
		t.Fatalf("empty list status=%d etag=%q body=%s", listResponse.Code, listResponse.Header().Get("ETag"), listResponse.Body.String())
	}
	var listBody Collection
	decodeBody(t, listResponse, &listBody)
	if listBody.DocumentID != f.docID || listBody.Version != 1 || listBody.Items == nil || len(listBody.Items) != 0 {
		t.Fatalf("empty list body = %+v", listBody)
	}

	malformed := f.request(t, http.MethodPost, f.base, `{`, map[string]string{"If-Match": `"1"`})
	if malformed.Code != http.StatusBadRequest {
		t.Fatalf("malformed status = %d body=%s", malformed.Code, malformed.Body.String())
	}
	unknownField := f.request(t, http.MethodPost, f.base,
		`{"type":"text","schemaVersion":1,"data":{"content":{"type":"doc"}},"extra":true}`,
		map[string]string{"If-Match": `"1"`})
	if unknownField.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d body=%s", unknownField.Code, unknownField.Body.String())
	}
	var errorBody ServiceError
	decodeBody(t, unknownField, &errorBody)
	if errorBody.Code != "invalid_request" || errorBody.FieldErrors["extra"] == nil {
		t.Fatalf("unknown field error body = %+v", errorBody)
	}

	missingData := f.request(t, http.MethodPost, f.base, `{"type":"text","schemaVersion":1}`, map[string]string{"If-Match": `"1"`})
	if missingData.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing data status = %d body=%s", missingData.Code, missingData.Body.String())
	}
	decodeBody(t, missingData, &errorBody)
	if errorBody.Code != "validation_error" || errorBody.FieldErrors["data"] == nil {
		t.Fatalf("missing data error body = %+v", errorBody)
	}

	missingIfMatch := f.request(t, http.MethodPost, f.base,
		`{"type":"text","schemaVersion":1,"data":{"content":{"type":"doc"}}}`, nil)
	if missingIfMatch.Code != http.StatusPreconditionRequired || missingIfMatch.Header().Get("ETag") != "" {
		t.Fatalf("missing If-Match status = %d etag=%q body=%s",
			missingIfMatch.Code, missingIfMatch.Header().Get("ETag"), missingIfMatch.Body.String())
	}
	decodeBody(t, missingIfMatch, &errorBody)
	if errorBody.Code != "precondition_required" {
		t.Fatalf("missing If-Match body = %+v", errorBody)
	}

	invalidKey := f.request(t, http.MethodPost, f.base,
		`{"type":"text","schemaVersion":1,"data":{"content":{"type":"doc"}}}`,
		map[string]string{"If-Match": `"1"`, "Idempotency-Key": "not-a-uuid"})
	if invalidKey.Code != http.StatusBadRequest {
		t.Fatalf("invalid idempotency key status = %d body=%s", invalidKey.Code, invalidKey.Body.String())
	}

	createBody := `{"type":"text","schemaVersion":1,"data":{"content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}}}`
	created := f.request(t, http.MethodPost, f.base, createBody, map[string]string{
		"If-Match": `"1"`, "Idempotency-Key": testUUID(901),
	})
	if created.Code != http.StatusCreated || created.Header().Get("ETag") != `"2"` {
		t.Fatalf("create status=%d etag=%q body=%s", created.Code, created.Header().Get("ETag"), created.Body.String())
	}
	if !strings.HasPrefix(created.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("create content type = %q", created.Header().Get("Content-Type"))
	}
	var createdBlock Block
	decodeBody(t, created, &createdBlock)
	expectedLocation := f.base + "/" + createdBlock.ID
	if created.Header().Get("Location") != expectedLocation {
		t.Fatalf("location = %q, want %q", created.Header().Get("Location"), expectedLocation)
	}
	if createdBlock.Type != BlockTypeText || createdBlock.Position != 0 || createdBlock.SchemaVersion != 1 {
		t.Fatalf("created block = %+v", createdBlock)
	}

	gotBlock := f.request(t, http.MethodGet, expectedLocation, "", nil)
	if gotBlock.Code != http.StatusOK || gotBlock.Header().Get("ETag") != `"2"` {
		t.Fatalf("get block status=%d etag=%q body=%s", gotBlock.Code, gotBlock.Header().Get("ETag"), gotBlock.Body.String())
	}
	var gotBody Block
	decodeBody(t, gotBlock, &gotBody)
	if gotBody.ID != createdBlock.ID || gotBody.DocumentID != f.docID {
		t.Fatalf("get block body = %+v", gotBody)
	}

	invalidBlockID := f.request(t, http.MethodGet, f.base+"/not-a-uuid", "", nil)
	if invalidBlockID.Code != http.StatusBadRequest {
		t.Fatalf("invalid block id status = %d body=%s", invalidBlockID.Code, invalidBlockID.Body.String())
	}

	emptyPatch := f.request(t, http.MethodPatch, expectedLocation, `{}`, map[string]string{"If-Match": `"2"`})
	if emptyPatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty patch status = %d body=%s", emptyPatch.Code, emptyPatch.Body.String())
	}
	unknownPatch := f.request(t, http.MethodPatch, expectedLocation, `{"type":"media"}`, map[string]string{"If-Match": `"2"`})
	if unknownPatch.Code != http.StatusBadRequest {
		t.Fatalf("unknown patch field status = %d body=%s", unknownPatch.Code, unknownPatch.Body.String())
	}
	badPatch := f.request(t, http.MethodPatch, expectedLocation, `{"data":"not-object"}`, map[string]string{"If-Match": `"2"`})
	if badPatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad patch data status = %d body=%s", badPatch.Code, badPatch.Body.String())
	}

	patchBody := `{"data":{"content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Edited"}]}]}}}`
	patched := f.request(t, http.MethodPatch, expectedLocation, patchBody, map[string]string{"If-Match": `"2"`})
	if patched.Code != http.StatusOK || patched.Header().Get("ETag") != `"3"` {
		t.Fatalf("patch status=%d etag=%q body=%s", patched.Code, patched.Header().Get("ETag"), patched.Body.String())
	}
	var patchedBlock Block
	decodeBody(t, patched, &patchedBlock)
	if patchedBlock.ID != createdBlock.ID || string(patchedBlock.Data) != compactTextForTest(t, patchBody) {
		t.Fatalf("patched block = %+v", patchedBlock)
	}

	stale := f.request(t, http.MethodPatch, expectedLocation, patchBody, map[string]string{"If-Match": `"1"`})
	if stale.Code != http.StatusPreconditionFailed || stale.Header().Get("ETag") != `"3"` {
		t.Fatalf("stale patch status=%d etag=%q body=%s", stale.Code, stale.Header().Get("ETag"), stale.Body.String())
	}
	decodeBody(t, stale, &errorBody)
	if errorBody.Code != "precondition_failed" {
		t.Fatalf("stale patch body = %+v", errorBody)
	}

	missingMovePosition := f.request(t, http.MethodPost, expectedLocation+"/move", `{}`, map[string]string{"If-Match": `"3"`})
	if missingMovePosition.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing move position status = %d body=%s", missingMovePosition.Code, missingMovePosition.Body.String())
	}
	moved := f.request(t, http.MethodPost, expectedLocation+"/move", `{"position":4}`, map[string]string{"If-Match": `"3"`})
	if moved.Code != http.StatusOK || moved.Header().Get("ETag") != `"4"` {
		t.Fatalf("move status=%d etag=%q body=%s", moved.Code, moved.Header().Get("ETag"), moved.Body.String())
	}
	var movedBody Collection
	decodeBody(t, moved, &movedBody)
	if movedBody.Version != 4 || len(movedBody.Items) != 1 || movedBody.Items[0].ID != createdBlock.ID ||
		movedBody.Items[0].Position != 0 {
		t.Fatalf("moved body = %+v", movedBody)
	}

	deleted := f.request(t, http.MethodDelete, expectedLocation, "", map[string]string{"If-Match": `"4"`})
	if deleted.Code != http.StatusNoContent || deleted.Header().Get("ETag") != `"5"` || deleted.Body.Len() != 0 {
		t.Fatalf("delete status=%d etag=%q body=%q", deleted.Code, deleted.Header().Get("ETag"), deleted.Body.String())
	}
	finalList := f.request(t, http.MethodGet, f.base, "", nil)
	if finalList.Code != http.StatusOK || finalList.Header().Get("ETag") != `"5"` {
		t.Fatalf("final list status=%d etag=%q body=%s", finalList.Code, finalList.Header().Get("ETag"), finalList.Body.String())
	}
	var finalBody Collection
	decodeBody(t, finalList, &finalBody)
	if finalBody.Version != 5 || len(finalBody.Items) != 0 {
		t.Fatalf("final collection = %+v", finalBody)
	}
}

func compactTextForTest(t *testing.T, body string) string {
	t.Helper()
	var value map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatalf("decode patch body: %v", err)
	}
	compact, err := compactJSON(value["data"])
	if err != nil {
		t.Fatalf("compact data: %v", err)
	}
	return string(compact)
}
