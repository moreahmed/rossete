package contentblocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/documents"
	"rossete/internal/platform/httpx"
)

func testUUID(n int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}

type fakeDocumentAccess struct {
	docs     map[string]documents.ContentDocument
	viewerID string
	outsider string
}

func (f *fakeDocumentAccess) ResolveContentDocument(
	_ context.Context, actor accounts.Principal, worldID, documentID string,
) (documents.ContentDocument, *documents.ServiceError) {
	if actor.AccountID != "" && actor.AccountID == f.outsider {
		return documents.ContentDocument{}, &documents.ServiceError{
			Status: http.StatusNotFound, Code: "world_not_found", Message: "World was not found.",
		}
	}
	doc, ok := f.docs[normalizeID(worldID)+":"+normalizeID(documentID)]
	if !ok {
		return documents.ContentDocument{}, &documents.ServiceError{
			Status: http.StatusNotFound, Code: "document_not_found", Message: "The document or folder was not found.",
		}
	}
	if actor.AccountID == f.viewerID {
		if !doc.Active {
			return documents.ContentDocument{}, &documents.ServiceError{
				Status: http.StatusNotFound, Code: "document_not_found", Message: "The document or folder was not found.",
			}
		}
		doc.Write = false
	}
	return doc, nil
}

type fakeMediaAccess struct {
	allowed map[string]map[string]bool
	err     error
}

func (f *fakeMediaAccess) ResolveContentMedia(
	_ context.Context, _ accounts.Principal, worldID, mediaID string,
) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.allowed[normalizeID(worldID)][normalizeID(mediaID)], nil
}

type testFixture struct {
	ctx            context.Context
	worldID        string
	otherWorldID   string
	docID          string
	otherDocID     string
	folderID       string
	archivedDocID  string
	owner          accounts.Principal
	viewer         accounts.Principal
	outsider       accounts.Principal
	ownerID        string
	viewerID       string
	outsiderID     string
	mediaID        string
	otherMediaID   string
	docs           *fakeDocumentAccess
	media          *fakeMediaAccess
	repo           *MemoryRepository
	service        *Service
	createSequence int
}

func newTestFixture() *testFixture {
	f := &testFixture{
		worldID:       testUUID(1),
		otherWorldID:  testUUID(2),
		docID:         testUUID(3),
		folderID:      testUUID(4),
		archivedDocID: testUUID(5),
		otherDocID:    testUUID(6),
		ownerID:       testUUID(7),
		viewerID:      testUUID(8),
		outsiderID:    testUUID(9),
		mediaID:       testUUID(10),
		otherMediaID:  testUUID(11),
	}
	f.ctx = httpx.WithCorrelationID(context.Background(), "correlation-test")
	f.owner = accounts.Principal{AccountID: f.ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive}
	f.viewer = accounts.Principal{AccountID: f.viewerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive}
	f.outsider = accounts.Principal{AccountID: f.outsiderID, PlatformRole: accounts.RolePlatformAdmin, Status: accounts.StatusActive}
	f.docs = &fakeDocumentAccess{
		docs: map[string]documents.ContentDocument{
			f.worldID + ":" + f.docID: {
				ID: f.docID, WorldID: f.worldID, Status: documents.StatusActive, Active: true, Read: true, Write: true,
			},
			f.worldID + ":" + f.archivedDocID: {
				ID: f.archivedDocID, WorldID: f.worldID, Status: documents.StatusArchived, Active: false, Read: true, Write: true,
			},
			f.otherWorldID + ":" + f.otherDocID: {
				ID: f.otherDocID, WorldID: f.otherWorldID, Status: documents.StatusActive, Active: true, Read: true, Write: true,
			},
		},
		viewerID: f.viewerID,
		outsider: f.outsiderID,
	}
	f.media = &fakeMediaAccess{allowed: map[string]map[string]bool{
		f.worldID: {f.mediaID: true},
	}}
	f.repo = NewMemoryRepository()
	f.service = NewService(f.repo, f.docs, NewDefaultRegistry(f.media))
	f.service.SetMediaAccess(f.media)
	f.service.SetClock(func() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC) })
	f.service.SetIDGenerator(func() string {
		f.createSequence++
		return testUUID(100 + f.createSequence)
	})
	return f
}

func textData(text string) json.RawMessage {
	if text == "" {
		return json.RawMessage(`{"content":{"type":"doc"}}`)
	}
	encoded, _ := json.Marshal(map[string]any{
		"content": map[string]any{
			"type": "doc",
			"content": []any{
				map[string]any{
					"type": "paragraph",
					"content": []any{
						map[string]any{"type": "text", "text": text},
					},
				},
			},
		},
	})
	return encoded
}

