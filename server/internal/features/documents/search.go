package documents

import (
	"context"
	"slices"

	"rossete/internal/features/accounts"
)

// SearchScope resolves the entire authorized active candidate set before the
// search repository ranks, counts or paginates content. It uses the same
// hierarchy and effective permission resolver as canonical document reads.
func (s *Service) SearchScope(ctx context.Context, actor accounts.Principal, worldID string) ([]Node, *ServiceError) {
	h, err := s.read(ctx, actor, worldID)
	if err != nil {
		return nil, err
	}
	result := make([]Node, 0, len(h.nodes))
	for id, node := range h.nodes {
		if !h.usable(id) {
			continue
		}
		permission, err := h.permission(ctx, id)
		if err != nil {
			return nil, err
		}
		if permission.Read {
			result = append(result, node)
		}
	}
	slices.SortFunc(result, func(a, b Node) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return result, nil
}
