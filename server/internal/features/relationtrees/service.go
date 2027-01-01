package relationtrees

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"rossete/internal/features/accounts"
	"rossete/internal/features/cards"
	"rossete/internal/features/relationships"
	"rossete/internal/features/worlds"
	"strings"
	"time"
	"unicode/utf8"
)

type WorldAccess interface {
	Get(context.Context, string) (worlds.World, error)
	GetMembership(context.Context, string, string) (worlds.Membership, error)
}
type CardAccess interface {
	AuthorizeRelationshipCard(context.Context, accounts.Principal, string, string, bool) (cards.Card, *cards.ServiceError)
}
type RelationshipAccess interface {
	Get(context.Context, accounts.Principal, string, string) (relationships.Relationship, *relationships.APIError)
}
type MediaAccess interface {
	ResolveContentMedia(context.Context, accounts.Principal, string, string) (bool, error)
}
type Service struct {
	repo          *Repository
	worlds        WorldAccess
	cards         CardAccess
	relationships RelationshipAccess
	media         MediaAccess
}

func NewService(r *Repository, w WorldAccess, c CardAccess, rel RelationshipAccess, m MediaAccess) *Service {
	return &Service{r, w, c, rel, m}
}
func (s *Service) authorize(ctx context.Context, a accounts.Principal, w, action string) *APIError {
	if a.AccountID == "" || (a.Status != "" && a.Status != accounts.StatusActive) {
		return problem(401, "unauthorized", "An active account is required.")
	}
	if !validID(w) {
		return problem(400, "invalid_id", "World ID must be a UUID.")
	}
	world, e := s.worlds.Get(ctx, w)
	if errors.Is(e, worlds.ErrWorldNotFound) || world.Status != worlds.StatusActive && e == nil {
		return missing()
	}
	if e != nil {
		return unavailable()
	}
	member, e := s.worlds.GetMembership(ctx, w, a.AccountID)
	if e != nil && !errors.Is(e, worlds.ErrMembershipNotFound) {
		return unavailable()
	}
	owner := world.OwnerAccountID == a.AccountID || a.PlatformRole == accounts.RoleSuperAdmin
	if !owner && (e != nil || member.Status != worlds.MembershipActive) {
		return missing()
	}
	if action == "read" || owner {
		return nil
	}
	if action == "delete" && member.RoleID != worlds.RoleAdmin && member.RoleID != worlds.RoleOwner {
		return problem(403, "forbidden", "You cannot delete Relation Trees.")
	}
	if member.RoleID != worlds.RoleAdmin && member.RoleID != worlds.RoleOwner && member.RoleID != worlds.RoleEditor {
		return problem(403, "forbidden", "You cannot edit Relation Trees.")
	}
	return nil
}
func (s *Service) List(ctx context.Context, a accounts.Principal, w, cursor, q string, limit int) (any, *APIError) {
	if e := s.authorize(ctx, a, w, "read"); e != nil {
		return nil, e
	}
	q = strings.TrimSpace(q)
	if limit < 1 || limit > 100 || len(cursor) > 2048 || utf8.RuneCountInString(q) > 200 {
		return nil, problem(400, "invalid_query", "Limit or cursor is invalid.")
	}
	after := ""
	if cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(cursor)
		var c struct {
			ID    string `json:"id"`
			Query string `json:"q"`
		}
		if e != nil || json.Unmarshal(b, &c) != nil || !validID(c.ID) || c.Query != q {
			return nil, problem(400, "invalid_cursor", "Cursor is invalid.")
		}
		after = c.ID
	}
	rows, e := s.repo.DB.QueryContext(ctx, "SELECT "+treeColumns+" FROM relation_trees WHERE world_id=$1 AND deleted_at IS NULL AND (NULLIF($2,'') IS NULL OR id>NULLIF($2,'')::uuid) AND ($3='' OR strpos(lower(name),lower($3))>0) ORDER BY id LIMIT $4", w, after, q, limit+1)
	if e != nil {
		return nil, dbError(e)
	}
	defer rows.Close()
	items := []Tree{}
	for rows.Next() {
		t, e := scanTree(rows)
		if e != nil {
			return nil, dbError(e)
		}
		items = append(items, t)
	}
	if e = rows.Err(); e != nil {
		return nil, dbError(e)
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		b, _ := json.Marshal(struct {
			ID    string `json:"id"`
			Query string `json:"q"`
		}{items[len(items)-1].ID, q})
		v := base64.RawURLEncoding.EncodeToString(b)
		next = &v
	}
	return struct {
		Items      []Tree  `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}{items, next}, nil
}
func (s *Service) ReadTree(ctx context.Context, a accounts.Principal, w, id string) (TreeDetail, *APIError) {
	if e := s.authorize(ctx, a, w, "read"); e != nil {
		return TreeDetail{}, e
	}
	if !validID(id) {
		return TreeDetail{}, problem(400, "invalid_id", "Tree ID must be a UUID.")
	}
	t, e := getTree(ctx, s.repo.DB, w, id, false)
	if e != nil {
		return TreeDetail{}, dbError(e)
	}
	v, e := variants(ctx, s.repo.DB, w, id)
	if e != nil {
		return TreeDetail{}, dbError(e)
	}
	return TreeDetail{t, v}, nil
}
func (s *Service) ReadVariant(ctx context.Context, a accounts.Principal, w, t, id string) (Variant, *APIError) {
	if e := s.authorize(ctx, a, w, "read"); e != nil {
		return Variant{}, e
	}
	if !validID(t) || !validID(id) {
		return Variant{}, problem(400, "invalid_id", "Resource ID must be a UUID.")
	}
	v, e := getVariant(ctx, s.repo.DB, w, t, id, false)
	if e != nil {
		return Variant{}, dbError(e)
	}
	return v, nil
}
func (s *Service) ReadGraph(ctx context.Context, a accounts.Principal, w, t, id string) (Graph, int, *APIError) {
	v, e := s.ReadVariant(ctx, a, w, t, id)
	if e != nil {
		return Graph{}, 0, e
	}
	g, err := getGraph(ctx, s.repo.DB, id)
	if err != nil {
		return Graph{}, 0, dbError(err)
	}
	// Preserve references while withholding protected presentation overrides.
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.CardID != nil && s.cards == nil {
			return Graph{}, 0, unavailable()
		}
		if n.CardID != nil {
			_, err := s.cards.AuthorizeRelationshipCard(ctx, a, w, *n.CardID, false)
			if err != nil {
				if err.Status >= 500 {
					return Graph{}, 0, unavailable()
				}
				n.Label = nil
				n.Description = nil
				n.ImageMediaID = nil
			}
		}
	}
	return g, v.GraphVersion, nil
}
func (s *Service) CreateTree(ctx context.Context, a accounts.Principal, w, name string, description *string, initial, key string) (TreeDetail, *APIError) {
	if e := s.authorize(ctx, a, w, "create"); e != nil {
		return TreeDetail{}, e
	}
	name = strings.TrimSpace(name)
	initial = strings.TrimSpace(initial)
	if !bounded(name, 1, 200) {
		return TreeDetail{}, invalid("name", "Enter a name of 1 to 200 characters.")
	}
	if !bounded(initial, 1, 120) {
		return TreeDetail{}, invalid("initialVariantName", "Enter a variant name of 1 to 120 characters.")
	}
	if !optionalText(description, 10000) {
		return TreeDetail{}, invalid("description", "Description is too long or contains markup.")
	}
	tx, e := s.repo.DB.BeginTx(ctx, nil)
	if e != nil {
		return TreeDetail{}, dbError(e)
	}
	defer tx.Rollback()
	request := struct {
		Name        string
		Description *string
		Initial     string
	}{name, description, initial}
	if saved, replay, api := reserveKey(ctx, tx, w, a.AccountID, key, "tree", request); api != nil {
		return TreeDetail{}, api
	} else if replay {
		var out TreeDetail
		if json.Unmarshal(saved, &out) != nil {
			return TreeDetail{}, unavailable()
		}
		return out, nil
	}
	now := time.Now().UTC()
	t := Tree{ID: uuid(), WorldID: w, Name: name, Description: description, CreatedAt: now, UpdatedAt: now, Version: 1}
	v := Variant{ID: uuid(), TreeID: t.ID, WorldID: w, Name: initial, Position: 0, GraphVersion: 1, MetadataVersion: 1, CreatedAt: now, UpdatedAt: now}
	_, e = tx.ExecContext(ctx, "INSERT INTO relation_trees(id,world_id,name,description,created_by,updated_by,created_at,updated_at,version) VALUES($1,$2,$3,$4,$5,$5,$6,$6,1)", t.ID, w, name, description, a.AccountID, now)
	if e != nil {
		return TreeDetail{}, dbError(e)
	}
	if e = insertVariant(ctx, tx, v, a.AccountID, emptyGraph(v.ID)); e != nil {
		return TreeDetail{}, dbError(e)
	}
	if e = audit(ctx, tx, w, t.ID, a.AccountID, "relation_tree", "relation_tree.created"); e != nil {
		return TreeDetail{}, dbError(e)
	}
	out := TreeDetail{t, []Variant{v}}
	if e = finishKey(ctx, tx, w, a.AccountID, key, out); e != nil {
		return TreeDetail{}, dbError(e)
	}
	if e = tx.Commit(); e != nil {
		return TreeDetail{}, dbError(e)
	}
	return out, nil
}
func insertVariant(ctx context.Context, tx *sql.Tx, v Variant, actor string, g Graph) error {
	_, e := tx.ExecContext(ctx, "INSERT INTO relation_tree_variants(id,tree_id,world_id,name,description,position,graph_version,metadata_version,created_by,updated_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,1,1,$7,$7,$8,$8)", v.ID, v.TreeID, v.WorldID, v.Name, v.Description, v.Position, actor, v.CreatedAt)
	if e != nil {
		return e
	}
	b, _ := json.Marshal(g)
	_, e = tx.ExecContext(ctx, "INSERT INTO relation_tree_graphs(variant_id,graph) VALUES($1,$2)", v.ID, b)
	return e
}
func (s *Service) CreateVariant(ctx context.Context, a accounts.Principal, w, t, name string, description *string, position *int, duplicate *string, key string) (Variant, *APIError) {
	if e := s.authorize(ctx, a, w, "create"); e != nil {
		return Variant{}, e
	}
	name = strings.TrimSpace(name)
	if !bounded(name, 1, 120) {
		return Variant{}, invalid("name", "Enter a name of 1 to 120 characters.")
	}
	if !optionalText(description, 2000) {
		return Variant{}, invalid("description", "Description is invalid.")
	}
	if position != nil && *position < 0 {
		return Variant{}, invalid("position", "Position cannot be negative.")
	}
	tx, e := s.repo.DB.BeginTx(ctx, nil)
	if e != nil {
		return Variant{}, dbError(e)
	}
	defer tx.Rollback()
	request := struct {
		Tree        string
		Name        string
		Description *string
		Position    *int
		Duplicate   *string
	}{t, name, description, position, duplicate}
	if saved, replay, api := reserveKey(ctx, tx, w, a.AccountID, key, "variant", request); api != nil {
		return Variant{}, api
	} else if replay {
		var out Variant
		if json.Unmarshal(saved, &out) != nil {
			return Variant{}, unavailable()
		}
		return out, nil
	}
	if _, e = getTree(ctx, tx, w, t, true); e != nil {
		return Variant{}, dbError(e)
	}
	g := emptyGraph("")
	if duplicate != nil {
		if !validID(*duplicate) {
			return Variant{}, invalid("duplicateVariantId", "Choose a variant in this tree.")
		}
		if _, e = getVariant(ctx, tx, w, t, *duplicate, false); e != nil {
			return Variant{}, dbError(e)
		}
		g, e = getGraph(ctx, tx, *duplicate)
		if e != nil {
			return Variant{}, dbError(e)
		}
		remapAll(&g)
	}
	var p int
	if position == nil {
		e = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(position)+1,0) FROM relation_tree_variants WHERE tree_id=$1 AND deleted_at IS NULL", t).Scan(&p)
		if e != nil {
			return Variant{}, dbError(e)
		}
	} else {
		p = *position
	}
	now := time.Now().UTC()
	v := Variant{ID: uuid(), TreeID: t, WorldID: w, Name: name, Description: description, Position: p, GraphVersion: 1, MetadataVersion: 1, CreatedAt: now, UpdatedAt: now}
	g.VariantID = v.ID
	if e = insertVariant(ctx, tx, v, a.AccountID, g); e != nil {
		return Variant{}, dbError(e)
	}
	if e = audit(ctx, tx, w, v.ID, a.AccountID, "relation_tree_variant", "relation_tree_variant.created"); e != nil {
		return Variant{}, dbError(e)
	}
	if e = finishKey(ctx, tx, w, a.AccountID, key, v); e != nil {
		return Variant{}, dbError(e)
	}
	if e = tx.Commit(); e != nil {
		return Variant{}, dbError(e)
	}
	return v, nil
}
func remapAll(g *Graph) {
	m := map[string]string{}
	for i := range g.Nodes {
		old := g.Nodes[i].ID
		g.Nodes[i].ID = uuid()
		m[old] = g.Nodes[i].ID
	}
	for i := range g.Edges {
		g.Edges[i].ID = uuid()
		g.Edges[i].SourceNodeID = m[g.Edges[i].SourceNodeID]
		g.Edges[i].TargetNodeID = m[g.Edges[i].TargetNodeID]
	}
	for i := range g.Annotations {
		g.Annotations[i].ID = uuid()
	}
}
func checkMatch(match string, version int) *APIError {
	if match == "" {
		return problem(428, "precondition_required", "If-Match is required.")
	}
	if match != etag(version) {
		return problem(412, "precondition_failed", "This resource has changed. Reload before saving.")
	}
	return nil
}
func uuid() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmtUUID(b)
}
func fmtUUID(b [16]byte) string {
	const h = "0123456789abcdef"
	out := make([]byte, 36)
	j := 0
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out[j] = '-'
			j++
		}
		out[j] = h[v>>4]
		out[j+1] = h[v&15]
		j += 2
	}
	return string(out)
}