func mediaData(mediaID, caption string) json.RawMessage {
	object := map[string]any{"mediaId": mediaID}
	if caption != "" {
		object["caption"] = caption
	}
	encoded, _ := json.Marshal(object)
	return encoded
}

func assertProblem(t *testing.T, err *ServiceError, status int, code string) {
	t.Helper()
	if err == nil || err.Status != status || err.Code != code {
		t.Fatalf("error = %+v, want %d %s", err, status, code)
	}
}

func mustList(t *testing.T, f *testFixture, actor accounts.Principal, worldID, docID string) Collection {
	t.Helper()
	collection, err := f.service.List(f.ctx, actor, worldID, docID)
	if err != nil {
		t.Fatalf("list content blocks: %+v", err)
	}
	return collection
}

func mustCreate(t *testing.T, f *testFixture, actor accounts.Principal, ifMatch, key string, req CreateRequest) BlockResult {
	t.Helper()
	result, err := f.service.Create(f.ctx, actor, f.worldID, f.docID, ifMatch, key, req)
	if err != nil {
		t.Fatalf("create content block: %+v", err)
	}
	return result
}

func (f *testFixture) seedCollection(t *testing.T, worldID, docID string, version int, blocks []Block) {
	t.Helper()
	f.repo.mu.Lock()
	defer f.repo.mu.Unlock()
	key := memoryCollectionKey(worldID, docID)
	f.repo.collections[key] = &memoryCollection{version: version, blocks: cloneBlocks(blocks)}
}

