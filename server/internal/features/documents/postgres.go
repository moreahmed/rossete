package documents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"rossete/internal/features/accounts"
	"rossete/internal/platform/httpx"
)

var (
	errWorldNotActive            = errors.New("World not active")
	errSiblingName               = errors.New("duplicate active sibling name")
	ErrParentDocumentUnavailable = errors.New("parent document unavailable")
	ErrActiveDocumentUnavailable = errors.New("active document unavailable")
)

// Repository reads the hierarchy and applies a mutation to a locked, current
// snapshot. The repository commits node changes, audit entries, and creation
// replay keys in the same transaction.
type Repository interface {
	List(ctx context.Context, worldID string) ([]Node, error)
	Ancestors(ctx context.Context, worldID, documentID string) ([]Node, error)
	Mutate(ctx context.Context, worldID, actorID, idempotencyKey string, apply func([]Node, string) (mutation, error)) error
}

type PostgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const nodeColumns = `id, world_id, kind, name, parent_id, position, status, archive_operation_id,
	created_by, updated_by, created_at, updated_at, archived_at, version`

func queryNodes(ctx context.Context, db queryer, query string, args ...any) ([]Node, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := make([]Node, 0)
	for rows.Next() {
		var node Node
		if err := rows.Scan(&node.ID, &node.WorldID, &node.Kind, &node.Name, &node.ParentID, &node.Position,
			&node.Status, &node.ArchiveOperationID, &node.CreatedBy, &node.UpdatedBy,
			&node.CreatedAt, &node.UpdatedAt, &node.ArchivedAt, &node.Version); err != nil {
			return nil, err
		}
		node.CreatedAt, node.UpdatedAt = node.CreatedAt.UTC(), node.UpdatedAt.UTC()
		if node.ArchivedAt != nil {
			archivedAt := node.ArchivedAt.UTC()
			node.ArchivedAt = &archivedAt
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

func listNodes(ctx context.Context, db queryer, worldID string) ([]Node, error) {
	return queryNodes(ctx, db, `SELECT `+nodeColumns+` FROM document_nodes WHERE world_id = $1`, worldID)
}

func listAncestors(ctx context.Context, db queryer, worldID, documentID string) ([]Node, error) {
	return queryNodes(ctx, db, `WITH RECURSIVE path AS (
		SELECT id, parent_id, 1 AS depth FROM document_nodes WHERE world_id = $1 AND id = $2
		UNION ALL
		SELECT parent.id, parent.parent_id, path.depth + 1
		FROM document_nodes parent JOIN path ON parent.id = path.parent_id
		WHERE parent.world_id = $1 AND path.depth <= $3
	) SELECT `+nodeColumns+` FROM document_nodes WHERE id IN (SELECT id FROM path)`, worldID, documentID, MaxDepth)
}

func (r *PostgresRepository) List(ctx context.Context, worldID string) ([]Node, error) {
	return listNodes(ctx, r.db, worldID)
}

func (r *PostgresRepository) Ancestors(ctx context.Context, worldID, documentID string) ([]Node, error) {
	return listAncestors(ctx, r.db, worldID, documentID)
}

// RequireActiveCardParent checks structural availability at the Card's write
// boundary. The lock prevents an archive or move of the document ancestry
// from committing between the check and the Card write.
func RequireActiveCardParent(ctx context.Context, tx *sql.Tx, worldID, documentID string) error {
	var world string
	err := tx.QueryRowContext(ctx, `SELECT id FROM worlds WHERE id = $1 AND status = 'active' FOR SHARE`, worldID).Scan(&world)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrParentDocumentUnavailable
	}
	if err != nil {
		return err
	}
	path, err := listAncestors(ctx, tx, worldID, documentID)
	if err != nil {
		return err
	}
	h := newHierarchy(worldAccess{}, accounts.Principal{}, nil, path)
	if h.nodes[documentID].Kind != KindDocument || !h.usable(documentID) {
		return ErrParentDocumentUnavailable
	}
	return nil
}

// RequireActiveDocument verifies inside a transaction that the node is a
// document-kind node with an entirely active ancestor path. Callers that need
// to serialize with archive or move operations lock the World row first.
func RequireActiveDocument(ctx context.Context, tx *sql.Tx, worldID, documentID string) error {
	path, err := listAncestors(ctx, tx, worldID, documentID)
	if err != nil {
		return err
	}
	h := newHierarchy(worldAccess{}, accounts.Principal{}, nil, path)
	node, ok := h.nodes[documentID]
	if !ok || node.Kind != KindDocument || !h.usable(documentID) {
		return ErrActiveDocumentUnavailable
	}
	return nil
}

func (r *PostgresRepository) Mutate(
	ctx context.Context, worldID, actorID, idempotencyKey string, apply func([]Node, string) (mutation, error),
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize writes within a World, including changes to different siblings
	// or overlapping subtrees. Different Worlds use independent row locks.
	var lockedID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM worlds WHERE id = $1 AND status = 'active' FOR UPDATE`, worldID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return errWorldNotActive
	}
	if err != nil {
		return err
	}
	var replayID string
	if idempotencyKey != "" {
		err = tx.QueryRowContext(ctx, `SELECT document_id FROM document_node_creation_keys
			WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`, worldID, actorID, idempotencyKey).Scan(&replayID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	nodes, err := listNodes(ctx, tx, worldID)
	if err != nil {
		return err
	}
	result, err := apply(nodes, replayID)
	if err != nil {
		return err
	}
	for _, change := range result.changes {
		if err := persistChange(ctx, tx, change, result.operationID); err != nil {
			var pgErr *pq.Error
			if errors.As(err, &pgErr) && pgErr.Constraint == "document_nodes_active_sibling_name_unique" {
				return errSiblingName
			}
			return err
		}
	}
	if idempotencyKey != "" && replayID == "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO document_node_creation_keys
			(world_id, actor_id, idempotency_key, document_id) VALUES ($1,$2,$3,$4)`,
			worldID, actorID, idempotencyKey, result.nodeID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func persistChange(ctx context.Context, tx *sql.Tx, change nodeChange, operationID *string) error {
	node := change.after
	if change.before.Version == 0 {
		_, err := tx.ExecContext(ctx, `INSERT INTO document_nodes (id, world_id, kind, name,
			parent_id, position, status, archive_operation_id, created_by, updated_by, created_at, updated_at, archived_at, version)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			node.ID, node.WorldID, node.Kind, node.Name, node.ParentID, node.Position, node.Status,
			node.ArchiveOperationID, node.CreatedBy, node.UpdatedBy, node.CreatedAt, node.UpdatedAt,
			node.ArchivedAt, node.Version)
		if err != nil {
			return err
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE document_nodes SET name=$3, parent_id=$4, position=$5,
			status=$6, archive_operation_id=$7, updated_by=$8, updated_at=$9, archived_at=$10, version=$11
			WHERE id=$1 AND world_id=$2 AND version=$12`, node.ID, node.WorldID, node.Name, node.ParentID,
			node.Position, node.Status, node.ArchiveOperationID, node.UpdatedBy, node.UpdatedAt, node.ArchivedAt,
			node.Version, change.before.Version)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("document version changed while committing the hierarchy")
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, world_id, action, changed_fields, correlation_id, occurred_at,
			resource_type, resource_id, old_parent_id, new_parent_id, operation_id)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,'document_node',$8,$9,$10,$11)`,
		newID(), node.UpdatedBy, node.WorldID, change.action, pq.Array(change.fields),
		httpx.CorrelationID(ctx), node.UpdatedAt, node.ID, change.before.ParentID, node.ParentID, operationID)
	return err
}
