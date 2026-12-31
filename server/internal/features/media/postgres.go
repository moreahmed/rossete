package media

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"
)

// PostgresRepository persists media assets, upload idempotency, and media audit
// records in PostgreSQL.
type PostgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

const mediaAssetColumns = `id, world_id, name, tags, kind, mime_type, byte_size, width, height,
	sha256, original_filename, storage_key, thumbnail_key, thumbnail_mime_type, thumbnail_sha256,
	status, created_by, updated_by, created_at, updated_at, deleted_at, version`

type mediaScanner interface {
	Scan(dest ...any) error
}

func scanAsset(scanner mediaScanner) (MediaAsset, error) {
	var asset MediaAsset
	var kind, status string
	var deletedAt sql.NullTime
	err := scanner.Scan(
		&asset.ID, &asset.WorldID, &asset.Name, pq.Array(&asset.Tags), &kind, &asset.MimeType,
		&asset.ByteSize, &asset.Width, &asset.Height, &asset.Sha256, &asset.OriginalFilename,
		&asset.StorageKey, &asset.ThumbnailKey, &asset.ThumbnailMimeType, &asset.ThumbnailSha256,
		&status, &asset.CreatedBy, &asset.UpdatedBy, &asset.CreatedAt, &asset.UpdatedAt,
		&deletedAt, &asset.Version,
	)
	if err != nil {
		return MediaAsset{}, err
	}
	asset.Kind = Kind(kind)
	asset.Status = Status(status)
	if deletedAt.Valid {
		value := deletedAt.Time.UTC()
		asset.DeletedAt = &value
	}
	if asset.Tags == nil {
		asset.Tags = []string{}
	}
	return asset, nil
}

func (r *PostgresRepository) CreateAsset(ctx context.Context, asset MediaAsset, idempotency *UploadIdempotency, audit AuditEntry) (MediaAsset, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return MediaAsset{}, false, err
	}
	defer tx.Rollback()

	if idempotency != nil {
		existing, found, lookupErr := lookupIdempotencyTx(ctx, tx, idempotency)
		if lookupErr != nil {
			return MediaAsset{}, false, lookupErr
		}
		if found {
			if existing.Sha256 != idempotency.Sha256 {
				return MediaAsset{}, false, ErrIdempotencyKeyReused
			}
			stored, err := getAssetQuery(ctx, tx, existing.WorldID, existing.AssetID)
			if err != nil {
				return MediaAsset{}, false, err
			}
			return stored, false, nil
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO media_assets
		(id, world_id, name, tags, kind, mime_type, byte_size, width, height, sha256,
		 original_filename, storage_key, thumbnail_key, thumbnail_mime_type, thumbnail_sha256,
		 status, created_by, updated_by, created_at, updated_at, deleted_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`,
		normalizeID(asset.ID), normalizeID(asset.WorldID), asset.Name, pq.Array(asset.Tags),
		string(asset.Kind), asset.MimeType, asset.ByteSize, asset.Width, asset.Height, asset.Sha256,
		asset.OriginalFilename, asset.StorageKey, asset.ThumbnailKey, asset.ThumbnailMimeType,
		asset.ThumbnailSha256, string(asset.Status), normalizeID(asset.CreatedBy),
		normalizeID(asset.UpdatedBy), asset.CreatedAt.UTC(), asset.UpdatedAt.UTC(),
		nullableTime(asset.DeletedAt), asset.Version)
	if err != nil {
		if isIdempotencyUniqueViolation(err) && idempotency != nil {
			_ = tx.Rollback()
			return r.resolveIdempotencyRace(ctx, idempotency)
		}
		return MediaAsset{}, false, err
	}

	if idempotency != nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO media_upload_idempotency
			(world_id, actor_id, idempotency_key, asset_id, sha256, created_at)
			VALUES ($1,$2,$3,$4,$5,$6)`,
			normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID),
			normalizeID(idempotency.Key), normalizeID(asset.ID), idempotency.Sha256,
			idempotency.CreatedAt.UTC())
		if err != nil {
			if isIdempotencyUniqueViolation(err) {
				_ = tx.Rollback()
				return r.resolveIdempotencyRace(ctx, idempotency)
			}
			return MediaAsset{}, false, err
		}
	}
	if err := insertMediaAudit(ctx, tx, audit); err != nil {
		return MediaAsset{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return MediaAsset{}, false, err
	}
	return asset, true, nil
}

func (r *PostgresRepository) resolveIdempotencyRace(ctx context.Context, idempotency *UploadIdempotency) (MediaAsset, bool, error) {
	var existing UploadIdempotency
	var assetID, sha string
	err := r.db.QueryRowContext(ctx, `SELECT asset_id, sha256 FROM media_upload_idempotency
		WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
		normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)).
		Scan(&assetID, &sha)
	if err != nil {
		return MediaAsset{}, false, err
	}
	existing.AssetID = normalizeID(assetID)
	existing.Sha256 = sha
	if existing.Sha256 != idempotency.Sha256 {
		return MediaAsset{}, false, ErrIdempotencyKeyReused
	}
	stored, err := r.GetAsset(ctx, idempotency.WorldID, existing.AssetID)
	if err != nil {
		return MediaAsset{}, false, err
	}
	return stored, false, nil
}

func lookupIdempotencyTx(ctx context.Context, tx *sql.Tx, idempotency *UploadIdempotency) (UploadIdempotency, bool, error) {
	var existing UploadIdempotency
	var assetID, sha string
	err := tx.QueryRowContext(ctx, `SELECT asset_id, sha256 FROM media_upload_idempotency
		WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
		normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)).
		Scan(&assetID, &sha)
	if errors.Is(err, sql.ErrNoRows) {
		return UploadIdempotency{}, false, nil
	}
	if err != nil {
		return UploadIdempotency{}, false, err
	}
	existing.WorldID = normalizeID(idempotency.WorldID)
	existing.ActorID = normalizeID(idempotency.ActorID)
	existing.Key = normalizeID(idempotency.Key)
	existing.AssetID = normalizeID(assetID)
	existing.Sha256 = sha
	return existing, true, nil
}

func isIdempotencyUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505" &&
		strings.Contains(pqErr.Constraint, "media_upload_idempotency")
}

func getAssetQuery(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, worldID, assetID string) (MediaAsset, error) {
	row := queryer.QueryRowContext(ctx, `SELECT `+mediaAssetColumns+` FROM media_assets
		WHERE id = $1 AND world_id = $2`, normalizeID(assetID), normalizeID(worldID))
	asset, err := scanAsset(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MediaAsset{}, ErrMediaNotFound
		}
		return MediaAsset{}, err
	}
	return asset, nil
}

func (r *PostgresRepository) GetAsset(ctx context.Context, worldID, assetID string) (MediaAsset, error) {
	return getAssetQuery(ctx, r.db, worldID, assetID)
}

func (r *PostgresRepository) FindUploadIdempotency(ctx context.Context, worldID, actorID, key string) (UploadIdempotency, bool, error) {
	var existing UploadIdempotency
	var assetID, sha string
	err := r.db.QueryRowContext(ctx, `SELECT asset_id, sha256 FROM media_upload_idempotency
		WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
		normalizeID(worldID), normalizeID(actorID), normalizeID(key)).Scan(&assetID, &sha)
	if errors.Is(err, sql.ErrNoRows) {
		return UploadIdempotency{}, false, nil
	}
	if err != nil {
		return UploadIdempotency{}, false, err
	}
	existing.WorldID = normalizeID(worldID)
	existing.ActorID = normalizeID(actorID)
	existing.Key = normalizeID(key)
	existing.AssetID = normalizeID(assetID)
	existing.Sha256 = sha
	return existing, true, nil
}

func (r *PostgresRepository) ListAssets(ctx context.Context, filter AssetListFilter) ([]MediaAsset, error) {
	status := filter.Status
	if status == "" {
		status = StatusActive
	}
	tags := filter.Tags
	if tags == nil {
		tags = []string{}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+mediaAssetColumns+` FROM media_assets
		WHERE world_id = $1 AND status = $2
		AND ($3 = '' OR strpos(lower(name), lower($3)) > 0)
		AND (cardinality($4::text[]) = 0 OR tags @> $4::text[])
		ORDER BY created_at DESC, id ASC`,
		normalizeID(filter.WorldID), string(status), strings.TrimSpace(filter.Query), pq.Array(tags))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]MediaAsset, 0)
	for rows.Next() {
		asset, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, asset)
	}
	return result, rows.Err()
}

func (r *PostgresRepository) UpdateAsset(ctx context.Context, asset MediaAsset, expectedVersion int, audit AuditEntry) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `UPDATE media_assets SET
		name = $3, tags = $4, status = $5, updated_by = $6, updated_at = $7,
		deleted_at = $8, version = $9
		WHERE id = $1 AND world_id = $2 AND version = $10`,
		normalizeID(asset.ID), normalizeID(asset.WorldID), asset.Name, pq.Array(asset.Tags),
		string(asset.Status), normalizeID(asset.UpdatedBy), asset.UpdatedAt.UTC(),
		nullableTime(asset.DeletedAt), asset.Version, expectedVersion)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		var version int
		err := tx.QueryRowContext(ctx, `SELECT version FROM media_assets WHERE id = $1 AND world_id = $2`,
			normalizeID(asset.ID), normalizeID(asset.WorldID)).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMediaNotFound
		}
		if err != nil {
			return err
		}
		return ErrVersionConflict
	}
	if err := insertMediaAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) ListTags(ctx context.Context, worldID string) ([]TagCount, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.tag, count(*) FROM media_assets,
		LATERAL unnest(media_assets.tags) AS t(tag)
		WHERE media_assets.world_id = $1 AND media_assets.status = 'active'
		GROUP BY t.tag ORDER BY t.tag ASC`, normalizeID(worldID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TagCount, 0)
	for rows.Next() {
		var item TagCount
		var count int64
		if err := rows.Scan(&item.Tag, &count); err != nil {
			return nil, err
		}
		item.Count = int(count)
		result = append(result, item)
	}
	return result, rows.Err()
}

func insertMediaAudit(ctx context.Context, tx *sql.Tx, audit AuditEntry) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, account_id, action, changed_fields, world_id, correlation_id, occurred_at, resource_type, resource_id)
		VALUES ($1,$2,NULL,$3,$4,$5,$6,$7,$8,$9)`,
		normalizeID(audit.ID), normalizeID(audit.ActorID), audit.Action,
		pq.Array(audit.ChangedFields), nullableText(audit.WorldID),
		nullableText(audit.CorrelationID), audit.OccurredAt.UTC(),
		nullableText(audit.ResourceType), nullableText(audit.ResourceID))
	return err
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}

func nullableText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

var _ Repository = (*PostgresRepository)(nil)
