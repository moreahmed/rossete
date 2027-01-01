package relationtrees

import (
	"context"
	"encoding/json"
	"rossete/internal/features/accounts"
	"strings"
	"time"
)

func (s *Service) UpdateTree(ctx context.Context, a accounts.Principal, w, id, match string, name *string, description **string, remove bool) (Tree, *APIError) {
	action := "update"
	if remove {
		action = "delete"
	}
	if e := s.authorize(ctx, a, w, action); e != nil {
		return Tree{}, e
	}
	tx, e := s.repo.DB.BeginTx(ctx, nil)
	if e != nil {
		return Tree{}, dbError(e)
	}
	defer tx.Rollback()
	t, e := getTree(ctx, tx, w, id, true)
	if e != nil {
		return Tree{}, dbError(e)
	}
	if api := checkMatch(match, t.Version); api != nil {
		return Tree{}, api
	}
	if name != nil {
		v := strings.TrimSpace(*name)
		if !bounded(v, 1, 200) {
			return Tree{}, invalid("name", "Enter a name of 1 to 200 characters.")
		}
		t.Name = v
	}
	if description != nil {
		if !optionalText(*description, 10000) {
			return Tree{}, invalid("description", "Description is invalid.")
		}
		t.Description = *description
	}
	t.Version++
	t.UpdatedAt = time.Now().UTC()
	if remove {
		t.DeletedAt = &t.UpdatedAt
	}
	_, e = tx.ExecContext(ctx, "UPDATE relation_trees SET name=$3,description=$4,updated_at=$5,deleted_at=$6,version=$7,updated_by=$8 WHERE world_id=$1 AND id=$2", w, id, t.Name, t.Description, t.UpdatedAt, t.DeletedAt, t.Version, a.AccountID)
	if e != nil {
		return Tree{}, dbError(e)
	}
	verb := "relation_tree.updated"
	if remove {
		verb = "relation_tree.deleted"
	}
	if e = audit(ctx, tx, w, id, a.AccountID, "relation_tree", verb); e != nil {
		return Tree{}, dbError(e)
	}
	if e = tx.Commit(); e != nil {
		return Tree{}, dbError(e)
	}
	return t, nil
}
func (s *Service) UpdateVariant(ctx context.Context, a accounts.Principal, w, t, id, match string, name *string, description **string, position *int, remove bool) (Variant, *APIError) {
	action := "update"
	if remove {
		action = "delete"
	}
	if api := s.authorize(ctx, a, w, action); api != nil {
		return Variant{}, api
	}
	tx, e := s.repo.DB.BeginTx(ctx, nil)
	if e != nil {
		return Variant{}, dbError(e)
	}
	defer tx.Rollback()
	if remove {
		if _, e = getTree(ctx, tx, w, t, true); e != nil {
			return Variant{}, dbError(e)
		}
	} else if e = lockActiveTree(ctx, tx, w, t); e != nil {
		return Variant{}, dbError(e)
	}
	v, e := getVariant(ctx, tx, w, t, id, true)
	if e != nil {
		return Variant{}, dbError(e)
	}
	if api := checkMatch(match, v.MetadataVersion); api != nil {
		return Variant{}, api
	}
	if remove {
		var count int
		e = tx.QueryRowContext(ctx, "SELECT count(*) FROM relation_tree_variants WHERE tree_id=$1 AND deleted_at IS NULL", t).Scan(&count)
		if e != nil {
			return Variant{}, dbError(e)
		}
		if count <= 1 {
			return Variant{}, problem(409, "last_variant", "A tree must retain one active variant.")
		}
	}
	if name != nil {
		n := strings.TrimSpace(*name)
		if !bounded(n, 1, 120) {
			return Variant{}, invalid("name", "Enter a name of 1 to 120 characters.")
		}
		v.Name = n
	}
	if description != nil {
		if !optionalText(*description, 2000) {
			return Variant{}, invalid("description", "Description is invalid.")
		}
		v.Description = *description
	}
	if position != nil {
		if *position < 0 {
			return Variant{}, invalid("position", "Position cannot be negative.")
		}
		v.Position = *position
	}
	v.MetadataVersion++
	v.UpdatedAt = time.Now().UTC()
	if remove {
		v.DeletedAt = &v.UpdatedAt
	}
	_, e = tx.ExecContext(ctx, "UPDATE relation_tree_variants SET name=$4,description=$5,position=$6,metadata_version=$7,updated_at=$8,deleted_at=$9,updated_by=$10 WHERE world_id=$1 AND tree_id=$2 AND id=$3", w, t, id, v.Name, v.Description, v.Position, v.MetadataVersion, v.UpdatedAt, v.DeletedAt, a.AccountID)
	if e != nil {
		return Variant{}, dbError(e)
	}
	verb := "relation_tree_variant.updated"
	if remove {
		verb = "relation_tree_variant.deleted"
	}
	if e = audit(ctx, tx, w, id, a.AccountID, "relation_tree_variant", verb); e != nil {
		return Variant{}, dbError(e)
	}
	if e = tx.Commit(); e != nil {
		return Variant{}, dbError(e)
	}
	return v, nil
}
func (s *Service) ReplaceGraph(ctx context.Context, a accounts.Principal, w, t, id, match string, g Graph) (Graph, int, *APIError) {
	if api := s.authorize(ctx, a, w, "update"); api != nil {
		return Graph{}, 0, api
	}
	for i := range g.Nodes {
		g.Nodes[i].ID = strings.ToLower(g.Nodes[i].ID)
		if g.Nodes[i].CardID != nil {
			*g.Nodes[i].CardID = strings.ToLower(*g.Nodes[i].CardID)
		}
		if g.Nodes[i].ImageMediaID != nil {
			*g.Nodes[i].ImageMediaID = strings.ToLower(*g.Nodes[i].ImageMediaID)
		}
	}
	for i := range g.Edges {
		g.Edges[i].ID = strings.ToLower(g.Edges[i].ID)
		g.Edges[i].SourceNodeID = strings.ToLower(g.Edges[i].SourceNodeID)
		g.Edges[i].TargetNodeID = strings.ToLower(g.Edges[i].TargetNodeID)
		if g.Edges[i].RelationshipID != nil {
			*g.Edges[i].RelationshipID = strings.ToLower(*g.Edges[i].RelationshipID)
		}
	}
	for i := range g.Annotations {
		g.Annotations[i].ID = strings.ToLower(g.Annotations[i].ID)
	}
	if api := validateGraph(g); api != nil {
		return Graph{}, 0, api
	}
	tx, e := s.repo.DB.BeginTx(ctx, nil)
	if e != nil {
		return Graph{}, 0, dbError(e)
	}
	defer tx.Rollback()
	if e = lockActiveTree(ctx, tx, w, t); e != nil {
		return Graph{}, 0, dbError(e)
	}
	v, e := getVariant(ctx, tx, w, t, id, true)
	if e != nil {
		return Graph{}, 0, dbError(e)
	}
	if api := checkMatch(match, v.GraphVersion); api != nil {
		return Graph{}, 0, api
	}
	old, e := getGraph(ctx, tx, id)
	if e != nil {
		return Graph{}, 0, dbError(e)
	}
	oldIDs := map[string]bool{}
	oldNodes := map[string]Node{}
	oldEdges := map[string]Edge{}
	for _, n := range old.Nodes {
		oldIDs[n.ID] = true
		oldNodes[n.ID] = n
	}
	for _, n := range old.Edges {
		oldIDs[n.ID] = true
		oldEdges[n.ID] = n
	}
	for _, n := range old.Annotations {
		oldIDs[n.ID] = true
	}
	seen := map[string]bool{}
	mapping := map[string]string{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.ID == "" {
			n.ID = uuid()
		} else if _, known := oldNodes[n.ID]; !known {
			temp := n.ID
			n.ID = uuid()
			mapping[temp] = n.ID
		}
		if seen[n.ID] {
			return Graph{}, 0, invalid("nodes", "Node ID is duplicated.")
		}
		seen[n.ID] = true
	}
	for i := range g.Edges {
		edge := &g.Edges[i]
		if edge.BendPoints == nil {
			edge.BendPoints = []Point{}
		}
		if mapped := mapping[edge.SourceNodeID]; mapped != "" {
			edge.SourceNodeID = mapped
		}
		if mapped := mapping[edge.TargetNodeID]; mapped != "" {
			edge.TargetNodeID = mapped
		}
		if edge.ID == "" || oldEdges[edge.ID].ID == "" {
			edge.ID = uuid()
		}
	}
	for i := range g.Annotations {
		ann := &g.Annotations[i]
		if ann.ID == "" || !oldIDs[ann.ID] {
			ann.ID = uuid()
		}
	}
	if api := validateGraph(g); api != nil {
		return Graph{}, 0, api
	}
	// Validate canonical references without allowing a diagram write to change them.
	for _, n := range g.Nodes {
		prior := oldNodes[n.ID]
		if n.CardID != nil && !sameID(n.CardID, prior.CardID) {
			if api := lockReference(ctx, tx, w, *n.CardID, "card"); api != nil {
				return Graph{}, 0, api
			}
			if s.cards == nil {
				return Graph{}, 0, unavailable()
			}
			_, api := s.cards.AuthorizeRelationshipCard(ctx, a, w, *n.CardID, true)
			if api != nil {
				if api.Status >= 500 {
					return Graph{}, 0, unavailable()
				}
				return Graph{}, 0, missing()
			}
		}
		if n.ImageMediaID != nil && !sameID(n.ImageMediaID, prior.ImageMediaID) {
			if api := lockReference(ctx, tx, w, *n.ImageMediaID, "media"); api != nil {
				return Graph{}, 0, api
			}
			if s.media == nil {
				return Graph{}, 0, unavailable()
			}
			ok, e := s.media.ResolveContentMedia(ctx, a, w, *n.ImageMediaID)
			if e != nil {
				return Graph{}, 0, unavailable()
			}
			if !ok {
				return Graph{}, 0, missing()
			}
		}
	}
	nodeByID := map[string]Node{}
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}
	for i, edge := range g.Edges {
		if edge.RelationshipID == nil {
			continue
		}
		prior := oldEdges[edge.ID]
		if sameID(edge.RelationshipID, prior.RelationshipID) && edge.SourceNodeID == prior.SourceNodeID && edge.TargetNodeID == prior.TargetNodeID {
			continue
		}
		source := nodeByID[edge.SourceNodeID].CardID
		target := nodeByID[edge.TargetNodeID].CardID
		if source == nil || target == nil {
			return Graph{}, 0, invalid("edges["+itoa(i)+"].relationshipId", "Both endpoints must reference Cards.")
		}
		if s.relationships == nil {
			return Graph{}, 0, unavailable()
		}
		if api := lockReference(ctx, tx, w, *edge.RelationshipID, "relationship"); api != nil {
			return Graph{}, 0, api
		}
		rel, api := s.relationships.Get(ctx, a, w, *edge.RelationshipID)
		if api != nil {
			if api.Status >= 500 {
				return Graph{}, 0, unavailable()
			}
			return Graph{}, 0, missing()
		}
		if !((rel.SourceCardID == *source && rel.TargetCardID == *target) || (rel.SourceCardID == *target && rel.TargetCardID == *source)) {
			return Graph{}, 0, invalid("edges["+itoa(i)+"].relationshipId", "Relationship endpoints do not match.")
		}
	}
	g.VariantID = id
	b, _ := json.Marshal(g)
	if len(b) > 5<<20 {
		return Graph{}, 0, problem(413, "payload_too_large", "Graph exceeds 5 MiB.")
	}
	_, e = tx.ExecContext(ctx, "UPDATE relation_tree_graphs SET graph=$2,updated_at=now() WHERE variant_id=$1", id, b)
	if e != nil {
		return Graph{}, 0, dbError(e)
	}
	_, e = tx.ExecContext(ctx, "UPDATE relation_tree_variants SET graph_version=graph_version+1,updated_at=now(),updated_by=$2 WHERE id=$1", id, a.AccountID)
	if e != nil {
		return Graph{}, 0, dbError(e)
	}
	if e = audit(ctx, tx, w, id, a.AccountID, "relation_tree_graph", "relation_tree_graph.updated"); e != nil {
		return Graph{}, 0, dbError(e)
	}
	if e = tx.Commit(); e != nil {
		return Graph{}, 0, dbError(e)
	}
	return g, v.GraphVersion + 1, nil
}
func sameID(a, b *string) bool { return a != nil && b != nil && *a == *b }
