-- ROS-004 Card CRUD, Card type management, idempotent creation, and audit schema.
-- Cards are canonical World-scoped entities; deletion is a soft tombstone and
-- references are intentionally not cascaded.

CREATE TABLE card_types (
    id                    UUID PRIMARY KEY,
    world_id              UUID NOT NULL REFERENCES worlds (id),
    name                  TEXT NOT NULL,
    subtypes              JSONB NOT NULL DEFAULT '[]'::jsonb,
    property_definitions  JSONB NOT NULL DEFAULT '[]'::jsonb,
    status                TEXT NOT NULL CHECK (status IN ('active', 'archived')),
    created_at            TIMESTAMPTZ NOT NULL,
    updated_at            TIMESTAMPTZ NOT NULL,
    version               INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    CONSTRAINT card_types_name_valid CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    CONSTRAINT card_types_subtypes_array CHECK (jsonb_typeof(subtypes) = 'array'),
    CONSTRAINT card_types_definitions_array CHECK (jsonb_typeof(property_definitions) = 'array'),
    CONSTRAINT card_types_id_world_unique UNIQUE (id, world_id)
);

CREATE UNIQUE INDEX card_types_world_name_unique
    ON card_types (world_id, lower(name));
CREATE INDEX card_types_listing_idx
    ON card_types (world_id, status, lower(name), id);

CREATE TABLE cards (
    id                   UUID PRIMARY KEY,
    world_id             UUID NOT NULL REFERENCES worlds (id),
    parent_document_id   UUID,
    name                 TEXT NOT NULL,
    aliases              JSONB NOT NULL DEFAULT '[]'::jsonb,
    type_id              UUID NOT NULL,
    subtype_id           UUID,
    cover_image          JSONB,
    properties           JSONB NOT NULL DEFAULT '{}'::jsonb,
    content_blocks       JSONB NOT NULL DEFAULT '[]'::jsonb,
    status               TEXT NOT NULL CHECK (status IN ('active', 'deleted')),
    created_by           UUID NOT NULL REFERENCES accounts (id),
    updated_by           UUID NOT NULL REFERENCES accounts (id),
    created_at           TIMESTAMPTZ NOT NULL,
    updated_at           TIMESTAMPTZ NOT NULL,
    deleted_at           TIMESTAMPTZ,
    version              INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    CONSTRAINT cards_type_world_fkey FOREIGN KEY (type_id, world_id)
        REFERENCES card_types (id, world_id),
    CONSTRAINT cards_name_valid CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT cards_aliases_array CHECK (jsonb_typeof(aliases) = 'array'),
    CONSTRAINT cards_properties_object CHECK (jsonb_typeof(properties) = 'object'),
    CONSTRAINT cards_blocks_array CHECK (jsonb_typeof(content_blocks) = 'array'),
    CONSTRAINT cards_cover_image_object CHECK (cover_image IS NULL OR jsonb_typeof(cover_image) = 'object'),
    CONSTRAINT cards_deleted_at_consistent CHECK (
        (status = 'deleted' AND deleted_at IS NOT NULL) OR
        (status = 'active' AND deleted_at IS NULL)
    )
);

CREATE INDEX cards_listing_idx
    ON cards (world_id, status, updated_at DESC, id ASC);
CREATE INDEX cards_type_idx
    ON cards (world_id, type_id, status);
CREATE INDEX cards_parent_document_idx
    ON cards (world_id, parent_document_id);

-- Offline create retries use a client-generated key scoped to caller and World.
CREATE TABLE card_creation_idempotency (
    world_id         UUID NOT NULL REFERENCES worlds (id),
    actor_id         UUID NOT NULL REFERENCES accounts (id),
    idempotency_key  UUID NOT NULL,
    card_id          UUID NOT NULL REFERENCES cards (id),
    created_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (world_id, actor_id, idempotency_key)
);

CREATE INDEX card_creation_idempotency_created_at_idx
    ON card_creation_idempotency (created_at);

-- Card and Card-type audit entries identify their subject resource in addition
-- to the World context and changed field names.
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS resource_type TEXT;
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS resource_id UUID;

ALTER TABLE audit_events DROP CONSTRAINT IF EXISTS audit_events_action_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'account.created',
    'account.updated',
    'account.activated',
    'account.deactivated',
    'account.reactivated',
    'world.created',
    'world.updated',
    'world.deleted',
    'world.restored',
    'world.preferences.updated',
    'world.preferences.reset',
    'card.created',
    'card.updated',
    'card.deleted',
    'card_type.created',
    'card_type.updated',
    'card_type.archived'
));

CREATE INDEX audit_events_resource_idx
    ON audit_events (resource_type, resource_id, occurred_at);