func TestMixedBlocksLifecycleAndUnknownPreservation(t *testing.T) {
	f := newTestFixture()
	empty := mustList(t, f, f.owner, f.worldID, f.docID)
	if empty.Version != 1 || empty.DocumentID != f.docID || empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("initial collection = %+v", empty)
	}

	textResult := mustCreate(t, f, f.owner, versionTag(1), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Hello World"),
	})
	if textResult.Version != 2 || textResult.Block.Position != 0 || textResult.Block.ID == "" ||
		textResult.Block.DocumentID != f.docID || textResult.Block.CreatedBy != f.ownerID ||
		textResult.Block.UpdatedBy != f.ownerID {
		t.Fatalf("created text block = %+v version=%d", textResult.Block, textResult.Version)
	}
	if _, err := validateUUIDResult(textResult.Block.ID); err != nil {
		t.Fatalf("created block id %q is not a UUID: %v", textResult.Block.ID, err)
	}

	position := 0
	mediaResult := mustCreate(t, f, f.owner, versionTag(2), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Position: &position, Data: mediaData(f.mediaID, "Caption"),
	})
	if mediaResult.Version != 3 || mediaResult.Block.Position != 0 {
		t.Fatalf("created media block = %+v version=%d", mediaResult.Block, mediaResult.Version)
	}
	collection := mustList(t, f, f.owner, f.worldID, f.docID)
	if collection.Version != 3 || len(collection.Items) != 2 ||
		collection.Items[0].ID != mediaResult.Block.ID || collection.Items[1].ID != textResult.Block.ID ||
		collection.Items[0].Position != 0 || collection.Items[1].Position != 1 {
		t.Fatalf("ordered collection after insert = %+v", collection)
	}

	unknownData := json.RawMessage(`{"widget":{"nested":[1,2,3],"label":"Keep me"}}`)
	unknown := Block{
		ID: testUUID(500), DocumentID: f.docID, WorldID: f.worldID,
		Type: "tool.future-widget", SchemaVersion: 9, Position: 2, Data: unknownData,
		CreatedBy: f.ownerID, UpdatedBy: f.ownerID,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	persisted := cloneBlocks(collection.Items)
	persisted = append(persisted, unknown)
	f.seedCollection(t, f.worldID, f.docID, 4, persisted)

	collection = mustList(t, f, f.owner, f.worldID, f.docID)
	if collection.Version != 4 || len(collection.Items) != 3 {
		t.Fatalf("collection with unknown block = %+v", collection)
	}
	if collection.Items[2].Type != unknown.Type || collection.Items[2].SchemaVersion != 9 ||
		string(collection.Items[2].Data) != string(unknownData) {
		t.Fatalf("unknown block was rewritten on read: %+v", collection.Items[2])
	}
	gotUnknown, err := f.service.Get(f.ctx, f.owner, f.worldID, f.docID, unknown.ID)
	if err != nil || string(gotUnknown.Block.Data) != string(unknownData) || gotUnknown.Version != 4 {
		t.Fatalf("get unknown block = %+v error=%+v", gotUnknown, err)
	}

	updateResult, err := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, textResult.Block.ID, versionTag(4), UpdateRequest{
		Data: textData("Updated"),
	})
	if err != nil {
		t.Fatalf("update text block: %+v", err)
	}
	if updateResult.Version != 5 || updateResult.Block.ID != textResult.Block.ID ||
		updateResult.Block.Position != 1 || updateResult.Block.UpdatedBy != f.ownerID {
		t.Fatalf("updated text block = %+v version=%d", updateResult.Block, updateResult.Version)
	}
	collection = mustList(t, f, f.owner, f.worldID, f.docID)
	if collection.Items[0].ID != mediaResult.Block.ID || collection.Items[2].ID != unknown.ID ||
		string(collection.Items[2].Data) != string(unknownData) ||
		string(collection.Items[1].Data) != string(textData("Updated")) {
		t.Fatalf("update damaged sibling blocks: %+v", collection)
	}

	moveResult, moveErr := f.service.Move(f.ctx, f.owner, f.worldID, f.docID, unknown.ID, versionTag(5), MoveRequest{Position: 0})
	if moveErr != nil {
		t.Fatalf("move unknown block: %+v", moveErr)
	}
	if moveResult.Version != 6 || len(moveResult.Items) != 3 ||
		moveResult.Items[0].ID != unknown.ID || moveResult.Items[1].ID != mediaResult.Block.ID || moveResult.Items[2].ID != textResult.Block.ID {
		t.Fatalf("moved collection = %+v", moveResult)
	}
	for index, block := range moveResult.Items {
		if block.Position != index {
			t.Fatalf("position not normalized at %d: %+v", index, block)
		}
	}
	persistedAfterMove := mustList(t, f, f.owner, f.worldID, f.docID)
	if !reflect.DeepEqual(strippedItems(persistedAfterMove.Items), strippedItems(moveResult.Items)) {
		t.Fatalf("persisted order differs from move response: %+v", persistedAfterMove)
	}

	delVersion, delErr := f.service.Delete(f.ctx, f.owner, f.worldID, f.docID, mediaResult.Block.ID, versionTag(6))
	if delErr != nil || delVersion != 7 {
		t.Fatalf("delete media block version=%d error=%+v", delVersion, delErr)
	}
	collection = mustList(t, f, f.owner, f.worldID, f.docID)
	if collection.Version != 7 || len(collection.Items) != 2 ||
		collection.Items[0].ID != unknown.ID || collection.Items[0].Position != 0 ||
		collection.Items[1].ID != textResult.Block.ID || collection.Items[1].Position != 1 ||
		string(collection.Items[0].Data) != string(unknownData) {
		t.Fatalf("collection after delete = %+v", collection)
	}

	// Unknown block editing is rejected as a provider conflict while move and
	// delete remain explicit supported actions.
	_, updateUnknownErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, unknown.ID, versionTag(7), UpdateRequest{Data: unknownData})
	assertProblem(t, updateUnknownErr, http.StatusConflict, "block_provider_unavailable")
	_, createUnknownErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(7), "", CreateRequest{
		Type: "tool.unknown", SchemaVersion: 1, Data: json.RawMessage(`{"payload":true}`),
	})
	assertProblem(t, createUnknownErr, http.StatusUnprocessableEntity, "validation_error")
	if createUnknownErr.FieldErrors["type"] == nil {
		t.Fatalf("unknown type error missing type field error: %+v", createUnknownErr)
	}

	_, blankTypeErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(7), "", CreateRequest{
		Type: "   ", SchemaVersion: 1, Data: textData(""),
	})
	assertProblem(t, blankTypeErr, http.StatusUnprocessableEntity, "validation_error")
	_, versionErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(7), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 2, Data: textData(""),
	})
	assertProblem(t, versionErr, http.StatusUnprocessableEntity, "validation_error")
	if versionErr.FieldErrors["schemaVersion"] == nil {
		t.Fatalf("schema version error missing field error: %+v", versionErr)
	}
	badHTML := json.RawMessage(`{"content":{"type":"doc","content":[{"type":"paragraph","content":"<script>alert(1)</script>"}]}}`)
	_, textErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(7), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: badHTML,
	})
	assertProblem(t, textErr, http.StatusUnprocessableEntity, "validation_error")
	if textErr.FieldErrors["data.content"] == nil {
		t.Fatalf("text validation error missing content error: %+v", textErr)
	}
	scriptNode := json.RawMessage(`{"content":{"type":"doc","content":[{"type":"script","text":"alert(1)"}]}}`)
	_, nodeErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(7), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: scriptNode,
	})
	assertProblem(t, nodeErr, http.StatusUnprocessableEntity, "validation_error")
	negative := -1
	_, positionErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(7), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Position: &negative, Data: textData(""),
	})
	assertProblem(t, positionErr, http.StatusUnprocessableEntity, "validation_error")
}

