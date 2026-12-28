package worlds

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/cards/catalogseed"
)

func TestWorldCreateCatalogHookFailureLeavesNoPartialWorld(t *testing.T) {
	repo := NewMemoryRepository()
	events := &RecordingPublisher{}
	service := NewService(repo, events)
	fixedWorldID := "99999999-9999-4999-8999-999999999999"
	fixedAuditID := "99999999-9999-4999-8999-000000000002"
	ids := []string{fixedWorldID, fixedAuditID}
	nextID := 0
	service.newID = func() string {
		value := ids[nextID]
		nextID++
		return value
	}
	clock := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	hookErr := errors.New("catalog seed failed")
	hookCalls := 0
	repo.SetCatalogSeedHook(func(worldID string, catalog catalogseed.Catalog, actorID, correlationID string, occurredAt time.Time) error {
		hookCalls++
		if worldID != fixedWorldID || catalog.WorldID != fixedWorldID || len(catalog.Types) != 8 {
			t.Errorf("hook received world=%q catalogWorld=%q types=%d", worldID, catalog.WorldID, len(catalog.Types))
		}
		if actorID != ownerID || occurredAt != clock {
			t.Errorf("hook received actor=%q occurredAt=%v", actorID, occurredAt)
		}
		return hookErr
	})

	_, svcErr := service.Create(context.Background(), accounts.Principal{
		AccountID: ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
	}, CreateRequest{Name: "Broken World"})
	if svcErr == nil || svcErr.Status != http.StatusServiceUnavailable {
		t.Fatalf("create world error = %+v, want 503", svcErr)
	}
	if hookCalls != 1 {
		t.Fatalf("catalog hook calls = %d, want 1", hookCalls)
	}
	if _, err := repo.Get(context.Background(), fixedWorldID); !errors.Is(err, ErrWorldNotFound) {
		t.Fatalf("failed world create persisted world: err=%v", err)
	}
	if _, err := repo.GetMembership(context.Background(), fixedWorldID, ownerID); !errors.Is(err, ErrMembershipNotFound) {
		t.Fatalf("failed world create persisted membership: err=%v", err)
	}
	if _, ok := repo.CatalogSeed(fixedWorldID); ok {
		t.Fatalf("failed world create persisted catalog")
	}
	if len(repo.AuditEntries()) != 0 {
		t.Fatalf("failed world create wrote audits: %+v", repo.AuditEntries())
	}
	if len(events.Events) != 0 {
		t.Fatalf("failed world create published events: %+v", events.Events)
	}
}

func TestWorldCreateStoresStarterCatalog(t *testing.T) {
	repo := NewMemoryRepository()
	events := &RecordingPublisher{}
	service := NewService(repo, events)
	fixedWorldID := "99999999-9999-4999-8999-999999999998"
	fixedAuditID := "99999999-9999-4999-8999-000000000003"
	ids := []string{fixedWorldID, fixedAuditID}
	nextID := 0
	service.newID = func() string {
		value := ids[nextID]
		nextID++
		return value
	}
	repo.SetCatalogSeedHook(func(worldID string, catalog catalogseed.Catalog, actorID, correlationID string, occurredAt time.Time) error {
		return nil
	})

	world, svcErr := service.Create(context.Background(), accounts.Principal{
		AccountID: ownerID, PlatformRole: accounts.RoleUser, Status: accounts.StatusActive,
	}, CreateRequest{Name: "Catalog World"})
	if svcErr != nil {
		t.Fatalf("create world: %+v", svcErr)
	}
	catalog, ok := repo.CatalogSeed(world.ID)
	if !ok || catalog.WorldID != world.ID || len(catalog.Types) != 8 {
		t.Fatalf("stored catalog = %+v ok=%v", catalog, ok)
	}
	if len(events.Events) != 1 || events.Events[0].Type != EventWorldCreated || events.Events[0].WorldID != world.ID {
		t.Fatalf("unexpected world events: %+v", events.Events)
	}
}
