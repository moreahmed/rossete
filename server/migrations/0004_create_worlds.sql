-- ROS-002 World management schema.
-- Worlds are the canonical shared containers referenced by content features.

CREATE TABLE worlds (
    id                UUID PRIMARY KEY,
    owner_account_id  UUID NOT NULL REFERENCES accounts (id),
    name              TEXT NOT NULL,
    description       TEXT,
    genre             TEXT,
    theme             JSONB NOT NULL DEFAULT '{"colorMode":"system"}'::jsonb,
    status            TEXT NOT NULL CHECK (status IN ('active', 'deleted')),
    created_at        TIMESTAMPTZ NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL,
    deleted_at        TIMESTAMPTZ,
    version           INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    CONSTRAINT worlds_name_valid CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    CONSTRAINT worlds_description_length CHECK (description IS NULL OR char_length(description) <= 2000),
    CONSTRAINT worlds_genre_length CHECK (genre IS NULL OR char_length(genre) <= 100),
    CONSTRAINT worlds_theme_object CHECK (jsonb_typeof(theme) = 'object'),
    CONSTRAINT worlds_deleted_at_consistent CHECK (
        (status = 'deleted' AND deleted_at IS NOT NULL) OR
        (status = 'active' AND deleted_at IS NULL)
    )
);

CREATE INDEX worlds_listing_idx ON worlds (status, updated_at DESC, id ASC);
CREATE INDEX worlds_owner_account_id_idx ON worlds (owner_account_id);

-- Memberships were introduced in ROS-001 without the World table. Roles are
-- the SRS role names; ROS-040/ROS-041 will own their lifecycle management.
ALTER TABLE world_memberships
    ADD CONSTRAINT world_memberships_world_id_fkey
    FOREIGN KEY (world_id) REFERENCES worlds (id);

CREATE INDEX world_memberships_account_id_idx ON world_memberships (account_id, status);

-- World mutations are audited in the shared audit trail. World events have no
-- target account, so account_id must be nullable for those rows.
ALTER TABLE audit_events ALTER COLUMN account_id DROP NOT NULL;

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
    'world.restored'
));

CREATE INDEX audit_events_world_id_idx ON audit_events (world_id, occurred_at);
