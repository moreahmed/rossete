ALTER TABLE cards ADD CONSTRAINT cards_world_id_id_unique UNIQUE (world_id, id);

CREATE TABLE card_relationships (
    id UUID PRIMARY KEY,
    world_id UUID NOT NULL REFERENCES worlds(id),
    source_card_id UUID NOT NULL,
    target_card_id UUID NOT NULL,
    type TEXT NOT NULL CHECK (char_length(btrim(type)) BETWEEN 1 AND 100),
    direction TEXT NOT NULL CHECK (direction IN ('directed', 'undirected')),
    description TEXT CHECK (char_length(description) <= 2000),
    created_by UUID NOT NULL REFERENCES accounts(id),
    updated_by UUID NOT NULL REFERENCES accounts(id),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    FOREIGN KEY (world_id, source_card_id) REFERENCES cards(world_id, id),
    FOREIGN KEY (world_id, target_card_id) REFERENCES cards(world_id, id),
    CHECK (source_card_id <> target_card_id)
);
CREATE UNIQUE INDEX card_relationships_directed_unique ON card_relationships
    (world_id, source_card_id, target_card_id, lower(btrim(type)))
    WHERE deleted_at IS NULL AND direction = 'directed';
CREATE UNIQUE INDEX card_relationships_undirected_unique ON card_relationships
    (world_id, least(source_card_id,target_card_id), greatest(source_card_id,target_card_id), lower(btrim(type)))
    WHERE deleted_at IS NULL AND direction = 'undirected';
CREATE INDEX card_relationships_outgoing_idx ON card_relationships(world_id,source_card_id,updated_at DESC,id ASC) WHERE deleted_at IS NULL;
CREATE INDEX card_relationships_incoming_idx ON card_relationships(world_id,target_card_id,updated_at DESC,id ASC) WHERE deleted_at IS NULL;

CREATE TABLE card_relationship_creation_idempotency (
    world_id UUID NOT NULL REFERENCES worlds(id),
    actor_id UUID NOT NULL REFERENCES accounts(id),
    idempotency_key UUID NOT NULL,
    request JSONB NOT NULL,
    response JSONB NOT NULL,
    PRIMARY KEY(world_id,actor_id,idempotency_key)
);

ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'account.created', 'account.updated', 'account.activated', 'account.deactivated', 'account.reactivated',
    'world.created', 'world.updated', 'world.deleted', 'world.restored',
    'world.preferences.updated', 'world.preferences.reset',
    'card.created', 'card.updated', 'card.deleted',
    'card_type.created', 'card_type.updated', 'card_type.archived',
    'card_template.created', 'card_template.updated', 'card_template.archived',
    'document.created', 'document.updated', 'document.reordered', 'document.moved', 'document.archived', 'document.restored',
    'media.uploaded', 'media.updated', 'media.deleted', 'media.restored',
    'document_content_block.created', 'document_content_block.updated', 'document_content_block.reordered', 'document_content_block.deleted',
    'card_relationship.created', 'card_relationship.updated', 'card_relationship.deleted'
));
