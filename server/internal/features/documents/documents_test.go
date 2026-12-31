package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"rossete/internal/features/accounts"
	"rossete/internal/features/worlds"
)

type testRepository struct {
	nodes   []Node
	replays map[string]string
	commits []mutation
}

func (r *testRepository) List(_ context.Context, worldID string) ([]Node, error) {
	nodes := make([]Node, 0)
	for _, node := range r.nodes {
		if node.WorldID == worldID {
			nodes = append(nodes, node)
		}
	}
	return nodes, nil
}

func (r *testRepository) Ancestors(ctx context.Context, worldID, _ string) ([]Node, error) {
	return r.List(ctx, worldID)
}

func (r *testRepository) Mutate(ctx context.Context, worldID, actorID, key string, apply func([]Node, string) (mutation, error)) error {
	nodes, _ := r.List(ctx, worldID)
	replayKey := worldID + ":" + actorID + ":" + key
	result, err := apply(nodes, r.replays[replayKey])
	if err != nil {
		return err
	}
	if key != "" {
		r.replays[replayKey] = result.nodeID
	}
	if len(result.changes) != 0 {
		r.commits = append(r.commits, result)
	}
	for _, change := range result.changes {
		index := slices.IndexFunc(r.nodes, func(node Node) bool { return node.ID == change.after.ID })
		if index == -1 {
			r.nodes = append(r.nodes, change.after)
		} else {
			r.nodes[index] = change.after
		}
	}
	return nil
}

type testPublisher struct {
	events []Event
}

func (p *testPublisher) Publish(_ context.Context, event Event) { p.events = append(p.events, event) }

type testPermissions func(accounts.Principal, Node) (Permission, error)

func (p testPermissions) Permissions(_ context.Context, actor accounts.Principal, node Node) (Permission, error) {
	return p(actor, node)
}

type fixture struct {
	ctx       context.Context
	world     string
	other     string
	owner     accounts.Principal
	viewer    accounts.Principal
	outsider  accounts.Principal
	repo      *testRepository
	publisher *testPublisher
	service   *Service
}