func validateUUIDResult(id string) (bool, error) {
	if !validUUID(id) {
		return false, fmt.Errorf("invalid UUID %q", id)
	}
	return true, nil
}

func strippedItems(items []Block) []Block {
	result := cloneBlocks(items)
	for index := range result {
		result[index].WorldID = ""
	}
	return result
}

func TestMediaBlockReferencesAndValidation(t *testing.T) {
	f := newTestFixture()
	created := mustCreate(t, f, f.owner, versionTag(1), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: mediaData(f.mediaID, "Initial"),
	})
	if created.Version != 2 || created.Block.Type != BlockTypeMedia {
		t.Fatalf("created media block = %+v", created)
	}

	updated, updateErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(2), UpdateRequest{
		Data: mediaData(f.mediaID, "Edited caption"),
	})
	if updateErr != nil || updated.Version != 3 {
		t.Fatalf("update media caption version=%d error=%+v", updated.Version, updateErr)
	}

	// An unchanged reference remains saveable after the asset is removed.
	delete(f.media.allowed[f.worldID], f.mediaID)
	preserved, preservedErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(3), UpdateRequest{
		Data: mediaData(f.mediaID, "Caption after removal"),
	})
	if preservedErr != nil || preserved.Version != 4 {
		t.Fatalf("unchanged removed media reference was rejected: %+v", preservedErr)
	}

	// Introducing a different unavailable or cross-World asset is rejected
	// without changing the block or version.
	f.media.allowed[f.otherWorldID] = map[string]bool{f.otherMediaID: true}
	_, crossWorldErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(4), UpdateRequest{
		Data: mediaData(f.otherMediaID, "Cross World"),
	})
	assertProblem(t, crossWorldErr, http.StatusNotFound, "media_not_found")
	collection := mustList(t, f, f.owner, f.worldID, f.docID)
	if collection.Version != 4 || string(collection.Items[0].Data) != string(mediaData(f.mediaID, "Caption after removal")) {
		t.Fatalf("failed media update changed state: %+v", collection)
	}

	invalidID := json.RawMessage(`{"mediaId":"not-a-uuid"}`)
	_, invalidIDErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: invalidID,
	})
	assertProblem(t, invalidIDErr, http.StatusUnprocessableEntity, "validation_error")
	if invalidIDErr.FieldErrors["data.mediaId"] == nil {
		t.Fatalf("invalid mediaId error missing field error: %+v", invalidIDErr)
	}
	missingID := json.RawMessage(`{"caption":"No ID"}`)
	_, missingIDErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: missingID,
	})
	assertProblem(t, missingIDErr, http.StatusUnprocessableEntity, "validation_error")

	extraField := json.RawMessage(fmt.Sprintf(`{"mediaId":%q,"url":"https://example.invalid/x.png"}`, f.mediaID))
	_, extraErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: extraField,
	})
	assertProblem(t, extraErr, http.StatusUnprocessableEntity, "validation_error")
	if extraErr.FieldErrors["data.url"] == nil {
		t.Fatalf("extra media field error missing field error: %+v", extraErr)
	}

	longCaption := json.RawMessage(fmt.Sprintf(`{"mediaId":%q,"caption":%q}`, f.mediaID, strings.Repeat("a", maxMediaCaptionLength+1)))
	_, captionErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: longCaption,
	})
	assertProblem(t, captionErr, http.StatusUnprocessableEntity, "validation_error")
	if captionErr.FieldErrors["data.caption"] == nil {
		t.Fatalf("long caption error missing field error: %+v", captionErr)
	}
	longAlt := json.RawMessage(fmt.Sprintf(`{"mediaId":%q,"altText":%q}`, f.mediaID, strings.Repeat("b", maxMediaAltTextLength+1)))
	_, altErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: longAlt,
	})
	assertProblem(t, altErr, http.StatusUnprocessableEntity, "validation_error")
	if altErr.FieldErrors["data.altText"] == nil {
		t.Fatalf("long altText error missing field error: %+v", altErr)
	}

	f.media.err = errors.New("media dependency offline")
	_, unavailableErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: mediaData(f.otherMediaID, "Retry"),
	})
	assertProblem(t, unavailableErr, http.StatusServiceUnavailable, "service_unavailable")
	if unavailableErr.RetryAfterSeconds == nil {
		t.Fatalf("unavailable media error missing retryAfterSeconds: %+v", unavailableErr)
	}
}

