package cards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"

	"rossete/internal/features/documents"
)

// PostgresRepository persists Cards, Card types, idempotency keys, and Card audit records.
type PostgresRepository struct {
	db *sql.DB
}

func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

// PublishSystemCatalog makes the bundled type definitions available in every
// World before the server starts serving requests.
func (r *PostgresRepository) PublishSystemCatalog(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, cardType := range publishedSystemCardTypes() {
		subtypes, err := jsonBytes(cardType.Subtypes)
		if err != nil {
			return err
		}
		definitions, err := jsonBytes(cardType.PropertyDefinitions)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO card_types
			(id, world_id, system_key, name, subtypes, property_definitions, status, created_at, updated_at, version)
			VALUES ($1,NULL,$2,$3,$4::jsonb,$5::jsonb,$6,now(),now(),$7)
			ON CONFLICT (system_key) WHERE world_id IS NULL
			DO UPDATE SET name = EXCLUDED.name, subtypes = EXCLUDED.subtypes,
				property_definitions = EXCLUDED.property_definitions, status = EXCLUDED.status,
				updated_at = EXCLUDED.updated_at, version = EXCLUDED.version
			WHERE card_types.version < EXCLUDED.version`,
			cardType.ID, *cardType.SystemKey, cardType.Name, string(subtypes), string(definitions),
			cardType.Status, cardType.Version)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

const cardColumns = `id, world_id, parent_document_id, name, aliases, type_id, subtype_id,
	cover_image, properties, content_blocks, status, created_by, updated_by,
	created_at, updated_at, deleted_at, version`

type rowScanner interface {
	Scan(dest ...any) error
}

func nullableText(value *string) any {
	if value == nil {
		return nil
	}
	return normalizeID(*value)
}

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return trimmed
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}

func jsonBytes(value any) ([]byte, error) {
	return json.Marshal(value)
}

func nullableJSON(value any, present bool) (any, error) {
	if !present {
		return nil, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return string(raw), nil
}

func (r *PostgresRepository) CreateCard(ctx context.Context, card Card, idempotency *IdempotencyRecord, audit AuditEntry) (Card, bool, error) {
	aliasesJSON, err := jsonBytes(card.Aliases)
	if err != nil {
		return Card{}, false, err
	}
	propertiesJSON, err := jsonBytes(card.Properties)
	if err != nil {
		return Card{}, false, err
	}
	blocksJSON, err := jsonBytes(card.ContentBlocks)
	if err != nil {
		return Card{}, false, err
	}
	coverJSON, err := nullableJSON(card.CoverImage, card.CoverImage != nil)
	if err != nil {
		return Card{}, false, err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Card{}, false, err
	}
	defer tx.Rollback()

	if idempotency != nil {
		var existingCardID string
		var existingCreatedAt time.Time
		lookupErr := tx.QueryRowContext(ctx, `SELECT card_id, created_at
			FROM card_creation_idempotency
			WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3
			FOR UPDATE`,
			normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)).
			Scan(&existingCardID, &existingCreatedAt)
		if lookupErr == nil {
			if idempotency.CreatedAt.Before(existingCreatedAt.Add(IdempotencyRetention)) {
				existing, scanErr := scanCard(tx.QueryRowContext(ctx,
					`SELECT `+cardColumns+` FROM cards WHERE id = $1 AND world_id = $2`,
					existingCardID, normalizeID(card.WorldID)))
				if scanErr != nil {
					return Card{}, false, scanErr
				}
				return existing, false, nil
			}
			if _, deleteErr := tx.ExecContext(ctx, `DELETE FROM card_creation_idempotency
				WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
				normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)); deleteErr != nil {
				return Card{}, false, deleteErr
			}
		} else if !errors.Is(lookupErr, sql.ErrNoRows) {
			return Card{}, false, lookupErr
		}
	}

	if card.ParentDocumentID != nil {
		if err := documents.RequireActiveCardParent(ctx, tx, card.WorldID, *card.ParentDocumentID); err != nil {
			return Card{}, false, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO cards
		(id, world_id, parent_document_id, name, aliases, type_id, subtype_id,
		 cover_image, properties, content_blocks, status, created_by, updated_by,
		 created_at, updated_at, deleted_at, version, type_scope_key)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7,$8::jsonb,$9::jsonb,$10::jsonb,$11,$12,$13,$14,$15,$16,$17,
			(SELECT scope_key FROM card_types WHERE id = $6))`,
		normalizeID(card.ID), normalizeID(card.WorldID), nullableText(card.ParentDocumentID),
		card.Name, string(aliasesJSON), nullableText(card.TypeID), nullableText(card.SubtypeID),
		coverJSON, string(propertiesJSON), string(blocksJSON), string(card.Status),
		normalizeID(card.CreatedBy), normalizeID(card.UpdatedBy),
		card.CreatedAt.UTC(), card.UpdatedAt.UTC(), nullableTime(card.DeletedAt), card.Version)
	if err != nil {
		if idempotency != nil && isIdempotencyUniqueViolation(err) {
			_ = tx.Rollback()
			existing, getErr := r.getCardByIdempotency(ctx, idempotency, card.WorldID)
			if getErr == nil {
				return existing, false, nil
			}
			return Card{}, false, err
		}
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == "cards_pkey" {
			return Card{}, false, ErrCardExists
		}
		return Card{}, false, err
	}
	if idempotency != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO card_creation_idempotency
			(world_id, actor_id, idempotency_key, card_id, created_at)
			VALUES ($1,$2,$3,$4,$5)`,
			normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID),
			normalizeID(idempotency.Key), normalizeID(idempotency.CardID), idempotency.CreatedAt.UTC()); err != nil {
			if isIdempotencyUniqueViolation(err) {
				_ = tx.Rollback()
				existing, getErr := r.getCardByIdempotency(ctx, idempotency, card.WorldID)
				if getErr == nil {
					return existing, false, nil
				}
			}
			return Card{}, false, err
		}
	}
	if err := insertCardAudit(ctx, tx, audit); err != nil {
		return Card{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Card{}, false, err
	}
	return cloneCard(card), true, nil
}

