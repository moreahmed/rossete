-- ROS-004/ROS-006: first-class untyped Cards, stable built-in Card type keys,
-- nullable custom-template type references, and immutable duplication
-- provenance. Global system templates live in the versioned platform catalog
-- and intentionally have no World foreign keys or per-World copies.

-- Stable platform key for built-in system Card types; custom types stay NULL.
ALTER TABLE card_types ADD COLUMN IF NOT EXISTS system_key TEXT;
ALTER TABLE card_types DROP CONSTRAINT IF EXISTS card_types_system_key_valid;
ALTER TABLE card_types ADD CONSTRAINT card_types_system_key_valid CHECK (
    system_key IS NULL OR char_length(btrim(system_key)) BETWEEN 1 AND 120
);

-- Backfill stable keys for starter types already present in existing Worlds.
UPDATE card_types
SET system_key = CASE lower(btrim(name))
    WHEN 'character' THEN 'character'
    WHEN 'ecology' THEN 'ecology'
    WHEN 'event' THEN 'event'
    WHEN 'faction' THEN 'faction'
    WHEN 'item' THEN 'item'
    WHEN 'location' THEN 'location'
    WHEN 'lore' THEN 'lore'
    WHEN 'species' THEN 'species'
END
WHERE system_key IS NULL
  AND lower(btrim(name)) IN ('character', 'ecology', 'event', 'faction', 'item', 'location', 'lore', 'species');

CREATE INDEX IF NOT EXISTS card_types_system_key_idx
    ON card_types (world_id, system_key, status);

-- Cards may be untyped (type_id NULL). Untyped Cards carry no subtype or
-- properties; the composite World/type foreign key still applies when typed.
ALTER TABLE cards ALTER COLUMN type_id DROP NOT NULL;
ALTER TABLE cards DROP CONSTRAINT IF EXISTS cards_untyped_consistent;
ALTER TABLE cards ADD CONSTRAINT cards_untyped_consistent CHECK (
    type_id IS NOT NULL OR (subtype_id IS NULL AND properties = '{}'::jsonb)
);

-- World custom templates may be untyped and record immutable provenance when
-- duplicated from a system template.
ALTER TABLE card_templates ALTER COLUMN type_id DROP NOT NULL;
ALTER TABLE card_templates ADD COLUMN IF NOT EXISTS source_system_template_id UUID;
ALTER TABLE card_templates ADD COLUMN IF NOT EXISTS source_system_template_version INTEGER;

ALTER TABLE card_templates DROP CONSTRAINT IF EXISTS card_templates_untyped_consistent;
ALTER TABLE card_templates ADD CONSTRAINT card_templates_untyped_consistent CHECK (
    type_id IS NOT NULL OR (subtype_id IS NULL AND property_values = '{}'::jsonb)
);
ALTER TABLE card_templates DROP CONSTRAINT IF EXISTS card_templates_source_provenance_consistent;
ALTER TABLE card_templates ADD CONSTRAINT card_templates_source_provenance_consistent CHECK (
    (source_system_template_id IS NULL AND source_system_template_version IS NULL) OR
    (source_system_template_id IS NOT NULL AND source_system_template_version IS NOT NULL AND source_system_template_version >= 1)
);

-- Active custom-template names stay unique per World and type scope, including
-- the untyped scope where type_id IS NULL (NULLs are distinct in a plain
-- composite unique index, so untyped uniqueness needs a partial index).
DROP INDEX IF EXISTS card_templates_active_name_unique;
CREATE UNIQUE INDEX card_templates_active_typed_name_unique
    ON card_templates (world_id, type_id, lower(name))
    WHERE status = 'active' AND type_id IS NOT NULL;
CREATE UNIQUE INDEX card_templates_active_untyped_name_unique
    ON card_templates (world_id, lower(name))
    WHERE status = 'active' AND type_id IS NULL;

CREATE INDEX card_templates_listing_idx_v2
    ON card_templates (world_id, status, type_id, lower(name), id);
DROP INDEX IF EXISTS card_templates_listing_idx;
ALTER INDEX card_templates_listing_idx_v2 RENAME TO card_templates_listing_idx;
