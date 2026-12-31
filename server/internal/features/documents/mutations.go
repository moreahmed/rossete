package documents

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rossete/internal/features/accounts"
)

const maxPosition = math.MaxInt32

type nodeChange struct {
	before Node
	after  Node
	action string
	fields []string
}

type mutation struct {
	nodeID      string
	operationID *string
	changes     []nodeChange
}

type editor struct {
	*hierarchy
	now         time.Time
	operationID *string
	changes     []nodeChange
	changed     map[string]int
}

func (e *editor) save(node Node, action string, fields ...string) {
	current := e.nodes[node.ID]
	if current.Version == 0 || parentKey(current.ParentID) != parentKey(node.ParentID) {
		if current.Version != 0 {
			parent := parentKey(current.ParentID)
			e.children[parent] = slices.DeleteFunc(e.children[parent], func(id string) bool { return id == node.ID })
		}
		parent := parentKey(node.ParentID)
		e.children[parent] = append(e.children[parent], node.ID)
	}
	if index, exists := e.changed[node.ID]; exists {
		change := &e.changes[index]
		node.Version = change.before.Version + 1
		node.UpdatedBy, node.UpdatedAt = e.actor.AccountID, e.now
		change.after = node
		for _, field := range fields {
			if !slices.Contains(change.fields, field) {
				change.fields = append(change.fields, field)
			}
		}
	} else {
		node.Version = current.Version + 1
		node.UpdatedBy, node.UpdatedAt = e.actor.AccountID, e.now
		e.changed[node.ID] = len(e.changes)
		e.changes = append(e.changes, nodeChange{before: current, after: node, action: action, fields: fields})
	}
	e.nodes[node.ID] = node
}

func (e *editor) siblings(parent, except string) []string {
	ids := e.sortedChildren(parent)
	return slices.DeleteFunc(ids, func(id string) bool {
		return id == except || e.nodes[id].Status != StatusActive
	})
}

func (e *editor) normalize(parent string) {
	for position, id := range e.siblings(parent, "") {
		node := e.nodes[id]
		if node.Position != position {
			node.Position = position
			e.save(node, "document.reordered", "position")
		}
	}
}

func (e *editor) place(node Node, position int, action string, fields ...string) {
	current := e.nodes[node.ID]
	siblings := e.siblings(parentKey(node.ParentID), node.ID)
	position = min(position, len(siblings))
	node.Position = position
	if current.Position != position {
		fields = append(fields, "position")
	}
	if len(fields) != 0 {
		e.save(node, action, fields...)
	}
	siblings = slices.Insert(siblings, position, node.ID)
	for index, id := range siblings {
		if id == node.ID {
			continue
		}
		sibling := e.nodes[id]
		if sibling.Position != index {
			sibling.Position = index
			e.save(sibling, "document.reordered", "position")
		}
	}
}

func (h *hierarchy) uniqueName(parent, name, except string) *ServiceError {
	for _, id := range h.children[parent] {
		node := h.nodes[id]
		if id != except && node.Status == StatusActive && strings.EqualFold(node.Name, name) {
			return siblingNameConflict()
		}
	}
	return nil
}

func siblingNameConflict() *ServiceError {
	return fieldError(http.StatusConflict, "document_name_conflict", "name", "An active sibling already has this name.")
}

func (h *hierarchy) writableParent(ctx context.Context, id string) *ServiceError {
	if id == "" {
		if !h.world.write {
			return forbidden()
		}
		return nil
	}
	if !h.usable(id) {
		return missingDocument()
	}
	_, permission, err := h.readable(ctx, id)
	if err != nil {
		return err
	}
	if !permission.Write {
		return forbidden()
	}
	return nil
}

func (h *hierarchy) checkArchive(ctx context.Context, node Node) *ServiceError {
	p, err := h.permission(ctx, node.ID)
	if err != nil {
		return err
	}
	if !p.Archive {
		return forbidden()
	}
	if node.Kind == KindFolder {
		return h.descendants(node.ID, 1, func(child Node, _ int) *ServiceError {
			if child.Status != StatusActive {
				return nil
			}
			permission, err := h.permission(ctx, child.ID)
			if err != nil {
				return err
			}
			if !permission.Archive {
				return forbidden()
			}
			return nil
		})
	}
	return nil
}