func (r *PostgresRepository) getCardByIdempotency(ctx context.Context, idempotency *IdempotencyRecord, worldID string) (Card, error) {
	var cardID string
	if err := r.db.QueryRowContext(ctx, `SELECT card_id FROM card_creation_idempotency
		WHERE world_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
		normalizeID(idempotency.WorldID), normalizeID(idempotency.ActorID), normalizeID(idempotency.Key)).Scan(&cardID); err != nil {
		return Card{}, err
	}
	return scanCard(r.db.QueryRowContext(ctx, `SELECT `+cardColumns+` FROM cards WHERE id = $1 AND world_id = $2`, cardID, normalizeID(worldID)))
}

func isIdempotencyUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505" &&
		strings.Contains(pqErr.Constraint, "card_creation_idempotency")
}

func (r *PostgresRepository) GetCard(ctx context.Context, worldID, cardID string) (Card, error) {
	return scanCard(r.db.QueryRowContext(ctx, `SELECT `+cardColumns+` FROM cards WHERE id = $1 AND world_id = $2`,
		normalizeID(cardID), normalizeID(worldID)))
}

func (r *PostgresRepository) ListCards(ctx context.Context, filter CardListFilter) ([]Card, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+cardColumns+` FROM cards
		WHERE world_id = $1 AND status = 'active'
		AND ($2 = '' OR strpos(lower(name), lower($2)) > 0 OR EXISTS (
			SELECT 1 FROM jsonb_array_elements_text(aliases) alias
			WHERE strpos(lower(alias), lower($2)) > 0
		))
		AND ($3 = '' OR type_id::text = $3)
		AND ($4 = '' OR parent_document_id::text = $4)
		ORDER BY updated_at DESC, id ASC`,
		normalizeID(filter.WorldID), filter.Query, normalizeID(filter.TypeID), normalizeID(filter.ParentDocumentID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Card, 0)
	for rows.Next() {
		card, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, card)
	}
	return result, rows.Err()
}

func (r *PostgresRepository) ListCardsByType(ctx context.Context, worldID, typeID string) ([]Card, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+cardColumns+` FROM cards
		WHERE world_id = $1 AND type_id = $2 AND status = 'active'
		ORDER BY updated_at DESC, id ASC`,
		normalizeID(worldID), normalizeID(typeID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Card, 0)
	for rows.Next() {
		card, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, card)
	}
	return result, rows.Err()
}

func (r *PostgresRepository) UpdateCard(ctx context.Context, card Card, expectedVersion int, audit AuditEntry) error {
	aliasesJSON, err := jsonBytes(card.Aliases)
	if err != nil {
		return err
	}
	propertiesJSON, err := jsonBytes(card.Properties)
	if err != nil {
		return err
	}
	blocksJSON, err := jsonBytes(card.ContentBlocks)
	if err != nil {
		return err
	}
	coverJSON, err := nullableJSON(card.CoverImage, card.CoverImage != nil)
	if err != nil {
		return err
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if card.ParentDocumentID != nil {
		if err := documents.RequireActiveCardParent(ctx, tx, card.WorldID, *card.ParentDocumentID); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE cards SET
		parent_document_id = $3, name = $4, aliases = $5::jsonb, type_id = $6,
		subtype_id = $7, cover_image = $8::jsonb, properties = $9::jsonb,
		content_blocks = $10::jsonb, status = $11, updated_by = $12,
		updated_at = $13, deleted_at = $14, version = $15,
		type_scope_key = (SELECT scope_key FROM card_types WHERE id = $6)
		WHERE id = $1 AND world_id = $2 AND version = $16`,
		normalizeID(card.ID), normalizeID(card.WorldID), nullableText(card.ParentDocumentID),
		card.Name, string(aliasesJSON), nullableText(card.TypeID), nullableText(card.SubtypeID),
		coverJSON, string(propertiesJSON), string(blocksJSON), string(card.Status),
		normalizeID(card.UpdatedBy), card.UpdatedAt.UTC(), nullableTime(card.DeletedAt),
		card.Version, expectedVersion)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cards WHERE id = $1 AND world_id = $2)`,
			normalizeID(card.ID), normalizeID(card.WorldID)).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrCardNotFound
		}
		return ErrCardVersionConflict
	}
	if err := insertCardAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func scanCard(row rowScanner) (Card, error) {
	var card Card
	var parentDocumentID, typeID, subtypeID sql.NullString
	var aliasesRaw, coverRaw, propertiesRaw, blocksRaw []byte
	var deletedAt sql.NullTime
	err := row.Scan(
		&card.ID, &card.WorldID, &parentDocumentID, &card.Name, &aliasesRaw,
		&typeID, &subtypeID, &coverRaw, &propertiesRaw, &blocksRaw,
		&card.Status, &card.CreatedBy, &card.UpdatedBy,
		&card.CreatedAt, &card.UpdatedAt, &deletedAt, &card.Version,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Card{}, ErrCardNotFound
	}
	if err != nil {
		return Card{}, err
	}
	if parentDocumentID.Valid {
		value := parentDocumentID.String
		card.ParentDocumentID = &value
	}
	if typeID.Valid {
		value := typeID.String
		card.TypeID = &value
	}
	if subtypeID.Valid {
		value := subtypeID.String
		card.SubtypeID = &value
	}
	if len(aliasesRaw) > 0 {
		if err := json.Unmarshal(aliasesRaw, &card.Aliases); err != nil {
			return Card{}, err
		}
	}
	if len(coverRaw) > 0 && string(coverRaw) != "null" {
		var cover CoverImage
		if err := json.Unmarshal(coverRaw, &cover); err != nil {
			return Card{}, err
		}
		card.CoverImage = &cover
	}
	if len(propertiesRaw) > 0 {
		if err := json.Unmarshal(propertiesRaw, &card.Properties); err != nil {
			return Card{}, err
		}
	}
	if len(blocksRaw) > 0 {
		if err := json.Unmarshal(blocksRaw, &card.ContentBlocks); err != nil {
			return Card{}, err
		}
	}
	if deletedAt.Valid {
		value := deletedAt.Time
		card.DeletedAt = &value
	}
	return normalizeCard(card), nil
}

func (r *PostgresRepository) CreateCardType(ctx context.Context, cardType CardType, audit AuditEntry) error {
	subtypesJSON, err := jsonBytes(cardType.Subtypes)
	if err != nil {
		return err
	}
	definitionsJSON, err := jsonBytes(cardType.PropertyDefinitions)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `INSERT INTO card_types
		(id, world_id, system_key, name, subtypes, property_definitions, status, created_at, updated_at, version)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6::jsonb,$7,$8,$8,$9)`,
		normalizeID(cardType.ID), nullableText(cardType.WorldID), nullableString(cardType.SystemKey), cardType.Name,
		string(subtypesJSON), string(definitionsJSON), string(cardType.Status),
		audit.OccurredAt.UTC(), cardType.Version)
	if err != nil {
		if mapped := mapCardTypePostgresError(err); mapped != nil {
			return mapped
		}
		return err
	}
	if err := insertCardAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) GetCardType(ctx context.Context, worldID, typeID string) (CardType, error) {
	return scanCardType(r.db.QueryRowContext(ctx, `SELECT `+cardTypeColumns+` FROM card_types WHERE id = $1 AND (world_id = $2 OR world_id IS NULL)`,
		normalizeID(typeID), normalizeID(worldID)))
}

func (r *PostgresRepository) ListCardTypes(ctx context.Context, worldID string) ([]CardType, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+cardTypeColumns+` FROM card_types
		WHERE world_id = $1 OR world_id IS NULL ORDER BY lower(name) ASC, id ASC`, normalizeID(worldID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CardType, 0)
	for rows.Next() {
		cardType, err := scanCardType(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, cardType)
	}
	return result, rows.Err()
}

func (r *PostgresRepository) UpdateCardType(ctx context.Context, cardType CardType, expectedVersion int, audit AuditEntry) error {
	subtypesJSON, err := jsonBytes(cardType.Subtypes)
	if err != nil {
		return err
	}
	definitionsJSON, err := jsonBytes(cardType.PropertyDefinitions)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `UPDATE card_types SET
		name = $3, subtypes = $4::jsonb, property_definitions = $5::jsonb,
		status = $6, updated_at = $7, version = $8, system_key = $10
		WHERE id = $1 AND world_id = $2 AND version = $9`,
		normalizeID(cardType.ID), nullableText(cardType.WorldID), cardType.Name,
		string(subtypesJSON), string(definitionsJSON), string(cardType.Status),
		audit.OccurredAt.UTC(), cardType.Version, expectedVersion, nullableString(cardType.SystemKey))
	if err != nil {
		if mapped := mapCardTypePostgresError(err); mapped != nil {
			return mapped
		}
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM card_types WHERE id = $1 AND world_id = $2)`,
			normalizeID(cardType.ID), nullableText(cardType.WorldID)).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrCardTypeNotFound
		}
		return ErrCardTypeVersionConflict
	}
	if err := insertCardAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

