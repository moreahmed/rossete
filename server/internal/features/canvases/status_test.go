package canvases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/worlds"
)

const (
	statusWorldID  = "40000000-0000-4000-8000-000000000001"
	statusOwnerID  = "40000000-0000-4000-8000-000000000002"
	statusAdminID  = "40000000-0000-4000-8000-000000000003"
	statusEditorID = "40000000-0000-4000-8000-000000000004"
	statusViewerID = "40000000-0000-4000-8000-000000000005"
	statusCanvasID = "40000000-0000-4000-8000-000000000006"
)

func TestListStatusAuthorizationAndRepositoryFilter(t *testing.T) {
	repo := &statusRepository{canvas: statusCanvas(), archived: true}
	service := NewService(repo, statusWorldAccess(), nil, nil)

	viewer := statusPrincipal(statusViewerID)
	if _, api := service.List(t.Context(), viewer, statusWorldID, "archived", "", "", 50); api == nil || api.Status != http.StatusForbidden {
		t.Fatalf("viewer archived list error = %#v; want 403", api)
	}
	if repo.listCalls != 0 {
		t.Fatalf("repository called for unauthorized archived listing %d times", repo.listCalls)
	}
	if _, api := service.List(t.Context(), statusPrincipal(statusEditorID), statusWorldID, "archived", "", "", 50); api == nil || api.Status != http.StatusForbidden {
		t.Fatalf("editor archived list error = %#v; want restore-level 403", api)
	}

	admin := statusPrincipal(statusAdminID)
	page, api := service.List(t.Context(), admin, statusWorldID, "archived", "", "", 50)
	if api != nil {
		t.Fatalf("admin archived list error = %#v", api)
	}
	if !repo.lastArchived || len(page.Items) != 1 {
		t.Fatalf("archived filter=%v items=%d; want true and one item", repo.lastArchived, len(page.Items))
	}

	activeRepo := &statusRepository{canvas: statusCanvas()}
	activeService := NewService(activeRepo, statusWorldAccess(), nil, nil)
	if _, api := activeService.List(t.Context(), viewer, statusWorldID, "active", "", "", 50); api != nil {
		t.Fatalf("viewer active list error = %#v", api)
	}
	if activeRepo.lastArchived {
		t.Fatal("active status was not passed to repository")
	}
}

func TestGetArchivedMetadataHidesItFromNonRestoreCallers(t *testing.T) {
	repo := &statusRepository{canvas: statusCanvas(), archived: true}
	service := NewService(repo, statusWorldAccess(), nil, nil)

	viewerCanvas, api := service.Get(t.Context(), statusPrincipal(statusViewerID), statusWorldID, statusCanvasID)
	if api == nil || api.Status != http.StatusNotFound || viewerCanvas.Name != "" {
		t.Fatalf("viewer archived metadata = %#v, %#v; want non-disclosing 404", viewerCanvas, api)
	}
	editorCanvas, api := service.Get(t.Context(), statusPrincipal(statusEditorID), statusWorldID, statusCanvasID)
	if api == nil || api.Status != http.StatusNotFound || editorCanvas.Name != "" {
		t.Fatalf("editor archived metadata = %#v, %#v; want non-disclosing 404", editorCanvas, api)
	}
	adminCanvas, api := service.Get(t.Context(), statusPrincipal(statusAdminID), statusWorldID, statusCanvasID)
	if api != nil || adminCanvas.ID != statusCanvasID || adminCanvas.MetadataVersion != 4 {
		t.Fatalf("admin archived metadata = %#v, %#v; want metadata and current version", adminCanvas, api)
	}
}

func TestCanvasListHandlerDefaultsStatusAndRejectsInvalidStatus(t *testing.T) {
	repo := &statusRepository{canvas: statusCanvas()}
	service := NewService(repo, statusWorldAccess(), nil, nil)
	handler := NewHandler(service, statusAuthenticator{actor: statusPrincipal(statusViewerID)})
	mux := http.NewServeMux()
	handler.Register(mux)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/worlds/"+statusWorldID+"/canvases", nil)
	request.Header.Set("Authorization", "Bearer test")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || repo.lastArchived {
		t.Fatalf("default status response=%d archived=%v; want 200 and active filter", response.Code, repo.lastArchived)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/worlds/"+statusWorldID+"/canvases?status=deleted", nil)
	request.Header.Set("Authorization", "Bearer test")
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid status response=%d; want 400", response.Code)
	}
}

