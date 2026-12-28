package catalogseed

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

// SeedPostgres idempotently inserts the starter catalog for an existing World.
// Matching seed rows are inserted, existing rows (including user-edited seed
// copies) are left untouched, and audits are created only for rows inserted.
func SeedPostgres(
	ctx context.Context,
	exec PostgresExecutor,
	worldID, actorID, correlationID string,
	occurredAt time.Time,
) error {
	worldID = strings.ToLower(strings.TrimSpace(worldID))
	return SeedPostgresCatalog(ctx, exec, Build(worldID), worldID, actorID, correlationID, occurredAt)
}

// SeedPostgresCatalog inserts a prebuilt catalog using the supplied executor.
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
			(id, world_id, name, subtypes, property_definitions, status, created_at, updated_at, version)
			SELECT $1, $2, $3, $4::jsonb, '[]'::jsonb, 'active', $5, $5, 1
			WHERE NOT EXISTS (
				SELECT 1 FROM card_types
				WHERE world_id = $2 AND lower(name) = lower($3) AND status = 'active'
			)
			ON CONFLICT DO NOTHING`,
			cardType.ID, worldID, cardType.Name, string(subtypesJSON), occurredAt.UTC())
		if err != nil {
			return err
		}
		if inserted, err := typeResult.RowsAffected(); err != nil {
			return err
		} else if inserted > 0 {
			if err := insertSeedAudit(ctx, exec, AuditID(worldID, "card-type", cardType.Name),
				actorID, worldID, correlationID, "card_type.created", "card_type", cardType.ID,
				[]string{"name", "subtypes", "propertyDefinitions"}, occurredAt); err != nil {
				return err
			}
		}

		// Only seed templates when this deterministic type identity exists. If
		// an unrelated active type already holds the name, leave it alone.
		var typeExists bool
		if err := exec.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM card_types
			WHERE id = $1 AND world_id = $2 AND lower(name) = lower($3) AND status = 'active'
		)`, cardType.ID, worldID, cardType.Name).Scan(&typeExists); err != nil {
			return err
		}
		if !typeExists {
			continue
		}

		existingSubtypes, err := currentSubtypeIDs(ctx, exec, worldID, cardType.ID)
		if err != nil {
			return err
		}
		for _, template := range cardType.Templates {
			var subtypeValue any
			if template.SubtypeID != nil && existingSubtypes[*template.SubtypeID] {
				subtypeValue = *template.SubtypeID
			}
			templateResult, err := exec.ExecContext(ctx, `INSERT INTO card_templates
				(id, world_id, name, type_id, subtype_id, property_values, content_blocks,
				 status, created_at, updated_at, version)
				SELECT $1, $2, $3, $4, CAST($5 AS UUID), '{}'::jsonb, '[]'::jsonb, 'active', $6, $6, 1
				WHERE NOT EXISTS (
					SELECT 1 FROM card_templates
					WHERE world_id = $2 AND type_id = $4 AND lower(name) = lower($3) AND status = 'active'
				)
				ON CONFLICT DO NOTHING`,
				template.ID, worldID, template.Name, template.TypeID, subtypeValue, occurredAt.UTC())
			if err != nil {
				return err
			}
			if inserted, err := templateResult.RowsAffected(); err != nil {
				return err
			} else if inserted > 0 {
				if err := insertSeedAudit(ctx, exec, AuditID(worldID, "card-template", cardType.Name+":"+template.Name),
					actorID, worldID, correlationID, "card_template.created", "card_template", template.ID,
					[]string{"name", "typeId", "subtypeId", "propertyValues", "contentBlocks"}, occurredAt); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func currentSubtypeIDs(
	ctx context.Context,
	exec PostgresExecutor,
	worldID, typeID string,
) (map[string]bool, error) {
	var raw []byte
	err := exec.QueryRowContext(ctx, `SELECT subtypes FROM card_types
		WHERE id = $1 AND world_id = $2`, typeID, worldID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	var subtypes []struct {
		ID string `json:"id"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &subtypes); err != nil {
			return nil, err
		}
	}
	result := make(map[string]bool, len(subtypes))
	for _, subtype := range subtypes {
		result[strings.ToLower(strings.TrimSpace(subtype.ID))] = true
	}
	return result, nil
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
