package worlds

import (
	"context"
	"strings"
	"sync"
)

// Membership is a World membership reference independent from the account
// aggregate. Roles are intentionally represented as opaque role IDs here;
// ROS-040/ROS-041 own role management.
type Membership struct {
	WorldID   string
	AccountID string
	RoleID    string
	Status    string
}

// Checker validates World visibility for an actor using membership data.
type Checker struct {
	mu          sync.RWMutex
	worlds      map[string]struct{}
	memberships map[string]map[string]struct{}
}

func NewChecker() *Checker {
	return &Checker{
		worlds:      make(map[string]struct{}),
		memberships: make(map[string]map[string]struct{}),
	}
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
func (c *Checker) WorldExists(_ context.Context, worldID string) (bool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.worlds[strings.ToLower(worldID)]
	return ok, nil
}

// CanAccessWorld reports whether the World exists and the actor is a member.
func (c *Checker) CanAccessWorld(_ context.Context, actorID, worldID string) (bool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	worldID = strings.ToLower(worldID)
	if _, ok := c.worlds[worldID]; !ok {
		return false, nil
	}
	members, ok := c.memberships[worldID]
	if !ok {
		return false, nil
	}
	_, isMember := members[strings.ToLower(actorID)]
	return isMember, nil
}
