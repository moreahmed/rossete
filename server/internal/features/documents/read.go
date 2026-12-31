package documents

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"rossete/internal/features/accounts"
)

const treeNodeLimit = 5000

func (s *Service) Tree(ctx context.Context, actor accounts.Principal, worldID string, maxDepth int) (Tree, Capabilities, *ServiceError) {
	if maxDepth < 1 || maxDepth > MaxDepth {
		return Tree{}, Capabilities{}, badQuery("maxDepth", "Maximum depth must be between 1 and 20.")
	}
	h, err := s.read(ctx, actor, worldID)
	if err != nil {
		return Tree{}, Capabilities{}, err
	}
	tree := Tree{}
	nodes := 0
	var branch func(string, int) ([]TreeNode, *ServiceError)
	branch = func(parent string, level int) ([]TreeNode, *ServiceError) {
		result := make([]TreeNode, 0)
		for _, id := range h.sortedChildren(parent) {
			node := h.nodes[id]
			if node.Status != StatusActive {
				continue
			}
			permission, err := h.permission(ctx, id)
			if err != nil {
				return nil, err
			}
			if !permission.Read {
				continue
			}
			if level > maxDepth || nodes >= treeNodeLimit {
				tree.Truncated = true
				break
			}
			nodes++
			children, err := branch(id, level+1)
			if err != nil {
				return nil, err
			}
			result = append(result, TreeNode{
				ID: id, WorldID: node.WorldID, Kind: node.Kind, Name: node.Name, ParentID: node.ParentID,
				Position: node.Position, Status: node.Status, Children: children,
			})
		}
		return result, nil
	}
	tree.Roots, err = branch("", 1)
	return tree, h.world.capabilities(), err
}

type listCursor struct {
	Parent   string `json:"parent"`
	Position int    `json:"position"`
	ID       string `json:"id"`
}

func cursorFor(node Node) listCursor {
	return listCursor{Parent: parentKey(node.ParentID), Position: node.Position, ID: node.ID}
}

func compareCursor(a, b listCursor) int {
	if a.Parent != b.Parent {
		return strings.Compare(a.Parent, b.Parent)
	}
	if a.Position != b.Position {
		return a.Position - b.Position
	}
	return strings.Compare(a.ID, b.ID)
}

func (s *Service) List(ctx context.Context, actor accounts.Principal, worldID string, filter ListFilter) (Page, Capabilities, *ServiceError) {
	var cursor listCursor
	if filter.Cursor != "" {
		if len(filter.Cursor) > 256 {
			return Page{}, Capabilities{}, badQuery("cursor", "The page cursor is invalid.")
		}
		raw, err := base64.RawURLEncoding.DecodeString(filter.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || !validUUID(cursor.ID) ||
			(cursor.Parent != "" && !validUUID(cursor.Parent)) || cursor.Position < 0 || cursor.Position > maxPosition {
			return Page{}, Capabilities{}, badQuery("cursor", "The page cursor is invalid.")
		}
	}
	if filter.Limit < 1 || filter.Limit > MaxLimit {
		return Page{}, Capabilities{}, badQuery("limit", "Page size must be between 1 and 100.")
	}
	if utf8.RuneCountInString(filter.Query) > 200 {
		return Page{}, Capabilities{}, badQuery("query", "Search must be at most 200 characters.")
	}
	if filter.Kind != "" && filter.Kind != KindDocument && filter.Kind != KindFolder {
		return Page{}, Capabilities{}, badQuery("kind", "Kind must be document or folder.")
	}
	if filter.ParentID != nil {
		parent := normalizeID(*filter.ParentID)
		if !validUUID(parent) {
			return Page{}, Capabilities{}, badQuery("parentId", "Parent ID must be a valid UUID or null.")
		}
		filter.ParentID = &parent
	}
	h, err := s.read(ctx, actor, worldID)
	if err != nil {
		return Page{}, Capabilities{}, err
	}
	if filter.IncludeArchived && !h.world.write {
		return Page{}, Capabilities{}, forbidden()
	}
	parent := parentKey(filter.ParentID)
	if filter.FilterParent && parent != "" {
		if _, _, err := h.readable(ctx, parent); err != nil {
			return Page{}, Capabilities{}, err
		}
	}
	candidates := make([]Node, 0)
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	for _, node := range h.nodes {
		if filter.FilterParent && parent != parentKey(node.ParentID) ||
			!filter.IncludeArchived && !h.usable(node.ID) ||
			filter.Kind != "" && filter.Kind != node.Kind ||
			query != "" && !strings.Contains(strings.ToLower(node.Name), query) ||
			filter.Cursor != "" && compareCursor(cursorFor(node), cursor) <= 0 {
			continue
		}
		candidates = append(candidates, node)
	}
	slices.SortFunc(candidates, func(a, b Node) int {
		return compareCursor(cursorFor(a), cursorFor(b))
	})
	page := Page{Items: make([]Node, 0, min(filter.Limit, len(candidates)))}
	for _, node := range candidates {
		permission, err := h.permission(ctx, node.ID)
		if err != nil {
			return Page{}, Capabilities{}, err
		}
		if !permission.Read {
			continue
		}
		if len(page.Items) == filter.Limit {
			raw, marshalErr := json.Marshal(cursorFor(page.Items[len(page.Items)-1]))
			if marshalErr != nil {
				return Page{}, Capabilities{}, unavailable(marshalErr)
			}
			next := base64.RawURLEncoding.EncodeToString(raw)
			page.NextCursor = &next
			break
		}
		page.Items = append(page.Items, node)
	}
	return page, h.world.capabilities(), nil
}

func badQuery(field, message string) *ServiceError {
	return fieldError(http.StatusBadRequest, "invalid_query", field, message)
}