const cardTemplateColumns = `id, world_id, source_system_template_id, source_system_template_version,
	name, type_id, subtype_id, property_values, content_blocks, status, created_at, updated_at, version`

func (r *PostgresRepository) CreateCardTemplate(ctx context.Context, template CardTemplate, audit AuditEntry) error {
	propertiesJSON, err := jsonBytes(template.PropertyValues)
	if err != nil {
		return err
	}
	blocksJSON, err := jsonBytes(template.ContentBlocks)
	if err != nil {
		return err
	}
	var sourceVersion any
	if template.SourceSystemTemplateVersion != nil {
		sourceVersion = *template.SourceSystemTemplateVersion
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `INSERT INTO card_templates
		(id, world_id, source_system_template_id, source_system_template_version,
		 name, type_id, subtype_id, property_values, content_blocks,
		 status, created_at, updated_at, version, type_scope_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11,$12,$13,
			(SELECT scope_key FROM card_types WHERE id = $6))`,
		normalizeID(template.ID), normalizeID(template.WorldID),
		nullableText(template.SourceSystemTemplateID), sourceVersion, template.Name,
		nullableText(template.TypeID), nullableText(template.SubtypeID),
		string(propertiesJSON), string(blocksJSON), string(template.Status),
		template.CreatedAt.UTC(), template.UpdatedAt.UTC(), template.Version)
	if err != nil {
		if mapped := mapCardTemplatePostgresError(err); mapped != nil {
			return mapped
		}
		return err
	}
	if err := insertCardAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRepository) GetCardTemplate(ctx context.Context, worldID, templateID string) (CardTemplate, error) {
	return scanCardTemplate(r.db.QueryRowContext(ctx,
		`SELECT `+cardTemplateColumns+` FROM card_templates WHERE id = $1 AND world_id = $2`,
		normalizeID(templateID), normalizeID(worldID)))
}

