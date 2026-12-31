-- Published system Card types have one platform-owned row. Historical starter
-- copies keep their World, identifiers, properties, and subtype definitions.
ALTER TABLE card_types ALTER COLUMN world_id DROP NOT NULL;
ALTER TABLE card_types
    ADD CONSTRAINT card_types_system_identity CHECK (world_id IS NOT NULL OR system_key IS NOT NULL),
    ADD COLUMN scope_key TEXT GENERATED ALWAYS AS (COALESCE(world_id::text, 'system')) STORED,
    ADD CONSTRAINT card_types_id_scope_unique UNIQUE (id, scope_key);

CREATE UNIQUE INDEX card_types_global_system_key_unique
    ON card_types (system_key) WHERE world_id IS NULL;

-- A typed Card or World template can refer to its own World's type or to a
-- global type. Keep enforcing the boundary in the database for both cases.
ALTER TABLE cards ADD COLUMN type_scope_key TEXT;
UPDATE cards SET type_scope_key = world_id::text WHERE type_id IS NOT NULL;
ALTER TABLE cards
    DROP CONSTRAINT cards_type_world_fkey,
    ADD CONSTRAINT cards_type_scope_valid CHECK (
        (type_id IS NULL AND type_scope_key IS NULL) OR
        (type_id IS NOT NULL AND type_scope_key IS NOT NULL AND
            type_scope_key IN (world_id::text, 'system'))
    ),
    ADD CONSTRAINT cards_type_scope_fkey FOREIGN KEY (type_id, type_scope_key)
        REFERENCES card_types (id, scope_key);

ALTER TABLE card_templates ADD COLUMN type_scope_key TEXT;
UPDATE card_templates SET type_scope_key = world_id::text WHERE type_id IS NOT NULL;
ALTER TABLE card_templates
    DROP CONSTRAINT card_templates_type_world_fkey,
    ADD CONSTRAINT card_templates_type_scope_valid CHECK (
        (type_id IS NULL AND type_scope_key IS NULL) OR
        (type_id IS NOT NULL AND type_scope_key IS NOT NULL AND
            type_scope_key IN (world_id::text, 'system'))
    ),
    ADD CONSTRAINT card_templates_type_scope_fkey FOREIGN KEY (type_id, type_scope_key)
        REFERENCES card_types (id, scope_key);

ALTER TABLE card_types DROP CONSTRAINT card_types_id_world_unique;
