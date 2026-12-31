-- ROS-025 World media gallery schema: image assets, upload idempotency, and
-- media audit actions. Media assets are soft-deleted and World-scoped.

CREATE TABLE media_assets (
    id                UUID PRIMARY KEY,
    world_id          UUID NOT NULL REFERENCES worlds (id),
    name              TEXT NOT NULL,
    tags              TEXT[] NOT NULL DEFAULT '{}',
    kind              TEXT NOT NULL CHECK (kind IN ('image')),
    mime_type         TEXT NOT NULL CHECK (mime_type IN ('image/jpeg', 'image/png', 'image/webp', 'image/gif')),
    byte_size         BIGINT NOT NULL CHECK (byte_size > 0),
    width             INTEGER NOT NULL CHECK (width > 0),
    height            INTEGER NOT NULL CHECK (height > 0),
    sha256            TEXT NOT NULL CHECK (char_length(sha256) = 64),
    original_filename TEXT NOT NULL,
    storage_key       TEXT NOT NULL,
    thumbnail_key     TEXT NOT NULL,
    thumbnail_mime_type TEXT NOT NULL CHECK (thumbnail_mime_type IN ('image/jpeg', 'image/png')),
    thumbnail_sha256  TEXT NOT NULL CHECK (char_length(thumbnail_sha256) = 64),
    status            TEXT NOT NULL CHECK (status IN ('active', 'deleted')),
    created_by        UUID NOT NULL REFERENCES accounts (id),
    updated_by        UUID NOT NULL REFERENCES accounts (id),
    created_at        TIMESTAMPTZ NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL,
    deleted_at        TIMESTAMPTZ,
    version           INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    CONSTRAINT media_assets_name_valid CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT media_assets_tags_count CHECK (cardinality(tags) <= 20),
    CONSTRAINT media_assets_deleted_at_consistent CHECK (
        (status = 'deleted' AND deleted_at IS NOT NULL) OR
        (status = 'active' AND deleted_at IS NULL)
    )
);

CREATE INDEX media_assets_listing_idx
    ON media_assets (world_id, status, created_at DESC, id ASC);
CREATE INDEX media_assets_tags_idx
    ON media_assets USING GIN (tags);

CREATE TABLE media_upload_idempotency (
    world_id        UUID NOT NULL REFERENCES worlds (id),
    actor_id        UUID NOT NULL REFERENCES accounts (id),
    idempotency_key UUID NOT NULL,
    asset_id        UUID NOT NULL REFERENCES media_assets (id),
    sha256          TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (world_id, actor_id, idempotency_key)
);

ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'account.created', 'account.updated', 'account.activated', 'account.deactivated', 'account.reactivated',
    'world.created', 'world.updated', 'world.deleted', 'world.restored',
    'world.preferences.updated', 'world.preferences.reset',
    'card.created', 'card.updated', 'card.deleted',
    'card_type.created', 'card_type.updated', 'card_type.archived',
    'card_template.created', 'card_template.updated', 'card_template.archived',
    'document.created', 'document.updated', 'document.reordered', 'document.moved',
    'document.archived', 'document.restored',
    'media.uploaded', 'media.updated', 'media.deleted', 'media.restored'
));
