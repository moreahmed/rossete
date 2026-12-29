package catalogseed

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/lib/pq"
)

// PostgresExecutor is satisfied by *sql.Tx and *sql.DB. Callers that need
// World creation and catalog seeding to be atomic pass a transaction.
type PostgresExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// SeedPostgres idempotently inserts the starter World type catalog for an
// existing World. System templates are global platform resources and are not
// copied into Worlds. Matching seed rows are inserted, existing rows
// (including user-edited seed copies) are left untouched, and audits are
// created only for rows inserted.
func SeedPostgres(
	ctx context.Context,
	exec PostgresExecutor,
	worldID, actorID, correlationID string,
	occurredAt time.Time,
) error {
	worldID = strings.ToLower(strings.TrimSpace(worldID))
	return SeedPostgresCatalog(ctx, exec, Build(worldID), worldID, actorID, correlationID, occurredAt)
}

// SeedPostgresCatalog inserts a prebuilt World type catalog using the supplied
// executor.
func SeedPostgresCatalog(
	ctx context.Context,
	exec PostgresExecutor,
	catalog Catalog,
	worldID, actorID, correlationID string,
	occurredAt time.Time,
) error {
	worldID = strings.ToLower(strings.TrimSpace(worldID))
	actorID = strings.ToLower(strings.TrimSpace(actorID))
	for _, cardType := range catalog.Types {
		subtypes := make([]map[string]string, 0, len(cardType.Subtypes))
		for _, subtype := range cardType.Subtypes {
			subtypes = append(subtypes, map[string]string{
				"id":     subtype.ID,
				"name":   subtype.Name,
				"status": "active",
			})
		}
		subtypesJSON, err := json.Marshal(subtypes)
		if err != nil {
			return err
		}
		typeResult, err := exec.ExecContext(ctx, `INSERT INTO card_types
			(id, world_id, system_key, name, subtypes, property_definitions, status, created_at, updated_at, version)
			SELECT $1, $2, $3, $4, $5::jsonb, '[]'::jsonb, 'active', $6, $6, 1
			WHERE NOT EXISTS (
				SELECT 1 FROM card_types
				WHERE world_id = $2 AND lower(name) = lower($4) AND status = 'active'
			)
			ON CONFLICT DO NOTHING`,
			cardType.ID, worldID, cardType.SystemKey, cardType.Name, string(subtypesJSON), occurredAt.UTC())
		if err != nil {
			return err
		}
		if inserted, err := typeResult.RowsAffected(); err != nil {
			return err
		} else if inserted > 0 {
			if err := insertSeedAudit(ctx, exec, AuditID(worldID, "card-type", cardType.Name),
				actorID, worldID, correlationID, "card_type.created", "card_type", cardType.ID,
				[]string{"name", "systemKey", "subtypes", "propertyDefinitions"}, occurredAt); err != nil {
				return err
			}
		}
	}
	return nil
}

func insertSeedAudit(
	ctx context.Context,
	exec PostgresExecutor,
	id, actorID, worldID, correlationID, action, resourceType, resourceID string,
	changedFields []string,
	occurredAt time.Time,
) error {
	_, err := exec.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, account_id, action, changed_fields, world_id, correlation_id, occurred_at, resource_type, resource_id)
		VALUES ($1, $2, NULL, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO NOTHING`,
		id, actorID, action, pq.Array(changedFields), worldID,
		nullString(correlationID), occurredAt.UTC(), resourceType, resourceID)
	return err
}

func nullString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