func (r *PostgresRepository) ListCardTemplates(ctx context.Context, filter CardTemplateListFilter) ([]CardTemplate, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+cardTemplateColumns+` FROM card_templates
		WHERE world_id = $1
		AND ($2 = '' OR type_id::text = $2)
		AND ($3::boolean OR status = 'active')
		ORDER BY lower(name) ASC, id ASC`,
		normalizeID(filter.WorldID), normalizeID(filter.TypeID), filter.IncludeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CardTemplate, 0)
	for rows.Next() {
		template, err := scanCardTemplate(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, template)
	}
	return result, rows.Err()
}

func (r *PostgresRepository) UpdateCardTemplate(ctx context.Context, template CardTemplate, expectedVersion int, audit AuditEntry) error {
	propertiesJSON, err := jsonBytes(template.PropertyValues)
	if err != nil {
		return err
	}
	blocksJSON, err := jsonBytes(template.ContentBlocks)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `UPDATE card_templates SET
		name = $3, subtype_id = $4, property_values = $5::jsonb,
		content_blocks = $6::jsonb, status = $7, updated_at = $8, version = $9
		WHERE id = $1 AND world_id = $2 AND version = $10`,
		normalizeID(template.ID), normalizeID(template.WorldID), template.Name,
		nullableText(template.SubtypeID), string(propertiesJSON), string(blocksJSON),
		string(template.Status), template.UpdatedAt.UTC(), template.Version, expectedVersion)
	if err != nil {
		if mapped := mapCardTemplatePostgresError(err); mapped != nil {
			return mapped
		}
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM card_templates WHERE id = $1 AND world_id = $2)`,
			normalizeID(template.ID), normalizeID(template.WorldID)).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrCardTemplateNotFound
		}
		return ErrCardTemplateVersionConflict
	}
	if err := insertCardAudit(ctx, tx, audit); err != nil {
		return err
	}
	return tx.Commit()
}

func scanCardTemplate(row rowScanner) (CardTemplate, error) {
	var template CardTemplate
	var sourceSystemTemplateID, typeID, subtypeID sql.NullString
	var sourceSystemTemplateVersion sql.NullInt64
	var propertiesRaw, blocksRaw []byte
	err := row.Scan(
		&template.ID, &template.WorldID, &sourceSystemTemplateID, &sourceSystemTemplateVersion,
		&template.Name, &typeID, &subtypeID,
		&propertiesRaw, &blocksRaw, &template.Status, &template.CreatedAt,
		&template.UpdatedAt, &template.Version,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return CardTemplate{}, ErrCardTemplateNotFound
	}
	if err != nil {
		return CardTemplate{}, err
	}
	if sourceSystemTemplateID.Valid {
		value := sourceSystemTemplateID.String
		template.SourceSystemTemplateID = &value
	}
	if sourceSystemTemplateVersion.Valid {
		value := int(sourceSystemTemplateVersion.Int64)
		template.SourceSystemTemplateVersion = &value
	}
	if typeID.Valid {
		value := typeID.String
		template.TypeID = &value
	}
	if subtypeID.Valid {
		value := subtypeID.String
		template.SubtypeID = &value
	}
	if len(propertiesRaw) > 0 {
		if err := json.Unmarshal(propertiesRaw, &template.PropertyValues); err != nil {
			return CardTemplate{}, err
		}
	}
	if len(blocksRaw) > 0 {
		if err := json.Unmarshal(blocksRaw, &template.ContentBlocks); err != nil {
			return CardTemplate{}, err
		}
	}
	return cloneCardTemplate(template), nil
}

func mapCardTemplatePostgresError(err error) error {
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		return nil
	}
	switch pqErr.Code {
	case "23505":
		return ErrCardTemplateNameExists
	case "23503":
		return ErrCardTypeNotFound
	default:
		return nil
	}
}

const cardTypeColumns = `id, world_id, system_key, name, subtypes, property_definitions, status, version`

func scanCardType(row rowScanner) (CardType, error) {
	var cardType CardType
	var systemKey sql.NullString
	var subtypesRaw, definitionsRaw []byte
	err := row.Scan(&cardType.ID, &cardType.WorldID, &systemKey, &cardType.Name, &subtypesRaw, &definitionsRaw, &cardType.Status, &cardType.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return CardType{}, ErrCardTypeNotFound
	}
	if err != nil {
		return CardType{}, err
	}
	if systemKey.Valid {
		value := systemKey.String
		cardType.SystemKey = &value
	}
	if len(subtypesRaw) > 0 {
		if err := json.Unmarshal(subtypesRaw, &cardType.Subtypes); err != nil {
			return CardType{}, err
		}
	}
	if len(definitionsRaw) > 0 {
		if err := json.Unmarshal(definitionsRaw, &cardType.PropertyDefinitions); err != nil {
			return CardType{}, err
		}
	}
	return cloneCardType(cardType), nil
}

func mapCardTypePostgresError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrCardTypeNameExists
	}
	return nil
}

func insertCardAudit(ctx context.Context, tx *sql.Tx, audit AuditEntry) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events
		(id, actor_id, account_id, action, changed_fields, world_id, correlation_id, occurred_at, resource_type, resource_id)
		VALUES ($1,$2,NULL,$3,$4,$5,$6,$7,$8,$9)`,
		normalizeID(audit.ID), normalizeID(audit.ActorID), audit.Action,
		pq.Array(audit.ChangedFields), nullableAuditText(audit.WorldID),
		nullableAuditText(audit.CorrelationID), audit.OccurredAt.UTC(),
		nullableAuditText(audit.ResourceType), nullableAuditText(audit.ResourceID))
	return err
}

func nullableAuditText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

var _ Repository = (*PostgresRepository)(nil)
