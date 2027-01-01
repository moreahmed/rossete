package worlds

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"
)

// PostgresRepository persists Worlds, memberships, and World audit records.
type PostgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

func (r *PostgresRepository) CreateWorld(ctx context.Context, world World, ownership Membership, audit AuditEntry, idempotency *IdempotencyRecord) (World, bool, error) {
	themeJSON, err := json.Marshal(world.Theme)
	if err != nil {
		return World{}, false, err
	}
	preferences := effectivePreferences(world.Preferences)
	preferencesJSON, err := json.Marshal(preferences)
	if err != nil {
		return World{}, false, err
	}
	preferencesUpdatedAt := world.PreferencesUpdatedAt
	if preferencesUpdatedAt.IsZero() {
		preferencesUpdatedAt = world.UpdatedAt
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return World{}, false, err
	}
	defer tx.Rollback()

	if idempotency != nil {
		var existingWorldID string
		var existingCreatedAt time.Time
		lookupErr := tx.QueryRowContext(ctx, `SELECT world_id, created_at
			FROM world_creation_idempotency
			WHERE actor_id = $1 AND idempotency_key = $2
			FOR UPDATE`,
			normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)).
			Scan(&existingWorldID, &existingCreatedAt)
		if lookupErr == nil {
			if !idempotency.CreatedAt.After(existingCreatedAt.Add(WorldCreationIdempotencyRetention)) {
				existing, scanErr := scanWorld(tx.QueryRowContext(ctx,
					`SELECT `+worldColumns+` FROM worlds WHERE id = $1`, normalizeID(existingWorldID)))
				if scanErr != nil {
					return World{}, false, scanErr
				}
				return existing, false, nil
			}
			if _, deleteErr := tx.ExecContext(ctx, `DELETE FROM world_creation_idempotency
				WHERE actor_id = $1 AND idempotency_key = $2`,
				normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)); deleteErr != nil {
				return World{}, false, deleteErr
			}
		} else if !errors.Is(lookupErr, sql.ErrNoRows) {
			return World{}, false, lookupErr
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO worlds
		(id, owner_account_id, name, description, genre, theme, preferences, preferences_updated_at,
		 status, created_at, updated_at, deleted_at, version)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8,$9,$10,$11,$12,$13)`,
		normalizeID(world.ID), normalizeID(world.OwnerAccountID), world.Name, world.Description,
		world.Genre, string(themeJSON), string(preferencesJSON), preferencesUpdatedAt,
		string(world.Status), world.CreatedAt, world.UpdatedAt, world.DeletedAt, world.Version)
	if err != nil {
		if idempotency != nil && isWorldIdempotencyUniqueViolation(err) {
			_ = tx.Rollback()
			existing, getErr := r.getWorldByIdempotency(ctx, idempotency)
			if getErr == nil {
				return existing, false, nil
			}
		}
		return World{}, false, mapWorldPostgresError(err)
	}
	if ownership.WorldID == "" {
		ownership.WorldID = world.ID
	}
	if ownership.AccountID == "" {
		ownership.AccountID = world.OwnerAccountID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO world_memberships
		(world_id, account_id, role_id, status) VALUES ($1,$2,$3,$4)`,
		normalizeID(ownership.WorldID), normalizeID(ownership.AccountID), ownership.RoleID, ownership.Status); err != nil {
		return World{}, false, mapWorldPostgresError(err)
	}
	if idempotency != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO world_creation_idempotency
			(actor_id, idempotency_key, world_id, created_at) VALUES ($1,$2,$3,$4)`,
			normalizeID(idempotency.ActorID), normalizeID(idempotency.Key),
			normalizeID(idempotency.WorldID), idempotency.CreatedAt.UTC()); err != nil {
			if isWorldIdempotencyUniqueViolation(err) {
				_ = tx.Rollback()
				existing, getErr := r.getWorldByIdempotency(ctx, idempotency)
				if getErr == nil {
					return existing, false, nil
				}
			}
			return World{}, false, err
		}
	}
	if err := insertWorldAudit(ctx, tx, audit); err != nil {
		return World{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return World{}, false, err
	}
	return cloneWorld(world), true, nil
}

func (r *PostgresRepository) getWorldByIdempotency(ctx context.Context, idempotency *IdempotencyRecord) (World, error) {
	var worldID string
	if err := r.db.QueryRowContext(ctx, `SELECT world_id FROM world_creation_idempotency
		WHERE actor_id = $1 AND idempotency_key = $2`,
		normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)).Scan(&worldID); err != nil {
		return World{}, err
	}
	return scanWorld(r.db.QueryRowContext(ctx, `SELECT `+worldColumns+` FROM worlds WHERE id = $1`, normalizeID(worldID)))
}

func isWorldIdempotencyUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505" &&
		strings.Contains(pqErr.Constraint, "world_creation_idempotency")
}

func (r *PostgresRepository) Get(ctx context.Context, id string) (World, error) {
	return scanWorld(r.db.QueryRowContext(ctx, `SELECT `+worldColumns+` FROM worlds WHERE id = $1`, normalizeID(id)))
}

func (r *PostgresRepository) GetMembership(ctx context.Context, worldID, accountID string) (Membership, error) {
	var membership Membership
	err := r.db.QueryRowContext(ctx, `SELECT world_id, account_id, role_id, status
		FROM world_memberships WHERE world_id = $1 AND account_id = $2`,
		normalizeID(worldID), normalizeID(accountID)).
		Scan(&membership.WorldID, &membership.AccountID, &membership.RoleID, &membership.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Membership{}, ErrMembershipNotFound
	}
	if err != nil {
		return Membership{}, err
	}
	return membership, nil
}

func (r *PostgresRepository) List(ctx context.Context, filter ListFilter) ([]World, error) {
	status := string(StatusActive)
	if filter.Deleted {
		status = string(StatusDeleted)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+worldColumns+` FROM worlds w
		WHERE w.status = $1
		AND ($2::boolean OR w.owner_account_id::text = $3 OR EXISTS (
			SELECT 1 FROM world_memberships m
			WHERE m.world_id = w.id AND m.account_id::text = $3 AND m.status = 'active'
			AND ($4::boolean = false OR lower(m.role_id) = 'owner')
		))
		AND ($5 = '' OR strpos(lower(w.name), lower($5)) > 0)
		ORDER BY w.updated_at DESC, w.id ASC`,
		status, filter.SuperAdmin, normalizeID(filter.ActorID), filter.Deleted, filter.Query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	worlds := make([]World, 0)
	for rows.Next() {
		world, err := scanWorld(rows)
		if err != nil {
			return nil, err
		}
		worlds = append(worlds, world)
	}
	return worlds, rows.Err()
}

func (r *PostgresRepository) Update(ctx context.Context, world World, expectedVersion int, audit AuditEntry) error {
	themeJSON, err := json.Marshal(world.Theme)
	if err != nil {
		return err
	}
	preferences := effectivePreferences(world.Preferences)
	preferencesJSON, err := json.Marshal(preferences)
	if err != nil {
		return err
	}
	preferencesUpdatedAt := world.PreferencesUpdatedAt
	if preferencesUpdatedAt.IsZero() {
		preferencesUpdatedAt = world.UpdatedAt
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `UPDATE worlds SET
		name = $2, description = $3, genre = $4, theme = $5::jsonb,
		preferences = $6::jsonb, preferences_updated_at = $7,
		status = $8, updated_at = $9, deleted_at = $10, version = $11
		WHERE id = $1 AND version = $12`,
		normalizeID(world.ID), world.Name, world.Description, world.Genre, string(themeJSON),
		string(preferencesJSON), preferencesUpdatedAt,
		string(world.Status), world.UpdatedAt, world.DeletedAt, world.Version, expectedVersion)
	if err != nil {
		return mapWorldPostgresError(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM worlds WHERE id = $1)`, normalizeID(world.ID)).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrWorldNotFound
		}
		return ErrVersionConflict
	}
	if err := insertWorldAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) WorldExists(ctx context.Context, worldID string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM worlds WHERE id = $1)`, normalizeID(worldID)).Scan(&exists)
	return exists, err
}

func (r *PostgresRepository) CanAccessWorld(ctx context.Context, actorID, worldID string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM worlds w
		WHERE w.id = $1 AND w.status = 'active'
		AND (
			w.owner_account_id = $2
			OR EXISTS (
				SELECT 1 FROM world_memberships m
				WHERE m.world_id = w.id AND m.account_id = $2 AND m.status = 'active'
			)
		)
	)`, normalizeID(worldID), normalizeID(actorID)).Scan(&exists)
	return exists, err
}