func (h *hierarchy) restoreSet(node Node) []Node {
	result := []Node{node}
	if node.Kind != KindFolder || node.ArchiveOperationID == nil {
		return result
	}
	var visit func(string)
	visit = func(parent string) {
		for _, id := range h.sortedChildren(parent) {
			child := h.nodes[id]
			if child.Status == StatusArchived {
				if parentKey(child.ArchiveOperationID) != *node.ArchiveOperationID {
					continue // An independently archived ancestor remains a boundary.
				}
				result = append(result, child)
			}
			visit(id)
		}
	}
	visit(node.ID)
	return result
}

func (h *hierarchy) checkRestore(ctx context.Context, node Node) *ServiceError {
	for _, candidate := range h.restoreSet(node) {
		p, err := h.permission(ctx, candidate.ID)
		if err != nil {
			return err
		}
		if !p.Archive {
			return forbidden()
		}
	}
	return nil
}

func (s *Service) mutate(
	ctx context.Context, actor accounts.Principal, worldID, key string,
	apply func(*editor, string) (string, *ServiceError),
) (NodeResult, *ServiceError) {
	world, err := s.authorize(ctx, actor, worldID)
	if err != nil {
		return NodeResult{}, err
	}
	actor.AccountID = normalizeID(actor.AccountID)
	var result NodeResult
	var action string
	dbErr := s.repo.Mutate(ctx, world.id, actor.AccountID, key, func(nodes []Node, replayID string) (mutation, error) {
		h := newHierarchy(world, actor, s.permissions, nodes)
		e := &editor{
			hierarchy: h, now: s.now().UTC().Truncate(time.Microsecond), changed: make(map[string]int),
		}
		id, err := apply(e, replayID)
		if err != nil {
			return mutation{}, err
		}
		clear(h.permissions)
		result, err = h.result(ctx, h.nodes[id])
		if err != nil {
			return mutation{}, err
		}
		if index, changed := e.changed[id]; changed {
			action = e.changes[index].action
		}
		return mutation{nodeID: id, operationID: e.operationID, changes: e.changes}, nil
	})
	if dbErr != nil {
		var serviceErr *ServiceError
		switch {
		case errors.As(dbErr, &serviceErr):
			return NodeResult{}, serviceErr
		case errors.Is(dbErr, errWorldNotActive):
			return NodeResult{}, missingWorld()
		case errors.Is(dbErr, errSiblingName):
			return NodeResult{}, siblingNameConflict()
		default:
			return NodeResult{}, unavailable(dbErr)
		}
	}
	if action != "" && s.events != nil {
		s.events.Publish(ctx, Event{
			WorldID: world.id, NodeID: result.Node.ID, ActorID: actor.AccountID, Action: action, Version: result.Node.Version,
		})
	}
	return result, nil
}

