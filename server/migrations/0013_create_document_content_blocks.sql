-- ROS-010 document content-block schema: one ordered collection of
-- provider-owned blocks per active ROS-009 document. Block payloads are stored
-- as opaque JSONB objects and unknown provider types are preserved unchanged.

CREATE TABLE document_content_state (
    document_id UUID PRIMARY KEY,
    world_id    UUID NOT NULL REFERENCES worlds (id),
    version     INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL,
    CONSTRAINT document_content_state_document_world_fkey
        FOREIGN KEY (document_id, world_id) REFERENCES document_nodes (id, world_id)
);

CREATE TABLE document_content_blocks (
    id             UUID PRIMARY KEY,
    document_id    UUID NOT NULL,
    world_id       UUID NOT NULL REFERENCES worlds (id),
    type           TEXT NOT NULL CHECK (char_length(btrim(type)) BETWEEN 1 AND 160),
    schema_version INTEGER NOT NULL CHECK (schema_version >= 1),
    position       INTEGER NOT NULL CHECK (position >= 0),
    data           JSONB NOT NULL,
    created_by     UUID NOT NULL REFERENCES accounts (id),
    updated_by     UUID NOT NULL REFERENCES accounts (id),
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL,
    CONSTRAINT document_content_blocks_data_object CHECK (jsonb_typeof(data) = 'object'),
    CONSTRAINT document_content_blocks_document_position_unique
        UNIQUE (document_id, position) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT document_content_blocks_document_world_fkey
        FOREIGN KEY (document_id, world_id) REFERENCES document_nodes (id, world_id)
);

CREATE INDEX document_content_blocks_document_idx
    ON document_content_blocks (document_id, position, id);

CREATE TABLE document_content_block_creation_keys (
    world_id        UUID NOT NULL REFERENCES worlds (id),
    actor_id        UUID NOT NULL REFERENCES accounts (id),
    idempotency_key UUID NOT NULL,
    document_id     UUID NOT NULL,
    block_id        UUID NOT NULL,
    request_hash    TEXT NOT NULL CHECK (char_length(request_hash) = 64),
    created_at      TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (world_id, actor_id, idempotency_key),
    CONSTRAINT document_content_block_creation_keys_document_fkey
        FOREIGN KEY (document_id, world_id) REFERENCES document_nodes (id, world_id)
);

-- Content blocks may only target active, document-kind nodes in the same
-- World. Archived documents retain their existing blocks but cannot mutate
-- them because the service and this guard both reject writes.
CREATE FUNCTION enforce_document_content_target() RETURNS trigger AS $$
DECLARE
    node_kind   TEXT;
    node_status TEXT;
    node_world  UUID;
BEGIN
    SELECT kind, status, world_id INTO node_kind, node_status, node_world
    FROM document_nodes
    WHERE id = NEW.document_id;

    IF node_kind IS DISTINCT FROM 'document' THEN
        RAISE EXCEPTION 'content blocks require a document node' USING ERRCODE = '23514';
    END IF;
    IF node_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'content blocks require an active document' USING ERRCODE = '23514';
    END IF;
    IF node_world IS DISTINCT FROM NEW.world_id THEN
        RAISE EXCEPTION 'content block World must match its document' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER document_content_state_target_guard
    BEFORE INSERT OR UPDATE ON document_content_state
    FOR EACH ROW EXECUTE FUNCTION enforce_document_content_target();

CREATE TRIGGER document_content_blocks_target_guard
    BEFORE INSERT OR UPDATE ON document_content_blocks
    FOR EACH ROW EXECUTE FUNCTION enforce_document_content_target();

-- Content-block audit entries retain the document, old/new positions, and
-- collection version while keeping payload contents out of the audit trail.
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS document_id UUID;
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS old_position INTEGER;
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS new_position INTEGER;
ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS collection_version INTEGER;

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
    'media.uploaded', 'media.updated', 'media.deleted', 'media.restored',
    'document_content_block.created', 'document_content_block.updated',
    'document_content_block.reordered', 'document_content_block.deleted'
));

CREATE INDEX audit_events_document_content_idx
    ON audit_events (document_id, resource_type, occurred_at)
    WHERE document_id IS NOT NULL;