func newFixture() fixture {
	f := fixture{
		ctx: context.Background(), world: newID(), other: newID(),
		owner:    accounts.Principal{AccountID: newID(), PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		viewer:   accounts.Principal{AccountID: newID(), PlatformRole: accounts.RoleUser, Status: accounts.StatusActive},
		outsider: accounts.Principal{AccountID: newID(), PlatformRole: accounts.RolePlatformAdmin, Status: accounts.StatusActive},
		repo:     &testRepository{replays: make(map[string]string)}, publisher: &testPublisher{},
	}
	worldRepo := worlds.NewMemoryRepository()
	for _, id := range []string{f.world, f.other} {
		worldRepo.Seed(worlds.World{ID: id, OwnerAccountID: f.owner.AccountID, Status: worlds.StatusActive})
	}
	worldRepo.SeedMembership(worlds.Membership{
		WorldID: f.world, AccountID: f.viewer.AccountID, Status: worlds.MembershipActive, RoleID: worlds.RoleViewer,
	})
	f.service = NewService(f.repo, worldRepo, nil, f.publisher)
	return f
}

func (f fixture) create(t *testing.T, worldID, kind, name string, parent *string, position *int) Node {
	t.Helper()
	result, err := f.service.Create(f.ctx, f.owner, worldID, "", CreateRequest{Kind: kind, Name: name, ParentID: parent, Position: position})
	if err != nil {
		t.Fatalf("create %s: %+v", name, err)
	}
	return result.Node
}

func (f fixture) get(t *testing.T, id string) Node {
	t.Helper()
	result, err := f.service.Get(f.ctx, f.owner, f.world, id)
	if err != nil {
		t.Fatalf("get %s: %+v", id, err)
	}
	return result.Node
}

func assertProblem(t *testing.T, err *ServiceError, status int, code string) {
	t.Helper()
	if err == nil || err.Status != status || err.Code != code {
		t.Fatalf("error = %+v, want %d %s", err, status, code)
	}
}

func TestHierarchyOrderingVersionsAndLimits(t *testing.T) {
	f := newFixture()
	older := f.create(t, f.world, KindFolder, "Older", nil, nil)
	first := 0
	newer := f.create(t, f.world, KindDocument, "Newer", nil, &first)
	if node := f.get(t, older.ID); node.Position != 1 || node.Version != 2 {
		t.Fatalf("shifted sibling = %+v", node)
	}
	name := "Renamed"
	_, err := f.service.Update(f.ctx, f.owner, f.world, older.ID, versionTag(older.Version), UpdateRequest{Name: &name})
	assertProblem(t, err, http.StatusPreconditionFailed, "precondition_failed")
	if err.CurrentVersion != 2 {
		t.Fatalf("stale error version = %d", err.CurrentVersion)
	}
	_, err = f.service.Update(f.ctx, f.owner, f.world, older.ID, "", UpdateRequest{Name: &name})
	assertProblem(t, err, http.StatusPreconditionRequired, "precondition_required")
	_, err = f.service.Create(f.ctx, f.owner, f.world, "", CreateRequest{Kind: KindFolder, Name: "older"})
	assertProblem(t, err, http.StatusConflict, "document_name_conflict")
	nested := f.create(t, f.world, KindFolder, "Nested", &older.ID, nil)
	_, err = f.service.Move(f.ctx, f.owner, f.world, older.ID, versionTag(2), MoveRequest{ParentID: &nested.ID})
	assertProblem(t, err, http.StatusUnprocessableEntity, "validation_error")
	foreign := f.create(t, f.other, KindDocument, "Foreign", nil, nil)
	_, err = f.service.Move(f.ctx, f.owner, f.world, older.ID, versionTag(2), MoveRequest{ParentID: &foreign.ID})
	assertProblem(t, err, http.StatusNotFound, "document_not_found")

	tree, _, err := f.service.Tree(f.ctx, f.viewer, f.world, 1)
	if err != nil || !tree.Truncated || len(tree.Roots) != 2 || tree.Roots[0].ID != newer.ID {
		t.Fatalf("bounded viewer tree = %+v error=%+v", tree, err)
	}
	filter := ListFilter{FilterParent: true, Limit: 1}
	page, _, err := f.service.List(f.ctx, f.owner, f.world, filter)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != newer.ID || page.NextCursor == nil {
		t.Fatalf("first page = %+v error=%+v", page, err)
	}
	filter.Cursor = *page.NextCursor
	page, _, err = f.service.List(f.ctx, f.owner, f.world, filter)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != older.ID || page.NextCursor != nil {
		t.Fatalf("second page = %+v error=%+v", page, err)
	}
	parent := nested
	for level := 3; level <= MaxDepth; level++ {
		parent = f.create(t, f.world, KindDocument, fmt.Sprintf("Level %d", level), &parent.ID, nil)
	}
	_, err = f.service.Create(f.ctx, f.owner, f.world, "", CreateRequest{Kind: KindDocument, Name: "Too deep", ParentID: &parent.ID})
	assertProblem(t, err, http.StatusUnprocessableEntity, "validation_error")
	_, err = f.service.Move(f.ctx, f.owner, f.world, newer.ID, versionTag(newer.Version), MoveRequest{ParentID: &parent.ID})
	assertProblem(t, err, http.StatusUnprocessableEntity, "validation_error")
}

func TestArchiveRestoreRetainIDsAndIndependentArchiveBoundaries(t *testing.T) {
	f := newFixture()
	root := f.create(t, f.world, KindFolder, "Folder", nil, nil)
	doc := f.create(t, f.world, KindDocument, "Document", &root.ID, nil)
	child := f.create(t, f.world, KindDocument, "Child Document", &doc.ID, nil)
	kept := f.create(t, f.world, KindFolder, "Independent archive", &root.ID, nil)

	if _, err := f.service.Archive(f.ctx, f.owner, f.world, kept.ID, versionTag(kept.Version)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Archive(f.ctx, f.owner, f.world, doc.ID, versionTag(doc.Version)); err != nil {
		t.Fatal(err)
	}
	if active := f.get(t, child.ID); active.Status != StatusActive || active.Version != 1 {
		t.Fatalf("document archive changed child = %+v", active)
	}
	tree, _, err := f.service.Tree(f.ctx, f.viewer, f.world, MaxDepth)
	if err != nil || len(tree.Roots) != 1 || len(tree.Roots[0].Children) != 0 {
		t.Fatalf("active tree leaked beneath archived parent: %+v error=%+v", tree, err)
	}
	_, err = f.service.Get(f.ctx, f.viewer, f.world, child.ID)
	assertProblem(t, err, http.StatusNotFound, "document_not_found")

	before := len(f.publisher.events)
	if _, err := f.service.Archive(f.ctx, f.owner, f.world, root.ID, versionTag(root.Version)); err != nil {
		t.Fatal(err)
	}
	root = f.get(t, root.ID)
	archivedChild := f.get(t, child.ID)
	if archivedChild.Status != StatusArchived || archivedChild.ArchiveOperationID == nil ||
		*archivedChild.ArchiveOperationID != *root.ArchiveOperationID {
		t.Fatalf("folder archive operation was not applied to active descendant: %+v", archivedChild)
	}
	if _, err := f.service.Archive(f.ctx, f.owner, f.world, root.ID, versionTag(1)); err != nil {
		t.Fatal(err)
	}
	if len(f.publisher.events) != before+1 {
		t.Fatalf("repeated archive emitted duplicate events: %+v", f.publisher.events)
	}
	if _, err := f.service.Restore(f.ctx, f.owner, f.world, root.ID, versionTag(root.Version), false); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{doc.ID, child.ID, kept.ID} {
		if f.get(t, id).Status != StatusArchived {
			t.Fatalf("independent archived ancestor did not remain a boundary for %s", id)
		}
	}
	_, err = f.service.Restore(f.ctx, f.owner, f.world, child.ID, versionTag(archivedChild.Version), false)
	assertProblem(t, err, http.StatusConflict, "restore_parent_unavailable")
	restored, err := f.service.Restore(f.ctx, f.owner, f.world, child.ID, versionTag(archivedChild.Version), true)
	if err != nil || restored.Node.ID != child.ID || restored.Node.ParentID != nil || restored.Node.Status != StatusActive {
		t.Fatalf("explicit root restore = %+v error=%+v", restored, err)
	}
}

func TestPermissionsProtectDescendantsAndCardParents(t *testing.T) {
	f := newFixture()
	root := f.create(t, f.world, KindFolder, "Protected group", nil, nil)
	locked := f.create(t, f.world, KindDocument, "Private", &root.ID, nil)
	lockedChild := f.create(t, f.world, KindDocument, "Private descendant", &locked.ID, nil)
	visible := f.create(t, f.world, KindDocument, "Visible", &root.ID, nil)
	f.service.permissions = testPermissions(func(_ accounts.Principal, node Node) (Permission, error) {
		if node.ID == locked.ID {
			return Permission{}, nil
		}
		return Permission{Read: true, Write: true, Archive: true}, nil
	})
	tree, _, err := f.service.Tree(f.ctx, f.owner, f.world, MaxDepth)
	if err != nil || len(tree.Roots) != 1 || len(tree.Roots[0].Children) != 1 || tree.Roots[0].Children[0].ID != visible.ID {
		t.Fatalf("protected tree = %+v error=%+v", tree, err)
	}
	_, err = f.service.Get(f.ctx, f.owner, f.world, lockedChild.ID)
	assertProblem(t, err, http.StatusNotFound, "document_not_found")
	_, err = f.service.Get(f.ctx, f.outsider, f.world, visible.ID)
	assertProblem(t, err, http.StatusNotFound, "world_not_found")
	_, err = f.service.Create(f.ctx, f.viewer, f.world, "", CreateRequest{Kind: KindDocument, Name: "Denied"})
	assertProblem(t, err, http.StatusForbidden, "forbidden")
	_, _, err = f.service.List(f.ctx, f.viewer, f.world, ListFilter{Limit: 10, IncludeArchived: true})
	assertProblem(t, err, http.StatusForbidden, "forbidden")
	before := len(f.repo.commits)
	_, err = f.service.Archive(f.ctx, f.owner, f.world, root.ID, versionTag(root.Version))
	assertProblem(t, err, http.StatusForbidden, "forbidden")
	_, err = f.service.Move(f.ctx, f.owner, f.world, root.ID, versionTag(root.Version), MoveRequest{Position: new(int)})
	assertProblem(t, err, http.StatusForbidden, "forbidden")
	if len(f.repo.commits) != before {
		t.Fatal("protected descendants allowed a partial mutation")
	}
	for _, pair := range []struct {
		id   string
		want bool
	}{{root.ID, false}, {lockedChild.ID, false}, {visible.ID, true}} {
		allowed, err := f.service.CanWriteDocument(f.ctx, f.owner, f.world, pair.id)
		if err != nil || allowed != pair.want {
			t.Fatalf("Card destination %s permission = %v error=%v", pair.id, allowed, err)
		}
	}
	f.service.permissions = testPermissions(func(_ accounts.Principal, node Node) (Permission, error) {
		if node.ID == locked.ID {
			return Permission{}, errors.New("document permissions down")
		}
		return Permission{Read: true, Write: true, Archive: true}, nil
	})
	_, err = f.service.Archive(f.ctx, f.owner, f.world, root.ID, versionTag(root.Version))
	assertProblem(t, err, http.StatusServiceUnavailable, "service_unavailable")
}

func TestResolveContentDocumentAuthorizationAndLifecycle(t *testing.T) {
	f := newFixture()
	folder := f.create(t, f.world, KindFolder, "Folder", nil, nil)
	document := f.create(t, f.world, KindDocument, "Document", &folder.ID, nil)
	foreign := f.create(t, f.other, KindDocument, "Foreign", nil, nil)

	resolved, err := f.service.ResolveContentDocument(f.ctx, f.owner, f.world, document.ID)
	if err != nil || resolved.ID != document.ID || resolved.WorldID != f.world ||
		!resolved.Active || !resolved.Read || !resolved.Write {
		t.Fatalf("owner resolve = %+v error=%+v", resolved, err)
	}
	viewerResolved, err := f.service.ResolveContentDocument(f.ctx, f.viewer, f.world, document.ID)
	if err != nil || !viewerResolved.Active || !viewerResolved.Read || viewerResolved.Write {
		t.Fatalf("viewer resolve = %+v error=%+v", viewerResolved, err)
	}
	_, err = f.service.ResolveContentDocument(f.ctx, f.owner, f.world, folder.ID)
	assertProblem(t, err, http.StatusNotFound, "document_not_found")
	_, err = f.service.ResolveContentDocument(f.ctx, f.owner, f.world, foreign.ID)
	assertProblem(t, err, http.StatusNotFound, "document_not_found")
	_, err = f.service.ResolveContentDocument(f.ctx, f.owner, f.world, "not-a-uuid")
	assertProblem(t, err, http.StatusBadRequest, "invalid_document_id")

	if _, err := f.service.Archive(f.ctx, f.owner, f.world, document.ID, versionTag(document.Version)); err != nil {
		t.Fatalf("archive document: %+v", err)
	}
	archived, err := f.service.ResolveContentDocument(f.ctx, f.owner, f.world, document.ID)
	if err != nil || archived.Active || !archived.Read || !archived.Write || archived.Status != StatusArchived {
		t.Fatalf("archived owner resolve = %+v error=%+v", archived, err)
	}
	_, err = f.service.ResolveContentDocument(f.ctx, f.viewer, f.world, document.ID)
	assertProblem(t, err, http.StatusNotFound, "document_not_found")
	_, err = f.service.ResolveContentDocument(f.ctx, f.outsider, f.world, document.ID)
	assertProblem(t, err, http.StatusNotFound, "world_not_found")
}

type testAuth struct{ actor accounts.Principal }

func (a testAuth) Authenticate(_ context.Context, _ string) (accounts.Principal, error) {
	return a.actor, nil
}

func TestHTTPStrictRequestsHeadersAndCreateReplay(t *testing.T) {
	f := newFixture()
	mux := http.NewServeMux()
	NewHandler(f.service, testAuth{actor: f.owner}, nil).Register(mux)
	base := "/api/v1/worlds/" + f.world + "/documents"
	key := newID()
	send := func(method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer test")
		request.Header.Set("Idempotency-Key", key)
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, request)
		return result
	}
	invalid := send(http.MethodPost, base, `{"kind":"folder","name":"", "position":null}`)
	if invalid.Code != http.StatusUnprocessableEntity || !strings.Contains(invalid.Body.String(), `"fieldErrors":{"position":[`) {
		t.Fatalf("invalid request response = %d %s", invalid.Code, invalid.Body.String())
	}
	first := send(http.MethodPost, base, `{"kind":"folder","name":"First"}`)
	second := send(http.MethodPost, base, `{"kind":"folder","name":"Different retry data"}`)
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated || first.Body.String() != second.Body.String() ||
		first.Header().Get("Location") != second.Header().Get("Location") || first.Header().Get("ETag") != `"1"` ||
		first.Header().Get("X-Rossete-Can-Create-Document-Children") != "true" || len(f.publisher.events) != 1 {
		t.Fatalf("create and retry = %d %s [%v] / %d %s [%v]", first.Code, first.Body.String(), first.Header(),
			second.Code, second.Body.String(), second.Header())
	}
	patch := send(http.MethodPatch, first.Header().Get("Location"), `{"kind":"document"}`)
	if patch.Code != http.StatusBadRequest {
		t.Fatalf("immutable PATCH = %d %s", patch.Code, patch.Body.String())
	}
}
