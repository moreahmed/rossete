package worlds

import (
	"context"
	"strings"
	"sync"
)

// World role names from the SRS. Membership lifecycle and role management
// remain owned by ROS-040/ROS-041; this feature reads roles but does not
// mutate membership except for initial ownership on World creation.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleEditor = "editor"
	RoleViewer = "viewer"
)

const (
	MembershipInvited = "invited"
	MembershipActive  = "active"
	MembershipRemoved = "removed"
)

// Membership is a World membership reference independent from the account
// aggregate. Roles are represented by their SRS role names.
type Membership struct {
	WorldID   string
	AccountID string
	RoleID    string
	Status    string
}

// AccessStore is an optional persistent source of World visibility data used
// by Checker. Repositories implement it so the account feature can validate
// X-World-ID contexts against persisted Worlds and memberships.
type AccessStore interface {
	WorldExists(ctx context.Context, worldID string) (bool, error)
	CanAccessWorld(ctx context.Context, actorID, worldID string) (bool, error)
}

// Checker validates World visibility for an actor using in-memory reference
// data and, when configured, a persistent AccessStore.
type Checker struct {
	mu          sync.RWMutex
	worlds      map[string]struct{}
	memberships map[string]map[string]struct{}
	store       AccessStore
}

func NewChecker() *Checker {
	return &Checker{
		worlds:      make(map[string]struct{}),
		memberships: make(map[string]map[string]struct{}),
	}
}

// SetStore configures a persistent access source consulted in addition to
// in-memory seed data.
func (c *Checker) SetStore(store AccessStore) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store = store
}

func (c *Checker) AddWorld(worldID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.worlds[strings.ToLower(worldID)] = struct{}{}
}

func (c *Checker) AddMember(worldID, accountID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	worldID = strings.ToLower(worldID)
	if _, ok := c.memberships[worldID]; !ok {
		c.memberships[worldID] = make(map[string]struct{})
	}
	c.memberships[worldID][strings.ToLower(accountID)] = struct{}{}
}

// WorldExists reports whether the World is known to the platform.
func (c *Checker) WorldExists(ctx context.Context, worldID string) (bool, error) {
	c.mu.RLock()
	_, ok := c.worlds[strings.ToLower(worldID)]
	store := c.store
	c.mu.RUnlock()
	if ok {
		return true, nil
	}
	if store != nil {
		return store.WorldExists(ctx, worldID)
	}
	return false, nil
}

// CanAccessWorld reports whether the World exists and the actor has access.
func (c *Checker) CanAccessWorld(ctx context.Context, actorID, worldID string) (bool, error) {
	c.mu.RLock()
	worldKey := strings.ToLower(worldID)
	_, worldKnown := c.worlds[worldKey]
	members := c.memberships[worldKey]
	isMember := false
	if members != nil {
		_, isMember = members[strings.ToLower(actorID)]
	}
	store := c.store
	c.mu.RUnlock()

	if worldKnown && isMember {
		return true, nil
	}
	if store != nil {
		return store.CanAccessWorld(ctx, actorID, worldID)
	}
	return false, nil
}
