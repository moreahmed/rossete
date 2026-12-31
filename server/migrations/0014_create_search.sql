-- Derived search data and a durable, transactionally coalesced change queue.
-- Triggers enqueue identifiers only; projection failures never affect saves.
CREATE TABLE search_documents (
    world_id UUID NOT NULL REFERENCES worlds(id),
    resource_kind TEXT NOT NULL CHECK (resource_kind IN ('card','document','folder')),
    resource_id UUID NOT NULL,
    title TEXT NOT NULL,
    aliases TEXT NOT NULL DEFAULT '',
    body_text TEXT NOT NULL DEFAULT '',
    search_vector TSVECTOR NOT NULL,
    source_version BIGINT NOT NULL,
    dependency_version TEXT NOT NULL DEFAULT '',
    source_updated_at TIMESTAMPTZ NOT NULL,
    indexed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (world_id, resource_kind, resource_id)
);
CREATE INDEX search_documents_vector_idx ON search_documents USING GIN(search_vector);
CREATE INDEX search_documents_world_kind_idx ON search_documents(world_id, resource_kind);

CREATE TABLE search_index_outbox (
    resource_kind TEXT NOT NULL CHECK (resource_kind IN ('card','document')),
    resource_id UUID NOT NULL,
    world_id UUID NOT NULL REFERENCES worlds(id),
    queued_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempts INTEGER NOT NULL DEFAULT 0,
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY(resource_kind, resource_id)
);
CREATE INDEX search_index_outbox_available_idx ON search_index_outbox(available_at, queued_at);

CREATE FUNCTION enqueue_search_change() RETURNS trigger AS $$
DECLARE source_row RECORD;
BEGIN
    IF TG_OP = 'DELETE' THEN source_row := OLD; ELSE source_row := NEW; END IF;
    IF TG_TABLE_NAME = 'card_types' THEN
        INSERT INTO search_index_outbox(resource_kind, resource_id, world_id)
        SELECT 'card', id, world_id FROM cards WHERE type_id = source_row.id
        ON CONFLICT(resource_kind, resource_id) DO UPDATE SET queued_at=now(), available_at=now(), attempts=0;
    ELSIF TG_TABLE_NAME IN ('document_content_blocks','document_content_state') THEN
        INSERT INTO search_index_outbox(resource_kind, resource_id, world_id)
        VALUES ('document', source_row.document_id, source_row.world_id)
        ON CONFLICT(resource_kind, resource_id) DO UPDATE SET queued_at=now(), available_at=now(), attempts=0;
    ELSE
        INSERT INTO search_index_outbox(resource_kind, resource_id, world_id)
        VALUES (CASE WHEN TG_TABLE_NAME = 'cards' THEN 'card' ELSE 'document' END, source_row.id, source_row.world_id)
        ON CONFLICT(resource_kind, resource_id) DO UPDATE SET queued_at=now(), available_at=now(), attempts=0;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER cards_search_change AFTER INSERT OR UPDATE OR DELETE ON cards FOR EACH ROW EXECUTE FUNCTION enqueue_search_change();
CREATE TRIGGER card_types_search_change AFTER UPDATE ON card_types FOR EACH ROW EXECUTE FUNCTION enqueue_search_change();
CREATE TRIGGER documents_search_change AFTER INSERT OR UPDATE OR DELETE ON document_nodes FOR EACH ROW EXECUTE FUNCTION enqueue_search_change();
CREATE TRIGGER content_blocks_search_change AFTER INSERT OR UPDATE OR DELETE ON document_content_blocks FOR EACH ROW EXECUTE FUNCTION enqueue_search_change();
CREATE TRIGGER content_state_search_change AFTER INSERT OR UPDATE OR DELETE ON document_content_state FOR EACH ROW EXECUTE FUNCTION enqueue_search_change();

INSERT INTO search_index_outbox(resource_kind,resource_id,world_id) SELECT 'card',id,world_id FROM cards;
INSERT INTO search_index_outbox(resource_kind,resource_id,world_id) SELECT 'document',id,world_id FROM document_nodes;