func TestOptimisticConcurrencyAndIdempotency(t *testing.T) {
	f := newTestFixture()
	key := testUUID(900)
	request := CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("Retry me")}
	first := mustCreate(t, f, f.owner, versionTag(1), key, request)
	if first.Version != 2 {
		t.Fatalf("first create version = %d", first.Version)
	}
	replay, replayErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(1), key, request)
	if replayErr != nil || replay.Block.ID != first.Block.ID || replay.Version != 2 {
		t.Fatalf("idempotent replay = %+v error=%+v", replay, replayErr)
	}
	if collection := mustList(t, f, f.owner, f.worldID, f.docID); collection.Version != 2 || len(collection.Items) != 1 {
		t.Fatalf("replay created another block: %+v", collection)
	}

	_, reusedErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(2), key, CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Different payload"),
	})
	assertProblem(t, reusedErr, http.StatusConflict, "idempotency_key_reused")

	_, staleCreateErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(1), testUUID(901), CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Stale"),
	})
	assertProblem(t, staleCreateErr, http.StatusPreconditionFailed, "precondition_failed")
	if staleCreateErr.CurrentVersion != 2 {
		t.Fatalf("stale create current version = %d", staleCreateErr.CurrentVersion)
	}
	if collection := mustList(t, f, f.owner, f.worldID, f.docID); collection.Version != 2 || len(collection.Items) != 1 {
		t.Fatalf("stale create changed collection: %+v", collection)
	}

	_, missingHeaderErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, "", "", request)
	assertProblem(t, missingHeaderErr, http.StatusPreconditionRequired, "precondition_required")
	_, malformedHeaderErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, "1", "", request)
	assertProblem(t, malformedHeaderErr, http.StatusBadRequest, "invalid_if_match")

	_, staleUpdateErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, first.Block.ID, versionTag(1), UpdateRequest{
		Data: textData("Stale update"),
	})
	assertProblem(t, staleUpdateErr, http.StatusPreconditionFailed, "precondition_failed")
	if staleUpdateErr.CurrentVersion != 2 {
		t.Fatalf("stale update current version = %d", staleUpdateErr.CurrentVersion)
	}
	_, staleMoveErr := f.service.Move(f.ctx, f.owner, f.worldID, f.docID, first.Block.ID, versionTag(1), MoveRequest{Position: 0})
	assertProblem(t, staleMoveErr, http.StatusPreconditionFailed, "precondition_failed")
	_, staleDeleteErr := f.service.Delete(f.ctx, f.owner, f.worldID, f.docID, first.Block.ID, versionTag(1))
	assertProblem(t, staleDeleteErr, http.StatusPreconditionFailed, "precondition_failed")

	version, deleteErr := f.service.Delete(f.ctx, f.owner, f.worldID, f.docID, first.Block.ID, versionTag(2))
	if deleteErr != nil || version != 3 {
		t.Fatalf("delete version=%d error=%+v", version, deleteErr)
	}
	_, missingBlockErr := f.service.Get(f.ctx, f.owner, f.worldID, f.docID, first.Block.ID)
	assertProblem(t, missingBlockErr, http.StatusNotFound, "block_not_found")
	_, updateDeletedErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, first.Block.ID, versionTag(3), UpdateRequest{
		Data: textData("Gone"),
	})
	assertProblem(t, updateDeletedErr, http.StatusNotFound, "block_not_found")
	_, invalidBlockIDErr := f.service.Get(f.ctx, f.owner, f.worldID, f.docID, "bad-id")
	assertProblem(t, invalidBlockIDErr, http.StatusBadRequest, "invalid_block_id")
}

