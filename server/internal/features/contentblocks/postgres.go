package contentblocks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"

	"rossete/internal/features/documents"
	"rossete/internal/platform/httpx"
)

// PostgresRepository persists ordered content blocks and their collection
// version in PostgreSQL. Every mutation commits block changes, position
// normalization, version increment, audit, and idempotency key atomically.
type PostgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

const contentBlockColumns = `id, document_id, world_id, type, schema_version, position, data,
	created_by, updated_by, created_at, updated_at`

type rowQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func scanContentBlock(scanner interface{ Scan(...any) error }) (Block, error) {
	var block Block
	var data []byte
	if err := scanner.Scan(
		&block.ID, &block.DocumentID, &block.WorldID, &block.Type, &block.SchemaVersion,
		&block.Position, &data, &block.CreatedBy, &block.UpdatedBy, &block.CreatedAt, &block.UpdatedAt,
	); err != nil {
		return Block{}, err
	}
	block.Data = append(json.RawMessage(nil), data...)
	block.CreatedAt = block.CreatedAt.UTC()
	block.UpdatedAt = block.UpdatedAt.UTC()
	block.ID = normalizeID(block.ID)
	block.DocumentID = normalizeID(block.DocumentID)
	block.WorldID = normalizeID(block.WorldID)
	block.CreatedBy = normalizeID(block.CreatedBy)
	block.UpdatedBy = normalizeID(block.UpdatedBy)
	return block, nil
}

func queryContentBlocks(ctx context.Context, db rowQueryer, worldID, documentID string) ([]Block, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+contentBlockColumns+`
		FROM document_content_blocks
		WHERE world_id = $1 AND document_id = $2
		ORDER BY position ASC, id ASC`, worldID, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocks := make([]Block, 0)
	for rows.Next() {
		block, err := scanContentBlock(rows)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}
	return blocks, rows.Err()
}

func getContentBlock(ctx context.Context, tx *sql.Tx, worldID, documentID, blockID string) (Block, error) {
	row := tx.QueryRowContext(ctx, `SELECT `+contentBlockColumns+`
		FROM document_content_blocks
		WHERE world_id = $1 AND document_id = $2 AND id = $3`, worldID, documentID, blockID)
	block, err := scanContentBlock(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Block{}, ErrBlockNotFound
	}
	return block, err
}

func (r *PostgresRepository) beginReadTx(ctx context.Context) (*sql.Tx, error) {
	// A repeatable-read snapshot keeps the collection version and block rows
	// consistent when a concurrent mutation commits between the two reads.
	return r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
}

func (r *PostgresRepository) List(ctx context.Context, worldID, documentID string) (Collection, error) {
	worldID, documentID = normalizeID(worldID), normalizeID(documentID)
	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return Collection{}, err
	}
	defer tx.Rollback()
	collection := Collection{DocumentID: documentID, Version: 1, Items: make([]Block, 0)}
	var version int
	err = tx.QueryRowContext(ctx, `SELECT version FROM document_content_state
		WHERE world_id = $1 AND document_id = $2`, worldID, documentID).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Collection{}, err
	}
	if err == nil {
		collection.Version = version
	}
	blocks, err := queryContentBlocks(ctx, tx, worldID, documentID)
	if err != nil {
		return Collection{}, err
	}
	collection.Items = blocks
	return collection, nil
}

func (r *PostgresRepository) GetBlock(ctx context.Context, worldID, documentID, blockID string) (Block, int, error) {
	worldID, documentID, blockID = normalizeID(worldID), normalizeID(documentID), normalizeID(blockID)
	tx, err := r.beginReadTx(ctx)
	if err != nil {
		return Block{}, 0, err
	}
	defer tx.Rollback()
	version := 1
	err = tx.QueryRowContext(ctx, `SELECT version FROM document_content_state
		WHERE world_id = $1 AND document_id = $2`, worldID, documentID).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Block{}, 0, err
	}
	row := tx.QueryRowContext(ctx, `SELECT `+contentBlockColumns+`
		FROM document_content_blocks
		WHERE world_id = $1 AND document_id = $2 AND id = $3`, worldID, documentID, blockID)
	block, scanErr := scanContentBlock(row)
	if errors.Is(scanErr, sql.ErrNoRows) {
		return Block{}, version, ErrBlockNotFound
	}
	if scanErr != nil {
		return Block{}, 0, scanErr
	}
	return block, version, nil
}

