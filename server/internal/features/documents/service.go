package documents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/worlds"
)

type WorldStore interface {
	Get(ctx context.Context, id string) (worlds.World, error)
	GetMembership(ctx context.Context, worldID, actorID string) (worlds.Membership, error)
}

// Permission is a document policy's restriction on the baseline World role.
// A policy service returns all three flags true when it has no restriction.
type Permission struct {
	Read, Write, Archive bool
}

// PermissionResolver is the integration point for explicit document policies.
// Restrictions are accumulated along the ancestor path. An error fails closed.
type PermissionResolver interface {
	Permissions(ctx context.Context, actor accounts.Principal, node Node) (Permission, error)
}

type Event struct {
	WorldID string `json:"worldId"`
	NodeID  string `json:"nodeId"`
	ActorID string `json:"actorId"`
	Action  string `json:"action"`
	Version int    `json:"version"`
}

type EventPublisher interface {
	Publish(ctx context.Context, event Event)
}

type Service struct {
	repo        Repository
	worlds      WorldStore
	permissions PermissionResolver
	events      EventPublisher
	now         func() time.Time
}

func NewService(repo Repository, worldStore WorldStore, permissions PermissionResolver, events EventPublisher) *Service {
	return &Service{repo: repo, worlds: worldStore, permissions: permissions, events: events, now: time.Now}
}

type worldAccess struct {
	id    string
	write bool
}

func (a worldAccess) capabilities() Capabilities {
	return Capabilities{CanCreate: a.write, CanViewArchived: a.write}
}

func (s *Service) authorize(ctx context.Context, actor accounts.Principal, worldID string) (worldAccess, *ServiceError) {
	if actor.AccountID == "" || actor.Status != accounts.StatusActive {
		return worldAccess{}, problem(http.StatusUnauthorized, "unauthorized", "Authentication required or account is inactive.")
	}
	worldID = normalizeID(worldID)
	if !validUUID(worldID) {
		return worldAccess{}, problem(http.StatusBadRequest, "invalid_world_id", "World ID must be a valid UUID.")
	}
	world, err := s.worlds.Get(ctx, worldID)
	if errors.Is(err, worlds.ErrWorldNotFound) || (err == nil && world.Status != worlds.StatusActive) {
		return worldAccess{}, missingWorld()
	}
	if err != nil {
		return worldAccess{}, unavailable(err)
	}
	if actor.PlatformRole == accounts.RoleSuperAdmin || normalizeID(world.OwnerAccountID) == normalizeID(actor.AccountID) {
		return worldAccess{id: world.ID, write: true}, nil
	}
	member, err := s.worlds.GetMembership(ctx, world.ID, normalizeID(actor.AccountID))
	if errors.Is(err, worlds.ErrMembershipNotFound) || (err == nil && member.Status != worlds.MembershipActive) {
		return worldAccess{}, missingWorld()
	}
	if err != nil {
		return worldAccess{}, unavailable(err)
	}
	switch member.RoleID {
	case worlds.RoleOwner, worlds.RoleAdmin, worlds.RoleEditor:
		return worldAccess{id: world.ID, write: true}, nil
	case worlds.RoleViewer:
		return worldAccess{id: world.ID}, nil
	default:
		return worldAccess{}, missingWorld()
	}
}

type hierarchy struct {
	world       worldAccess
	actor       accounts.Principal
	resolver    PermissionResolver
	nodes       map[string]Node
	children    map[string][]string
	permissions map[string]Permission
}

func newHierarchy(world worldAccess, actor accounts.Principal, resolver PermissionResolver, nodes []Node) *hierarchy {
	h := &hierarchy{
		world: world, actor: actor, resolver: resolver,
		nodes:    make(map[string]Node, len(nodes)),
		children: make(map[string][]string), permissions: make(map[string]Permission),
	}
	for _, node := range nodes {
		h.nodes[node.ID] = node
		parent := parentKey(node.ParentID)
		h.children[parent] = append(h.children[parent], node.ID)
	}
	return h
}