func TestAuthorizationLifecycleAndCrossWorld(t *testing.T) {
	f := newTestFixture()

	mustCreate(t, f, f.owner, versionTag(1), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Visible"),
	})

	_, folderErr := f.service.List(f.ctx, f.owner, f.worldID, f.folderID)
	assertProblem(t, folderErr, http.StatusNotFound, "document_not_found")
	_, folderCreateErr := f.service.Create(f.ctx, f.owner, f.worldID, f.folderID, versionTag(1), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Folder child"),
	})
	assertProblem(t, folderCreateErr, http.StatusNotFound, "document_not_found")

	_, crossWorldDocErr := f.service.List(f.ctx, f.owner, f.worldID, f.otherDocID)
	assertProblem(t, crossWorldDocErr, http.StatusNotFound, "document_not_found")
	_, reverseCrossWorldErr := f.service.List(f.ctx, f.owner, f.otherWorldID, f.docID)
	assertProblem(t, reverseCrossWorldErr, http.StatusNotFound, "document_not_found")
	_, outsiderErr := f.service.List(f.ctx, f.outsider, f.worldID, f.docID)
	assertProblem(t, outsiderErr, http.StatusNotFound, "world_not_found")

	viewerCollection := mustList(t, f, f.viewer, f.worldID, f.docID)
	if len(viewerCollection.Items) != 1 || viewerCollection.Version != 2 {
		t.Fatalf("viewer list = %+v", viewerCollection)
	}
	blockID := viewerCollection.Items[0].ID
	_, viewerCreateErr := f.service.Create(f.ctx, f.viewer, f.worldID, f.docID, versionTag(2), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Forbidden"),
	})
	assertProblem(t, viewerCreateErr, http.StatusForbidden, "forbidden")
	_, viewerUpdateErr := f.service.Update(f.ctx, f.viewer, f.worldID, f.docID, blockID, versionTag(2), UpdateRequest{
		Data: textData("Forbidden"),
	})
	assertProblem(t, viewerUpdateErr, http.StatusForbidden, "forbidden")
	_, viewerMoveErr := f.service.Move(f.ctx, f.viewer, f.worldID, f.docID, blockID, versionTag(2), MoveRequest{Position: 0})
	assertProblem(t, viewerMoveErr, http.StatusForbidden, "forbidden")
	_, viewerDeleteErr := f.service.Delete(f.ctx, f.viewer, f.worldID, f.docID, blockID, versionTag(2))
	assertProblem(t, viewerDeleteErr, http.StatusForbidden, "forbidden")

	archivedBlock := Block{
		ID: testUUID(600), DocumentID: f.archivedDocID, WorldID: f.worldID,
		Type: BlockTypeText, SchemaVersion: 1, Position: 0, Data: textData("Archived"),
		CreatedBy: f.ownerID, UpdatedBy: f.ownerID,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	f.seedCollection(t, f.worldID, f.archivedDocID, 4, []Block{archivedBlock})
	if archivedList := mustList(t, f, f.owner, f.worldID, f.archivedDocID); archivedList.Version != 4 || len(archivedList.Items) != 1 {
		t.Fatalf("archived document read = %+v", archivedList)
	}
	_, archivedViewerListErr := f.service.List(f.ctx, f.viewer, f.worldID, f.archivedDocID)
	assertProblem(t, archivedViewerListErr, http.StatusNotFound, "document_not_found")
	_, archivedCreateErr := f.service.Create(f.ctx, f.owner, f.worldID, f.archivedDocID, versionTag(4), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("No"),
	})
	assertProblem(t, archivedCreateErr, http.StatusConflict, "invalid_document_state")
	_, archivedUpdateErr := f.service.Update(f.ctx, f.owner, f.worldID, f.archivedDocID, archivedBlock.ID, versionTag(4), UpdateRequest{
		Data: textData("No"),
	})
	assertProblem(t, archivedUpdateErr, http.StatusConflict, "invalid_document_state")
	_, archivedMoveErr := f.service.Move(f.ctx, f.owner, f.worldID, f.archivedDocID, archivedBlock.ID, versionTag(4), MoveRequest{Position: 0})
	assertProblem(t, archivedMoveErr, http.StatusConflict, "invalid_document_state")
	_, archivedDeleteErr := f.service.Delete(f.ctx, f.owner, f.worldID, f.archivedDocID, archivedBlock.ID, versionTag(4))
	assertProblem(t, archivedDeleteErr, http.StatusConflict, "invalid_document_state")
	if collection := mustList(t, f, f.owner, f.worldID, f.archivedDocID); collection.Version != 4 || len(collection.Items) != 1 {
		t.Fatalf("archived mutation changed collection: %+v", collection)
	}
}