func (r *PostgresRepository) Mutate(
	ctx context.Context,
	req MutationRequest,
	apply func(Snapshot) (Mutation, error),
) (MutationResult, error) {
	worldID := normalizeID(req.WorldID)
	documentID := normalizeID(req.DocumentID)
	actorID := normalizeID(req.ActorID)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return MutationResult{}, err
	}
	defer tx.Rollback()

	// Lock order matches ROS-009 document mutations (World first, then node)
	// so archive/move and content edits cannot race or deadlock.
	var lockedID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM worlds
		WHERE id = $1 AND status = 'active' FOR SHARE`, worldID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return MutationResult{}, documents.ErrActiveDocumentUnavailable
	}
	if err != nil {
		return MutationResult{}, err
	}
	if err := documents.RequireActiveDocument(ctx, tx, worldID, documentID); err != nil {
		return MutationResult{}, err
	}

	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC().Truncate(time.Microsecond)
	if _, err := tx.ExecContext(ctx, `INSERT INTO document_content_state
		(document_id, world_id, version, created_at, updated_at)
		VALUES ($1, $2, 1, $3, $3)
		ON CONFLICT (document_id) DO NOTHING`, documentID, worldID, now); err != nil {
		return MutationResult{}, err
	}
	var version int
	err = tx.QueryRowContext(ctx, `SELECT version FROM document_content_state
		WHERE world_id = $1 AND document_id = $2 FOR UPDATE`, worldID, documentID).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return MutationResult{}, documents.ErrActiveDocumentUnavailable
	}
	if err != nil {
		return MutationResult{}, err
	}

	if req.IdempotencyKey != "" {
		var existingHash, existingBlockID, existingDocumentID string
		err := tx.QueryRowContext(ctx, `SELECT request_hash, block_id, document_id
			FROM document_content_block_creation_keys
			WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
			worldID, actorID, normalizeID(req.IdempotencyKey)).
			Scan(&existingHash, &existingBlockID, &existingDocumentID)
		if err == nil {
			if existingHash != req.RequestHash || normalizeID(existingDocumentID) != documentID {
				return MutationResult{}, ErrIdempotencyReused
			}
			block, blockErr := getContentBlock(ctx, tx, worldID, documentID, normalizeID(existingBlockID))
			if blockErr != nil {
				return MutationResult{}, blockErr
			}
			return MutationResult{Version: version, Block: &block, Replayed: true}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return MutationResult{}, err
		}
	}

	existingBlocks, err := queryContentBlocks(ctx, tx, worldID, documentID)
	if err != nil {
		return MutationResult{}, err
	}
	snapshot := Snapshot{DocumentID: documentID, Version: version, Blocks: existingBlocks}
	mutation, err := apply(snapshot)
	if err != nil {
		return MutationResult{}, err
	}
	nextVersion := version + 1
	if err := persistContentMutation(ctx, tx, worldID, documentID, actorID, now, nextVersion, existingBlocks, mutation); err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Constraint == "document_content_block_creation_keys_pkey" {
			return MutationResult{}, ErrIdempotencyReused
		}
		return MutationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return MutationResult{}, err
	}
	result := MutationResult{Version: nextVersion, Blocks: cloneBlocks(mutation.Blocks)}
	if mutation.Block != nil {
		block := cloneBlock(*mutation.Block)
		result.Block = &block
	}
	return result, nil
}