func (h *hierarchy) sortedChildren(parent string) []string {
	ids := slices.Clone(h.children[parent])
	slices.SortFunc(ids, func(a, b string) int {
		left, right := h.nodes[a], h.nodes[b]
		if left.Position != right.Position {
			return left.Position - right.Position
		}
		return strings.Compare(a, b)
	})
	return ids
}

func (h *hierarchy) permission(ctx context.Context, id string) (Permission, *ServiceError) {
	result := Permission{Read: true, Write: h.world.write, Archive: h.world.write}
	if h.resolver == nil {
		return result, nil
	}
	path := make([]Node, 0, MaxDepth)
	for ancestor := id; ancestor != ""; {
		if cached, ok := h.permissions[ancestor]; ok {
			result = cached
			break
		}
		node, ok := h.nodes[ancestor]
		if !ok || len(path) >= MaxDepth {
			return Permission{}, unavailable(fmt.Errorf("invalid document ancestor path for %s", id))
		}
		path = append(path, node)
		ancestor = parentKey(node.ParentID)
	}
	for i := len(path) - 1; i >= 0; i-- {
		node := path[i]
		if result.Read {
			own, err := h.resolver.Permissions(ctx, h.actor, node)
			if err != nil {
				return Permission{}, unavailable(err)
			}
			result = Permission{
				Read: own.Read, Write: own.Read && own.Write && result.Write,
				Archive: own.Read && own.Archive && result.Archive,
			}
		}
		h.permissions[node.ID] = result
	}
	return result, nil
}