func TestReplayReauthorizesRevokedWritePermission(t *testing.T) {
	f := newTestFixture()
	key := testUUID(950)
	request := CreateRequest{Type: BlockTypeText, SchemaVersion: 1, Data: textData("Original")}
	created := mustCreate(t, f, f.owner, versionTag(1), key, request)
	collection := mustList(t, f, f.owner, f.worldID, f.docID)
	if collection.Version != 2 || len(collection.Items) != 1 || collection.Items[0].ID != created.Block.ID {
		t.Fatalf("created collection = %+v", collection)
	}
	audits := len(f.repo.Audits())

	// Permission is revoked between the original save and its queued retry.
	docKey := normalizeID(f.worldID) + ":" + normalizeID(f.docID)
	doc := f.docs.docs[docKey]
	doc.Write = false
	f.docs.docs[docKey] = doc
	_, replayErr := f.service.Create(f.ctx, f.owner, f.worldID, f.docID, versionTag(1), key, request)
	assertProblem(t, replayErr, http.StatusForbidden, "forbidden")
	if got := mustList(t, f, f.owner, f.worldID, f.docID); got.Version != 2 || len(got.Items) != 1 {
		t.Fatalf("denied replay changed collection: %+v", got)
	}
	if len(f.repo.Audits()) != audits {
		t.Fatalf("denied replay wrote an audit record")
	}

	// Cross-World document references are rejected on every mutation path.
	doc.Write = true
	f.docs.docs[docKey] = doc
	_, crossCreateErr := f.service.Create(f.ctx, f.owner, f.worldID, f.otherDocID, versionTag(2), "", request)
	assertProblem(t, crossCreateErr, http.StatusNotFound, "document_not_found")
	_, crossUpdateErr := f.service.Update(f.ctx, f.owner, f.worldID, f.otherDocID, created.Block.ID, versionTag(2), UpdateRequest{
		Data: textData("Cross World"),
	})
	assertProblem(t, crossUpdateErr, http.StatusNotFound, "document_not_found")
	_, crossDeleteErr := f.service.Delete(f.ctx, f.owner, f.otherWorldID, f.docID, created.Block.ID, versionTag(2))
	assertProblem(t, crossDeleteErr, http.StatusNotFound, "document_not_found")
	if got := mustList(t, f, f.owner, f.worldID, f.docID); got.Version != 2 || len(got.Items) != 1 {
		t.Fatalf("cross-World mutation changed collection: %+v", got)
	}
}

