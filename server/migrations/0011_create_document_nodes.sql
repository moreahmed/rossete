CREATE TABLE document_nodes (
    id                   UUID PRIMARY KEY,
    world_id             UUID NOT NULL REFERENCES worlds (id),
    kind                 TEXT NOT NULL CHECK (kind IN ('document', 'folder')),
    name                 TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
    parent_id            UUID,
    position             INTEGER NOT NULL CHECK (position >= 0),
    status               TEXT NOT NULL CHECK (status IN ('active', 'archived')),
    archive_operation_id UUID,
    created_by           UUID NOT NULL REFERENCES accounts (id),
    updated_by           UUID NOT NULL REFERENCES accounts (id),
    created_at           TIMESTAMPTZ NOT NULL,
    updated_at           TIMESTAMPTZ NOT NULL,
    archived_at          TIMESTAMPTZ,
    version              INTEGER NOT NULL CHECK (version >= 1),
    UNIQUE (id, world_id),
    FOREIGN KEY (parent_id, world_id) REFERENCES document_nodes (id, world_id),
    CHECK (parent_id IS DISTINCT FROM id),
    CHECK (
        (status = 'active' AND archived_at IS NULL AND archive_operation_id IS NULL) OR
        (status = 'archived' AND archived_at IS NOT NULL AND archive_operation_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX document_nodes_active_sibling_name_unique
    ON document_nodes (world_id, parent_id, lower(name)) NULLS NOT DISTINCT WHERE status = 'active';
CREATE INDEX document_nodes_listing_idx ON document_nodes (world_id, parent_id, position, id);

CREATE TABLE document_node_creation_keys (
    world_id        UUID NOT NULL REFERENCES worlds (id),
    actor_id        UUID NOT NULL REFERENCES accounts (id),
    idempotency_key UUID NOT NULL,
    document_id     UUID NOT NULL,
    PRIMARY KEY (world_id, actor_id, idempotency_key),
    FOREIGN KEY (document_id, world_id) REFERENCES document_nodes (id, world_id)
);

-- Old Card rows may contain document IDs recorded before this hierarchy
-- existed. Keep those references and enforce the relationship for new links.
ALTER TABLE cards ADD CONSTRAINT cards_parent_document_world_fkey
    FOREIGN KEY (parent_document_id, world_id) REFERENCES document_nodes (id, world_id) NOT VALID;

ALTER TABLE audit_events ADD COLUMN old_parent_id UUID;
ALTER TABLE audit_events ADD COLUMN new_parent_id UUID;
ALTER TABLE audit_events ADD COLUMN operation_id UUID;
ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'account.created', 'account.updated', 'account.activated', 'account.deactivated', 'account.reactivated',
    'world.created', 'world.updated', 'world.deleted', 'world.restored',
    'world.preferences.updated', 'world.preferences.reset',
    'card.created', 'card.updated', 'card.deleted',
    'card_type.created', 'card_type.updated', 'card_type.archived',
    'card_template.created', 'card_template.updated', 'card_template.archived',
    'document.created', 'document.updated', 'document.reordered', 'document.moved',
    'document.archived', 'document.restored'
));
