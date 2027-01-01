package relationships

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"rossete/internal/features/cards"
	"time"
)

var errNotFound = errors.New("relationship not found")

type cursor struct {
	WorldID   string    `json:"w"`
	CardID    string    `json:"c"`
	Direction string    `json:"d"`
	Type      string    `json:"t"`
	UpdatedAt time.Time `json:"u"`
	ID        string    `json:"i"`
}
type transaction interface {
	Get(context.Context, string, string) (Relationship, error)
	LockCard(context.Context, string, string) (int, error)
	Replay(context.Context, string, string, string, []byte) (*Relationship, error)
	Save(context.Context, Relationship, bool, string, string) error
	Remember(context.Context, string, string, string, []byte, Relationship) error
}
type Repository interface {
	Get(context.Context, string, string) (Relationship, error)
	List(context.Context, string, string, ListRequest, *cursor) ([]Relationship, error)
	Transact(context.Context, func(transaction) error) error
}
type PostgresRepository struct{ db *sql.DB }

func NewPostgresRepository(db *sql.DB) *PostgresRepository { return &PostgresRepository{db: db} }

const columns = `id,world_id,source_card_id,target_card_id,type,direction,description,created_by,updated_by,created_at,updated_at,deleted_at,version`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (Relationship, error) {
	var r Relationship
	err := row.Scan(&r.ID, &r.WorldID, &r.SourceCardID, &r.TargetCardID, &r.Type, &r.Direction, &r.Description, &r.CreatedBy, &r.UpdatedBy, &r.CreatedAt, &r.UpdatedAt, &r.DeletedAt, &r.Version)
	if errors.Is(err, sql.ErrNoRows) {
		err = errNotFound
	}
	return r, err
}
func (r *PostgresRepository) Get(ctx context.Context, w, id string) (Relationship, error) {
	return scan(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM card_relationships WHERE world_id=$1 AND id=$2`, w, id))
}
func (r *PostgresRepository) List(ctx context.Context, w, c string, in ListRequest, after *cursor) ([]Relationship, error) {
	var at any
	var id any
	if after != nil {
		at = after.UpdatedAt
		id = after.ID
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+columns+` FROM card_relationships WHERE world_id=$1 AND (source_card_id=$2 OR target_card_id=$2) AND deleted_at IS NULL AND ($3='' OR direction=$3) AND ($4='' OR type=$4) AND ($5::timestamptz IS NULL OR updated_at<$5 OR (updated_at=$5 AND id>$6::uuid)) ORDER BY updated_at DESC,id ASC LIMIT $7`, w, c, in.Direction, in.Type, at, id, in.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Relationship{}
	for rows.Next() {
		r, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type postgresTx struct{ tx *sql.Tx }

func (r *PostgresRepository) Transact(ctx context.Context, fn func(transaction) error) error {
	// A waiting idempotency-key advisory lock may have acquired its snapshot
	// before the first writer committed. Retry with a fresh transaction so the
	// next attempt sees the stored response. Unique conflicts can surface before
	// PostgreSQL reports serialization failure; retry those as well, bounded so
	// actual duplicate relationships still return their normal 409 response.
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = r.transactOnce(ctx, fn)
		var pg *pq.Error
		if !errors.As(err, &pg) || (pg.Code != "40001" && pg.Code != "40P01" && pg.Code != "23505") || ctx.Err() != nil {
			return err
		}
	}
	return err
}

func (r *PostgresRepository) transactOnce(ctx context.Context, fn func(transaction) error) error {
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = fn(&postgresTx{tx}); e != nil {
		return e
	}
	return tx.Commit()
}
func (t *postgresTx) Get(ctx context.Context, w, id string) (Relationship, error) {
	return scan(t.tx.QueryRowContext(ctx, `SELECT `+columns+` FROM card_relationships WHERE world_id=$1 AND id=$2 FOR UPDATE`, w, id))
}
func (t *postgresTx) LockCard(ctx context.Context, w, id string) (int, error) {
	var version int
	e := t.tx.QueryRowContext(ctx, `SELECT version FROM cards WHERE world_id=$1 AND id=$2 AND status='active' FOR SHARE`, w, id).Scan(&version)
	if errors.Is(e, sql.ErrNoRows) {
		e = errNotFound
	}
	return version, e
}
func (t *postgresTx) Replay(ctx context.Context, w, a, key string, request []byte) (*Relationship, error) {
	if key == "" {
		return nil, nil
	}
	// Serialize identical keys, including the first request before a record exists.
	if _, e := t.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, w+":"+a+":"+key); e != nil {
		return nil, e
	}
	var response []byte
	var same bool
	e := t.tx.QueryRowContext(ctx, `SELECT request=$4::jsonb,response FROM card_relationship_creation_idempotency WHERE world_id=$1 AND actor_id=$2 AND idempotency_key=$3`, w, a, key, string(request)).Scan(&same, &response)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if !same {
		return nil, problem(409, "idempotency_conflict", "This idempotency key was already used for a different request.")
	}
	var r Relationship
	e = json.Unmarshal(response, &r)
	return &r, e
}
func (t *postgresTx) Remember(ctx context.Context, w, a, key string, request []byte, r Relationship) error {
	if key == "" {
		return nil
	}
	response, e := json.Marshal(r)
	if e != nil {
		return e
	}
	_, e = t.tx.ExecContext(ctx, `INSERT INTO card_relationship_creation_idempotency(world_id,actor_id,idempotency_key,request,response) VALUES($1,$2,$3,$4::jsonb,$5::jsonb)`, w, a, key, string(request), string(response))
	return e
}
func (t *postgresTx) Save(ctx context.Context, r Relationship, create bool, action, correlation string) error {
	var e error
	if create {
		_, e = t.tx.ExecContext(ctx, `INSERT INTO card_relationships (`+columns+`) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, r.ID, r.WorldID, r.SourceCardID, r.TargetCardID, r.Type, r.Direction, r.Description, r.CreatedBy, r.UpdatedBy, r.CreatedAt, r.UpdatedAt, r.DeletedAt, r.Version)
	} else {
		_, e = t.tx.ExecContext(ctx, `UPDATE card_relationships SET target_card_id=$3,type=$4,direction=$5,description=$6,updated_by=$7,updated_at=$8,deleted_at=$9,version=$10 WHERE world_id=$1 AND id=$2`, r.WorldID, r.ID, r.TargetCardID, r.Type, r.Direction, r.Description, r.UpdatedBy, r.UpdatedAt, r.DeletedAt, r.Version)
	}
	if e != nil {
		return e
	}
	_, e = t.tx.ExecContext(ctx, `INSERT INTO audit_events(id,actor_id,account_id,world_id,resource_type,resource_id,action,changed_fields,correlation_id,occurred_at) VALUES($1,$2,NULL,$3,'card_relationship',$4,$5,$6,NULLIF($7,''),$8)`, uuid(), r.UpdatedBy, r.WorldID, r.ID, "card_relationship."+action, pq.Array([]string{"targetCardId", "type", "direction", "description"}), correlation, r.UpdatedAt)
	return e
}
func repositoryError(e error) *APIError {
	var api *APIError
	if errors.As(e, &api) {
		return api
	}
	if errors.Is(e, errNotFound) {
		return missing()
	}
	var pg *pq.Error
	if errors.As(e, &pg) {
		switch pg.Code {
		case "23505":
			return problem(409, "duplicate_relationship", "This relationship already exists.")
		case "23503":
			return missing()
		case "40001", "40P01":
			return problem(503, "service_unavailable", "A concurrent change occurred. Retry your request.")
		}
	}
	return unavailable()
}

// Keep feature dependencies explicit and use canonical Card authorization.
var _ CardAccess = (*cards.Service)(nil)