func TestAtomicityAndAuditTrail(t *testing.T) {
	f := newTestFixture()
	// A repository callback failure must leave persisted blocks, version, and
	// audit records untouched.
	auditsBefore := len(f.repo.Audits())
	_, err := f.repo.Mutate(f.ctx, MutationRequest{
		WorldID: f.worldID, DocumentID: f.docID, ActorID: f.ownerID, CorrelationID: "corr",
		Now: time.Now().UTC(),
	}, func(snapshot Snapshot) (Mutation, error) {
		blocks := append(cloneBlocks(snapshot.Blocks), Block{
			ID: testUUID(700), DocumentID: f.docID, WorldID: f.worldID,
			Type: BlockTypeText, SchemaVersion: 1, Position: 0, Data: textData("Ghost"),
			CreatedBy: f.ownerID, UpdatedBy: f.ownerID, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		})
		return Mutation{
			Blocks: blocks,
			Audit:  AuditEntry{Action: ActionBlockCreated, BlockID: testUUID(700), ChangedFields: []string{"data"}},
		}, errors.New("simulated persistence failure")
	})
	if err == nil {
		t.Fatal("expected simulated repository failure")
	}
	if collection := mustList(t, f, f.owner, f.worldID, f.docID); collection.Version != 1 || len(collection.Items) != 0 {
		t.Fatalf("failed callback committed changes: %+v", collection)
	}
	if len(f.repo.Audits()) != auditsBefore {
		t.Fatalf("failed callback committed audit records")
	}

	created := mustCreate(t, f, f.owner, versionTag(1), "", CreateRequest{
		Type: BlockTypeText, SchemaVersion: 1, Data: textData("Audited"),
	})
	if _, updateErr := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(2), UpdateRequest{
		Data: textData("Audited again"),
	}); updateErr != nil {
		t.Fatalf("update audited block: %+v", updateErr)
	}
	moved, moveErr := f.service.Move(f.ctx, f.owner, f.worldID, f.docID, created.Block.ID, versionTag(3), MoveRequest{Position: 0})
	if moveErr != nil || moved.Version != 4 {
		t.Fatalf("move audited block = %+v error=%+v", moved, moveErr)
	}

	// Create media with valid asset, then update to a removed/cross-World ID
	// and verify provider validation inside the mutation rolls back the
	// attempted change.
	removedMedia := testUUID(555)
	f.media.allowed[f.worldID][f.mediaID] = true
	mediaCreated := mustCreate(t, f, f.owner, versionTag(4), "", CreateRequest{
		Type: BlockTypeMedia, SchemaVersion: 1, Data: mediaData(f.mediaID, "Audited media"),
	})
	versionBeforeFailure := mediaCreated.Version
	beforeFailure := mustList(t, f, f.owner, f.worldID, f.docID)
	auditCount := len(f.repo.Audits())
	_, failedUpdate := f.service.Update(f.ctx, f.owner, f.worldID, f.docID, mediaCreated.Block.ID, versionTag(versionBeforeFailure), UpdateRequest{
		Data: mediaData(removedMedia, "Missing asset"),
	})
	assertProblem(t, failedUpdate, http.StatusNotFound, "media_not_found")
	afterFailure := mustList(t, f, f.owner, f.worldID, f.docID)
	if afterFailure.Version != beforeFailure.Version ||
		!reflect.DeepEqual(strippedItems(afterFailure.Items), strippedItems(beforeFailure.Items)) {
		t.Fatalf("failed provider validation changed state: before=%+v after=%+v", beforeFailure, afterFailure)
	}
	if len(f.repo.Audits()) != auditCount {
		t.Fatalf("failed provider validation wrote an audit record")
	}

	// Verify structural audit records for each successful operation type.
	audits := f.repo.Audits()
	actions := make([]string, 0, len(audits))
	for _, audit := range audits {
		actions = append(actions, audit.Action)
	}
	for _, want := range []string{ActionBlockCreated, ActionBlockUpdated, ActionBlockReordered, ActionBlockDeleted} {
		found := false
		for _, action := range actions {
			if action == want {
				found = true
				break
			}
		}
		if want == ActionBlockDeleted {
			// Delete is exercised after the audit snapshot below.
			continue
		}
		if !found {
			t.Fatalf("missing audit action %s in %v", want, actions)
		}
	}
	for _, audit := range audits {
		if audit.DocumentID != f.docID || audit.WorldID != f.worldID || audit.ActorID != f.ownerID ||
			audit.BlockID == "" || audit.CollectionVersion < 2 || audit.OccurredAt.IsZero() ||
			audit.CorrelationID != "correlation-test" {
			t.Fatalf("incomplete audit record: %+v", audit)
		}
	}
	createdAudit := audits[0]
	if createdAudit.Action != ActionBlockCreated || createdAudit.OldPosition != nil ||
		createdAudit.NewPosition == nil || *createdAudit.NewPosition != 0 ||
		createdAudit.BlockID != created.Block.ID {
		t.Fatalf("created audit = %+v", createdAudit)
	}
	updatedAudit := audits[1]
	if updatedAudit.Action != ActionBlockUpdated || updatedAudit.OldPosition == nil || updatedAudit.NewPosition == nil ||
		*updatedAudit.OldPosition != *updatedAudit.NewPosition {
		t.Fatalf("updated audit = %+v", updatedAudit)
	}
	reorderedAudit := audits[2]
	if reorderedAudit.Action != ActionBlockReordered || reorderedAudit.OldPosition == nil || reorderedAudit.NewPosition == nil ||
		*reorderedAudit.OldPosition != *reorderedAudit.NewPosition {
		t.Fatalf("reordered single-block audit = %+v", reorderedAudit)
	}

	// Delete the media block and verify its audit record is committed with
	// the version increment and without payload contents.
	finalVersion, deleteErr := f.service.Delete(f.ctx, f.owner, f.worldID, f.docID, mediaCreated.Block.ID, versionTag(versionBeforeFailure))
	if deleteErr != nil || finalVersion != versionBeforeFailure+1 {
		t.Fatalf("delete media block version=%d error=%+v", finalVersion, deleteErr)
	}
	audits = f.repo.Audits()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != ActionBlockDeleted || lastAudit.BlockID != mediaCreated.Block.ID ||
		lastAudit.OldPosition == nil || *lastAudit.OldPosition != mediaCreated.Block.Position ||
		lastAudit.NewPosition != nil || lastAudit.CollectionVersion != finalVersion {
		t.Fatalf("deleted audit = %+v", lastAudit)
	}
}