func (s *Service) Create(ctx context.Context, actor accounts.Principal, worldID, key string, req CreateRequest) (NodeResult, *ServiceError) {
	key = normalizeID(key)
	if key != "" && !validUUID(key) {
		return NodeResult{}, problem(http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key must be a valid UUID.")
	}
	if req.Kind != KindDocument && req.Kind != KindFolder {
		return NodeResult{}, invalid("kind", "Kind must be document or folder.")
	}
	name, err := validName(req.Name)
	if err != nil {
		return NodeResult{}, err
	}
	parent, err := validParent(req.ParentID)
	if err != nil {
		return NodeResult{}, err
	}
	position, err := validPosition(req.Position, maxPosition)
	if err != nil {
		return NodeResult{}, err
	}
	return s.mutate(ctx, actor, worldID, key, func(e *editor, replayID string) (string, *ServiceError) {
		if !e.world.write {
			return "", forbidden()
		}
		if replayID != "" {
			_, _, replayErr := e.readable(ctx, replayID)
			return replayID, replayErr
		}
		parentID := parentKey(parent)
		if err := e.writableParent(ctx, parentID); err != nil {
			return "", err
		}
		if e.depth(parentID) >= MaxDepth {
			return "", invalid("parentId", "The hierarchy cannot exceed 20 levels.")
		}
		if err := e.uniqueName(parentID, name, ""); err != nil {
			return "", err
		}
		node := Node{
			ID: newID(), WorldID: e.world.id, Kind: req.Kind, Name: name, ParentID: parent,
			Status: StatusActive, CreatedBy: e.actor.AccountID, CreatedAt: e.now,
		}
		e.place(node, position, "document.created", "kind", "name", "parentId", "position", "status")
		return node.ID, nil
	})
}

type changePermission int

const (
	changeWrite changePermission = iota
	changeArchive
	changeRestore
)

func (s *Service) change(
	ctx context.Context, actor accounts.Principal, worldID, id, ifMatch string,
	required changePermission, apply func(*editor, Node) *ServiceError,
) (NodeResult, *ServiceError) {
	id = normalizeID(id)
	if !validUUID(id) {
		return NodeResult{}, problem(http.StatusBadRequest, "invalid_document_id", "Document ID must be a valid UUID.")
	}
	version, err := matchVersion(ifMatch)
	if err != nil {
		return NodeResult{}, err
	}
	return s.mutate(ctx, actor, worldID, "", func(e *editor, _ string) (string, *ServiceError) {
		node, p, err := e.readable(ctx, id)
		if err != nil {
			return "", err
		}
		if (required == changeWrite && !p.Write) || (required != changeWrite && !p.Archive) {
			return "", forbidden()
		}
		if required == changeArchive && node.Status == StatusArchived {
			return id, nil
		}
		if version != node.Version {
			err := problem(http.StatusPreconditionFailed, "precondition_failed",
				"This document changed since it was last loaded. Reload it before retrying.")
			err.CurrentVersion = node.Version
			return "", err
		}
		if err := apply(e, node); err != nil {
			return "", err
		}
		return id, nil
	})
}

func (s *Service) Update(ctx context.Context, actor accounts.Principal, worldID, id, match string, req UpdateRequest) (NodeResult, *ServiceError) {
	if req.Name == nil && req.Position == nil {
		return NodeResult{}, invalid("request", "At least one of name or position is required.")
	}
	return s.change(ctx, actor, worldID, id, match, changeWrite, func(e *editor, node Node) *ServiceError {
		if !e.usable(node.ID) {
			return inactiveNode()
		}
		fields := make([]string, 0, 2)
		if req.Name != nil {
			name, err := validName(*req.Name)
			if err != nil {
				return err
			}
			if err := e.uniqueName(parentKey(node.ParentID), name, node.ID); err != nil {
				return err
			}
			if node.Name != name {
				node.Name = name
				fields = append(fields, "name")
			}
		}
		position, err := validPosition(req.Position, node.Position)
		if err != nil {
			return err
		}
		e.place(node, position, "document.updated", fields...)
		return nil
	})
}

func (s *Service) Move(ctx context.Context, actor accounts.Principal, worldID, id, match string, req MoveRequest) (NodeResult, *ServiceError) {
	parent, err := validParent(req.ParentID)
	if err != nil {
		return NodeResult{}, err
	}
	position, err := validPosition(req.Position, maxPosition)
	if err != nil {
		return NodeResult{}, err
	}
	return s.change(ctx, actor, worldID, id, match, changeWrite, func(e *editor, node Node) *ServiceError {
		if !e.usable(node.ID) {
			return inactiveNode()
		}
		target := parentKey(parent)
		if err := e.writableParent(ctx, target); err != nil {
			return err
		}
		for ancestor := target; ancestor != ""; ancestor = parentKey(e.nodes[ancestor].ParentID) {
			if ancestor == node.ID {
				return invalid("parentId", "A node cannot be moved under itself or one of its descendants.")
			}
		}
		depth := e.depth(target) + 1
		if depth > MaxDepth {
			return invalid("parentId", "The hierarchy cannot exceed 20 levels.")
		}
		if err := e.descendants(node.ID, 1, func(child Node, distance int) *ServiceError {
			if depth+distance > MaxDepth {
				return invalid("parentId", "The moved subtree would exceed 20 levels.")
			}
			p, err := e.permission(ctx, child.ID)
			if err != nil {
				return err
			}
			if !p.Write {
				return forbidden()
			}
			return nil
		}); err != nil {
			return err
		}
		if err := e.uniqueName(target, node.Name, node.ID); err != nil {
			return err
		}
		original := parentKey(node.ParentID)
		if original == target {
			e.place(node, position, "document.moved")
			return nil
		}
		node.ParentID = parent
		e.place(node, position, "document.moved", "parentId")
		e.normalize(original)
		return nil
	})
}

func (s *Service) Archive(ctx context.Context, actor accounts.Principal, worldID, id, match string) (NodeResult, *ServiceError) {
	return s.change(ctx, actor, worldID, id, match, changeArchive, func(e *editor, node Node) *ServiceError {
		if err := e.checkArchive(ctx, node); err != nil {
			return err
		}
		operationID := newID()
		e.operationID = &operationID
		affectedParents := make(map[string]struct{})
		archive := func(candidate Node) {
			candidate.Status = StatusArchived
			candidate.ArchivedAt = &e.now
			candidate.ArchiveOperationID = e.operationID
			e.save(candidate, "document.archived", "status", "archivedAt", "archiveOperationId")
			affectedParents[parentKey(candidate.ParentID)] = struct{}{}
		}
		archive(node)
		if node.Kind == KindFolder {
			_ = e.descendants(node.ID, 1, func(child Node, _ int) *ServiceError {
				if child.Status == StatusActive {
					archive(child)
				}
				return nil
			})
		}
		for parent := range affectedParents {
			e.normalize(parent)
		}
		return nil
	})
}

func (s *Service) Restore(ctx context.Context, actor accounts.Principal, worldID, id, match string, asRoot bool) (NodeResult, *ServiceError) {
	return s.change(ctx, actor, worldID, id, match, changeRestore, func(e *editor, node Node) *ServiceError {
		if node.Status != StatusArchived {
			return problem(http.StatusConflict, "invalid_document_state", "Only archived nodes can be restored.")
		}
		if err := e.checkRestore(ctx, node); err != nil {
			return err
		}
		target := parentKey(node.ParentID)
		if !e.usable(target) {
			if !asRoot {
				return fieldError(http.StatusConflict, "restore_parent_unavailable", "parentId",
					"The original parent is unavailable. Restore the parent first or restore this node at the World root.")
			}
			target = ""
		}
		if err := e.writableParent(ctx, target); err != nil {
			return err
		}
		e.operationID = node.ArchiveOperationID
		for _, candidate := range e.restoreSet(node) {
			fields := []string{"status", "archivedAt", "archiveOperationId"}
			if candidate.ID == node.ID && parentKey(candidate.ParentID) != target {
				candidate.ParentID = nil
				fields = append(fields, "parentId")
			}
			parent := parentKey(candidate.ParentID)
			if err := e.uniqueName(parent, candidate.Name, candidate.ID); err != nil {
				return err
			}
			candidate.Status = StatusActive
			candidate.ArchivedAt = nil
			candidate.ArchiveOperationID = nil
			e.place(candidate, candidate.Position, "document.restored", fields...)
		}
		return nil
	})
}

func inactiveNode() *ServiceError {
	return problem(http.StatusConflict, "invalid_document_state", "Archive boundaries must be restored before changing this node.")
}

func validName(name string) (string, *ServiceError) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 || strings.ContainsRune(name, 0) {
		return "", invalid("name", "Name must contain between 1 and 200 characters.")
	}
	return name, nil
}

func validParent(parent *string) (*string, *ServiceError) {
	if parent == nil {
		return nil, nil
	}
	id := normalizeID(*parent)
	if !validUUID(id) {
		return nil, fieldError(http.StatusBadRequest, "invalid_parent_id", "parentId", "Parent ID must be a valid UUID or null.")
	}
	return &id, nil
}

func validPosition(position *int, defaultPosition int) (int, *ServiceError) {
	if position == nil {
		return defaultPosition, nil
	}
	if *position < 0 || *position > maxPosition {
		return 0, invalid("position", "Position must be a non-negative integer within the supported range.")
	}
	return *position, nil
}

func matchVersion(header string) (int, *ServiceError) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, problem(http.StatusPreconditionRequired, "precondition_required", "If-Match is required.")
	}
	if len(header) >= 3 && header[0] == '"' && header[len(header)-1] == '"' {
		version, err := strconv.Atoi(header[1 : len(header)-1])
		if err == nil && version > 0 && versionTag(version) == header {
			return version, nil
		}
	}
	return 0, problem(http.StatusBadRequest, "invalid_if_match", "If-Match must contain the strong ETag from the latest document.")
}

func versionTag(version int) string { return strconv.Quote(strconv.Itoa(version)) }
