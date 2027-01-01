package relationtrees

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"rossete/internal/platform/httpx"
	"time"
)

type Repository struct{ DB *sql.DB }

func NewPostgresRepository(db *sql.DB) *Repository { return &Repository{DB: db} }

type scanner interface{ Scan(...any) error }
type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func dbError(err error) *APIError {
	if errors.Is(err, sql.ErrNoRows) {
		return missing()
	}
	var p *pq.Error
	if errors.As(err, &p) {
		if p.Code == "23505" {
			return problem(409, "duplicate_name", "An active resource with this name already exists.")
		}
		if p.Code == "23503" {
			return missing()
		}
	}
	return unavailable()
}

const treeColumns = "id,world_id,name,description,created_at,updated_at,deleted_at,version"
const variantColumns = "id,tree_id,world_id,name,description,position,graph_version,created_at,updated_at,deleted_at,metadata_version"

func scanTree(r scanner) (Tree, error) {
	var t Tree
	e := r.Scan(&t.ID, &t.WorldID, &t.Name, &t.Description, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt, &t.Version)
	return t, e
}
func scanVariant(r scanner) (Variant, error) {
	var v Variant
	e := r.Scan(&v.ID, &v.TreeID, &v.WorldID, &v.Name, &v.Description, &v.Position, &v.GraphVersion, &v.CreatedAt, &v.UpdatedAt, &v.DeletedAt, &v.MetadataVersion)
	return v, e
}
func getTree(ctx context.Context, q queryer, w, id string, lock bool) (Tree, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	return scanTree(q.QueryRowContext(ctx, "SELECT "+treeColumns+" FROM relation_trees WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL"+suffix, w, id))
}
func getVariant(ctx context.Context, q queryer, w, t, id string, lock bool) (Variant, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	return scanVariant(q.QueryRowContext(ctx, "SELECT "+variantColumns+" FROM relation_tree_variants WHERE world_id=$1 AND tree_id=$2 AND id=$3 AND deleted_at IS NULL AND EXISTS (SELECT 1 FROM relation_trees WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL)"+suffix, w, t, id))
}
func lockActiveTree(ctx context.Context, tx *sql.Tx, w, t string) error {
	var id string
	return tx.QueryRowContext(ctx, "SELECT id FROM relation_trees WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL FOR SHARE", w, t).Scan(&id)
}
func variants(ctx context.Context, q queryer, w, t string) ([]Variant, error) {
	rows, e := q.QueryContext(ctx, "SELECT "+variantColumns+" FROM relation_tree_variants WHERE world_id=$1 AND tree_id=$2 AND deleted_at IS NULL ORDER BY position,id", w, t)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Variant{}
	for rows.Next() {
		v, e := scanVariant(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func getGraph(ctx context.Context, q queryer, id string) (Graph, error) {
	var b []byte
	e := q.QueryRowContext(ctx, "SELECT graph FROM relation_tree_graphs WHERE variant_id=$1", id).Scan(&b)
	if e != nil {
		return Graph{}, e
	}
	var g Graph
	e = json.Unmarshal(b, &g)
	g.VariantID = id
	return g, e
}
func audit(ctx context.Context, q queryer, w, id, actor, resource, action string) error {
	_, e := q.ExecContext(ctx, "INSERT INTO audit_events(id,actor_id,world_id,resource_type,resource_id,action,changed_fields,correlation_id,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9)", uuid(), actor, w, resource, id, action, pq.Array([]string{resource}), httpx.CorrelationID(ctx), time.Now().UTC())
	return e
}
func reserveKey(ctx context.Context, tx *sql.Tx, w, actor, key, kind string, request any) ([]byte, bool, *APIError) {
	if key == "" {
		return nil, false, nil
	}
	if !validID(key) {
		return nil, false, problem(400, "invalid_idempotency_key", "Idempotency-Key must be a UUID.")
	}
	b, e := json.Marshal(request)
	if e != nil {
		return nil, false, unavailable()
	}
	result, e := tx.ExecContext(ctx, "INSERT INTO relation_tree_creation_keys(world_id,actor_id,key,kind,request,response) VALUES($1,$2,$3,$4,$5,'{}'::jsonb) ON CONFLICT DO NOTHING", w, actor, key, kind, b)
	if e != nil {
		return nil, false, dbError(e)
	}
	count, e := result.RowsAffected()
	if e != nil {
		return nil, false, dbError(e)
	}
	if count == 1 {
		return nil, false, nil
	}
	var savedKind string
	var savedRequest, savedResponse []byte
	e = tx.QueryRowContext(ctx, "SELECT kind,request,response FROM relation_tree_creation_keys WHERE world_id=$1 AND actor_id=$2 AND key=$3 FOR UPDATE", w, actor, key).Scan(&savedKind, &savedRequest, &savedResponse)
	if e != nil {
		return nil, false, dbError(e)
	}
	var want, got any
	if json.Unmarshal(b, &want) != nil || json.Unmarshal(savedRequest, &got) != nil {
		return nil, false, unavailable()
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if savedKind != kind || string(wantJSON) != string(gotJSON) {
		return nil, false, problem(409, "idempotency_conflict", "This key was used for a different create request.")
	}
	return savedResponse, true, nil
}
func finishKey(ctx context.Context, tx *sql.Tx, w, actor, key string, response any) error {
	if key == "" {
		return nil
	}
	b, e := json.Marshal(response)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "UPDATE relation_tree_creation_keys SET response=$4 WHERE world_id=$1 AND actor_id=$2 AND key=$3", w, actor, key, b)
	return e
}
func lockReference(ctx context.Context, tx *sql.Tx, world, id, kind string) *APIError {
	var query string
	switch kind {
	case "card":
		query = "SELECT 1 FROM cards WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE"
	case "media":
		query = "SELECT 1 FROM media_assets WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE"
	case "relationship":
		query = "SELECT 1 FROM card_relationships WHERE world_id=$1 AND id=$2 AND deleted_at IS NULL FOR SHARE"
	default:
		return unavailable()
	}
	var one int
	if e := tx.QueryRowContext(ctx, query, world, id).Scan(&one); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return missing()
		}
		return dbError(e)
	}
	return nil
}