func persistContentMutation(
	ctx context.Context,
	tx *sql.Tx,
	worldID, documentID, actorID string,
	now time.Time,
	nextVersion int,
	existingBlocks []Block,
	mutation Mutation,
) error {
	existingByID := make(map[string]Block, len(existingBlocks))
	for _, block := range existingBlocks {
		existingByID[normalizeID(block.ID)] = block
	}
	nextByID := make(map[string]struct{}, len(mutation.Blocks))
	for _, block := range mutation.Blocks {
		nextByID[normalizeID(block.ID)] = struct{}{}
	}
	for _, old := range existingBlocks {
		if _, keep := nextByID[normalizeID(old.ID)]; keep {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM document_content_blocks
			WHERE id = $1 AND document_id = $2 AND world_id = $3`,
			normalizeID(old.ID), documentID, worldID); err != nil {
			return err
		}
	}
	for _, block := range mutation.Blocks {
		block.WorldID = worldID
		block.DocumentID = documentID
		block.ID = normalizeID(block.ID)
		block.CreatedBy = normalizeID(block.CreatedBy)
		block.UpdatedBy = normalizeID(block.UpdatedBy)
		old, exists := existingByID[block.ID]
		if !exists {
			if _, err := tx.ExecContext(ctx, `INSERT INTO document_content_blocks
				(id, document_id, world_id, type, schema_version, position, data,
				 created_by, updated_by, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				block.ID, documentID, worldID, block.Type, block.SchemaVersion, block.Position,
				[]byte(block.Data), block.CreatedBy, block.UpdatedBy, block.CreatedAt.UTC(), block.UpdatedAt.UTC()); err != nil {
				return err
			}
			continue
		}
		if contentBlockPersistEqual(old, block) {
			continue
		}
		// Position-only changes (siblings shifted by insert/move/delete) must
		// not rewrite payloads or actor metadata.
		positionOnly := old.Type == block.Type &&
			old.SchemaVersion == block.SchemaVersion &&
			old.UpdatedBy == block.UpdatedBy &&
			old.UpdatedAt.Equal(block.UpdatedAt) &&
			string(old.Data) == string(block.Data)
		if positionOnly {
			if _, err := tx.ExecContext(ctx, `UPDATE document_content_blocks
				SET position = $4
				WHERE id = $1 AND document_id = $2 AND world_id = $3`,
				block.ID, documentID, worldID, block.Position); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE document_content_blocks
			SET type = $4, schema_version = $5, position = $6, data = $7,
				updated_by = $8, updated_at = $9
			WHERE id = $1 AND document_id = $2 AND world_id = $3`,
			block.ID, documentID, worldID, block.Type, block.SchemaVersion, block.Position,
			[]byte(block.Data), block.UpdatedBy, block.UpdatedAt.UTC()); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE document_content_state
		SET version = $3, updated_at = $4
		WHERE document_id = $1 AND world_id = $2`, documentID, worldID, nextVersion, now); err != nil {
		return err
	}
	if mutation.Audit.Action != "" {
		audit := mutation.Audit
		if audit.BlockID == "" && mutation.Block != nil {
			audit.BlockID = mutation.Block.ID
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events
			(id, actor_id, account_id, action, changed_fields, world_id, correlation_id, occurred_at,
			 resource_type, resource_id, document_id, old_position, new_position, collection_version)
			VALUES ($1,$2,NULL,$3,$4,$5,$6,$7,'document_content_block',$8,$9,$10,$11,$12)`,
			newID(), actorID, audit.Action, pq.Array(audit.ChangedFields), worldID,
			nullableText(audit.CorrelationID), now, nullableText(audit.BlockID), documentID,
			audit.OldPosition, audit.NewPosition, nextVersion); err != nil {
			return err
		}
	}
	if mutation.CreationKey != nil {
		creation := *mutation.CreationKey
		result, err := tx.ExecContext(ctx, `INSERT INTO document_content_block_creation_keys
			(world_id, actor_id, idempotency_key, document_id, block_id, request_hash, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (world_id, actor_id, idempotency_key) DO NOTHING`,
			worldID, actorID, normalizeID(creation.Key), documentID,
			normalizeID(creation.BlockID), creation.RequestHash, now)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrIdempotencyReused
		}
	}
	return nil
}

func contentBlockPersistEqual(left, right Block) bool {
	return left.Type == right.Type &&
		left.SchemaVersion == right.SchemaVersion &&
		left.Position == right.Position &&
		string(left.Data) == string(right.Data) &&
		left.UpdatedBy == right.UpdatedBy &&
		left.UpdatedAt.Equal(right.UpdatedAt)
}

func nullableText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func correlationID(ctx context.Context) string {
	return httpx.CorrelationID(ctx)
}

var _ Repository = (*PostgresRepository)(nil)
var _ Repository = (*MemoryRepository)(nil)