func TestArchivedMetadataHandlerReturnsRestoreETag(t *testing.T) {
	repo := &statusRepository{canvas: statusCanvas(), archived: true}
	service := NewService(repo, statusWorldAccess(), nil, nil)
	handler := NewHandler(service, statusAuthenticator{actor: statusPrincipal(statusAdminID)})
	mux := http.NewServeMux()
	handler.Register(mux)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/worlds/"+statusWorldID+"/canvases/"+statusCanvasID, nil)
	request.Header.Set("Authorization", "Bearer test")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("ETag") != `"metadata-4"` {
		t.Fatalf("archived GET status=%d ETag=%q; want 200 and metadata-4", response.Code, response.Header().Get("ETag"))
	}
	var canvas Canvas
	if err := json.Unmarshal(response.Body.Bytes(), &canvas); err != nil || canvas.ID != statusCanvasID {
		t.Fatalf("archived GET body=%s err=%v", response.Body.String(), err)
	}

	handler = NewHandler(service, statusAuthenticator{actor: statusPrincipal(statusViewerID)})
	mux = http.NewServeMux()
	handler.Register(mux)
	request = httptest.NewRequest(http.MethodGet, "/api/v1/worlds/"+statusWorldID+"/canvases/"+statusCanvasID, nil)
	request.Header.Set("Authorization", "Bearer test")
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "Secret") {
		t.Fatalf("unauthorized archived GET status=%d body=%q; want non-disclosing 404", response.Code, response.Body.String())
	}
}

type statusAuthenticator struct {
	actor accounts.Principal
}

func (a statusAuthenticator) Authenticate(context.Context, string) (accounts.Principal, error) {
	return a.actor, nil
}

func statusPrincipal(id string) accounts.Principal {
	return accounts.Principal{AccountID: id, Status: accounts.StatusActive}
}

func statusWorldAccess() authWorldStore {
	return authWorldStore{
		world: worlds.World{ID: statusWorldID, OwnerAccountID: statusOwnerID, Status: worlds.StatusActive},
		memberships: map[string]worlds.Membership{
			statusAdminID:  {WorldID: statusWorldID, AccountID: statusAdminID, RoleID: worlds.RoleAdmin, Status: worlds.MembershipActive},
			statusEditorID: {WorldID: statusWorldID, AccountID: statusEditorID, RoleID: worlds.RoleEditor, Status: worlds.MembershipActive},
			statusViewerID: {WorldID: statusWorldID, AccountID: statusViewerID, RoleID: worlds.RoleViewer, Status: worlds.MembershipActive},
		},
	}
}

func statusCanvas() Canvas {
	return Canvas{
		ID: statusCanvasID, WorldID: statusWorldID, Name: "Secret canvas", CreatedBy: statusOwnerID,
		UpdatedBy: statusOwnerID, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), MetadataVersion: 4, SceneVersion: 2,
	}
}

type statusRepository struct {
	canvas       Canvas
	archived     bool
	lastArchived bool
	listCalls    int
}

func (r *statusRepository) list(_ context.Context, _ string, archived bool, _ string, _ time.Time, _ string, _ bool, _ int) ([]Canvas, error) {
	r.listCalls++
	r.lastArchived = archived
	return []Canvas{r.canvas}, nil
}

func (r *statusRepository) get(_ context.Context, _, _ string, archived bool) (Canvas, error) {
	if archived != r.archived {
		return Canvas{}, sql.ErrNoRows
	}
	return r.canvas, nil
}

func (r *statusRepository) getAny(context.Context, string, string) (Canvas, bool, error) {
	return r.canvas, r.archived, nil
}

func (*statusRepository) getScene(context.Context, string, string) (Scene, error) {
	return Scene{}, errors.New("not implemented")
}

func (*statusRepository) create(context.Context, Canvas, Scene, string, string, string, string) (Canvas, error) {
	return Canvas{}, errors.New("not implemented")
}

func (*statusRepository) updateMetadata(context.Context, string, string, int, string, *string, string, string, time.Time) (Canvas, error) {
	return Canvas{}, errors.New("not implemented")
}

func (*statusRepository) lifecycle(context.Context, string, string, int, string, string, string, bool, time.Time) (Canvas, error) {
	return Canvas{}, errors.New("not implemented")
}

func (*statusRepository) replaceScene(context.Context, string, string, int, Scene, string, string, time.Time, func(*sql.Tx) *APIError) (Scene, error) {
	return Scene{}, errors.New("not implemented")
}