const worldColumns = `id, owner_account_id, name, description, genre, theme, preferences,
	preferences_updated_at, status, created_at, updated_at, deleted_at, version`

type worldRowScanner interface {
	Scan(dest ...any) error
}

func scanWorld(row worldRowScanner) (World, error) {
	var world World
	var description, genre sql.NullString
	var themeRaw, preferencesRaw []byte
	var deletedAt sql.NullTime
	err := row.Scan(&world.ID, &world.OwnerAccountID, &world.Name, &description, &genre,
		&themeRaw, &preferencesRaw, &world.PreferencesUpdatedAt, &world.Status,
		&world.CreatedAt, &world.UpdatedAt, &deletedAt, &world.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return World{}, ErrWorldNotFound
	}
	if err != nil {
		return World{}, err
	}
	if description.Valid {
		world.Description = &description.String
	}
	if genre.Valid {
		world.Genre = &genre.String
	}
	if len(themeRaw) > 0 {
		if err := json.Unmarshal(themeRaw, &world.Theme); err != nil {
			return World{}, err
		}
	}
	if len(preferencesRaw) > 0 {
		if err := json.Unmarshal(preferencesRaw, &world.Preferences); err != nil {
			return World{}, err
		}
	}
	if !preferencesInitialized(world.Preferences) {
		world.Preferences = DefaultPreferences()
	}
	if world.PreferencesUpdatedAt.IsZero() {
		world.PreferencesUpdatedAt = world.UpdatedAt
	}
	if deletedAt.Valid {
		world.DeletedAt = &deletedAt.Time
	}
	return world, nil
}

func insertWorldAudit(ctx context.Context, tx *sql.Tx, audit AuditEntry) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, account_id, action, changed_fields, world_id, correlation_id, occurred_at)
		VALUES ($1,$2,NULL,$3,$4,$5,$6,$7)`,
		normalizeID(audit.ID), normalizeID(audit.ActorID), audit.Action, pq.Array(audit.ChangedFields),
		nullableWorldString(audit.WorldID), nullableWorldString(audit.CorrelationID), audit.OccurredAt)
	return err
}

func nullableWorldString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func mapWorldPostgresError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrWorldExists
	}
	return err
}

var _ Repository = (*PostgresRepository)(nil)
var _ AccessStore = (*PostgresRepository)(nil)