func parentKey(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

func (h *hierarchy) usable(id string) bool {
	for level := 1; id != ""; level++ {
		node, ok := h.nodes[id]
		if !ok || node.Status != StatusActive || level > MaxDepth {
			return false
		}
		id = parentKey(node.ParentID)
	}
	return true
}

func (h *hierarchy) depth(id string) int {
	depth := 0
	for id != "" && depth <= MaxDepth {
		depth++
		id = parentKey(h.nodes[id].ParentID)
	}
	return depth
}

func (h *hierarchy) descendants(id string, depth int, visit func(Node, int) *ServiceError) *ServiceError {
	if depth > MaxDepth && len(h.children[id]) != 0 {
		return unavailable(fmt.Errorf("invalid document subtree for %s", id))
	}
	for _, childID := range h.children[id] {
		child := h.nodes[childID]
		if err := visit(child, depth); err != nil {
			return err
		}
		if err := h.descendants(childID, depth+1, visit); err != nil {
			return err
		}
	}
	return nil
}

func (h *hierarchy) readable(ctx context.Context, id string) (Node, Permission, *ServiceError) {
	node, ok := h.nodes[id]
	if !ok || (!h.world.write && !h.usable(id)) {
		return Node{}, Permission{}, missingDocument()
	}
	permission, err := h.permission(ctx, id)
	if err != nil {
		return Node{}, Permission{}, err
	}
	if !permission.Read {
		return Node{}, Permission{}, missingDocument()
	}
	return node, permission, nil
}

func (h *hierarchy) result(ctx context.Context, node Node) (NodeResult, *ServiceError) {
	p, err := h.permission(ctx, node.ID)
	if err != nil {
		return NodeResult{}, err
	}
	caps := h.world.capabilities()
	usable := h.usable(node.ID)
	caps.CanCreateChild = usable && p.Write && h.depth(node.ID) < MaxDepth
	caps.CanUpdate = usable && p.Write
	if p.Archive && node.Status == StatusActive {
		// Descendant restrictions affect archive even if the descendant itself
		// is omitted from the caller's tree.
		caps.CanArchive = h.checkArchive(ctx, node) == nil
	}
	if p.Archive && node.Status == StatusArchived {
		caps.CanRestore = h.checkRestore(ctx, node) == nil
	}
	return NodeResult{Node: node, Capabilities: caps}, nil
}

func (s *Service) read(ctx context.Context, actor accounts.Principal, worldID string) (*hierarchy, *ServiceError) {
	world, err := s.authorize(ctx, actor, worldID)
	if err != nil {
		return nil, err
	}
	nodes, listErr := s.repo.List(ctx, world.id)
	if listErr != nil {
		return nil, unavailable(listErr)
	}
	return newHierarchy(world, actor, s.permissions, nodes), nil
}

func (s *Service) Get(ctx context.Context, actor accounts.Principal, worldID, id string) (NodeResult, *ServiceError) {
	id = normalizeID(id)
	if !validUUID(id) {
		return NodeResult{}, problem(http.StatusBadRequest, "invalid_document_id", "Document ID must be a valid UUID.")
	}
	h, err := s.read(ctx, actor, worldID)
	if err != nil {
		return NodeResult{}, err
	}
	node, _, err := h.readable(ctx, id)
	if err != nil {
		return NodeResult{}, err
	}
	return h.result(ctx, node)
}

// CanReadDocument checks Card parent visibility using the same effective
// authorizations as the document routes. Folders cannot own Cards.
func (s *Service) CanReadDocument(ctx context.Context, actor accounts.Principal, worldID, id string) (bool, error) {
	return s.canAccessDocument(ctx, actor, worldID, id, false)
}

func (s *Service) CanWriteDocument(ctx context.Context, actor accounts.Principal, worldID, id string) (bool, error) {
	return s.canAccessDocument(ctx, actor, worldID, id, true)
}

func (s *Service) canAccessDocument(ctx context.Context, actor accounts.Principal, worldID, id string, write bool) (bool, error) {
	world, err := s.authorize(ctx, actor, worldID)
	if err != nil {
		if err.Status >= 500 {
			return false, err
		}
		return false, nil
	}
	id = normalizeID(id)
	path, pathErr := s.repo.Ancestors(ctx, world.id, id)
	if pathErr != nil {
		return false, pathErr
	}
	h := newHierarchy(world, actor, s.permissions, path)
	node, permission, err := h.readable(ctx, id)
	if err != nil {
		if err.Status >= 500 {
			return false, err
		}
		return false, nil
	}
	return node.Kind == KindDocument && (!write || (permission.Write && h.usable(node.ID))), nil
}

// ResolveContentDocument resolves the canonical document and its effective
// authorization for content-block routes. Folders are rejected as missing
// documents; archived documents remain readable for writers but report
// Active=false so mutations are rejected.
func (s *Service) ResolveContentDocument(ctx context.Context, actor accounts.Principal, worldID, documentID string) (ContentDocument, *ServiceError) {
	world, err := s.authorize(ctx, actor, worldID)
	if err != nil {
		return ContentDocument{}, err
	}
	documentID = normalizeID(documentID)
	if !validUUID(documentID) {
		return ContentDocument{}, problem(http.StatusBadRequest, "invalid_document_id", "Document ID must be a valid UUID.")
	}
	path, pathErr := s.repo.Ancestors(ctx, world.id, documentID)
	if pathErr != nil {
		return ContentDocument{}, unavailable(pathErr)
	}
	h := newHierarchy(world, actor, s.permissions, path)
	node, permission, svcErr := h.readable(ctx, documentID)
	if svcErr != nil {
		return ContentDocument{}, svcErr
	}
	if node.Kind != KindDocument {
		return ContentDocument{}, missingDocument()
	}
	return ContentDocument{
		ID:      node.ID,
		WorldID: node.WorldID,
		Status:  node.Status,
		Active:  h.usable(node.ID),
		Read:    permission.Read,
		Write:   permission.Write,
	}, nil
}

func normalizeID(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func validUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	decoded, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(decoded) == 16
}

func newID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		panic(fmt.Errorf("generate document identifier: %w", err))
	}
	data[6] = (data[6] & 0x0f) | 0x40
	data[8] = (data[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[:4], data[4:6], data[6:8], data[8:10], data[10:])
}
