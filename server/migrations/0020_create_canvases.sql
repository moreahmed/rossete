CREATE TABLE canvases (
    id UUID PRIMARY KEY,
    world_id UUID NOT NULL REFERENCES worlds(id),
    name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
    description TEXT CHECK (description IS NULL OR char_length(description) <= 10000),
    created_by UUID NOT NULL REFERENCES accounts(id),
    updated_by UUID NOT NULL REFERENCES accounts(id),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    deleted_at TIMESTAMPTZ,
    metadata_version INTEGER NOT NULL CHECK (metadata_version >= 1),
    scene_version INTEGER NOT NULL CHECK (scene_version >= 1),
    UNIQUE (world_id, id)
);

CREATE UNIQUE INDEX canvases_active_name_unique
    ON canvases (world_id, lower(btrim(name))) WHERE deleted_at IS NULL;
CREATE INDEX canvases_world_active_updated
    ON canvases (world_id, updated_at DESC, id) WHERE deleted_at IS NULL;

CREATE TABLE canvas_scenes (
    world_id UUID NOT NULL,
    canvas_id UUID NOT NULL,
    schema_version INTEGER NOT NULL CHECK (schema_version >= 1),
    scene_json JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (canvas_id),
    FOREIGN KEY (world_id, canvas_id) REFERENCES canvases(world_id, id) ON DELETE CASCADE
);

CREATE TABLE canvas_creation_keys (
    world_id UUID NOT NULL REFERENCES worlds(id),
    actor_id UUID NOT NULL REFERENCES accounts(id),
    key UUID NOT NULL,
    request JSONB NOT NULL,
    canvas_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (world_id, actor_id, key),
    FOREIGN KEY (world_id, canvas_id) REFERENCES canvases(world_id, id) ON DELETE CASCADE
);

DO $$ DECLARE expression TEXT; BEGIN
 SELECT pg_get_expr(conbin,conrelid) INTO expression FROM pg_constraint WHERE conrelid='audit_events'::regclass AND conname='audit_events_action_check';
 ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;
 EXECUTE 'ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK ((' || expression || ') OR action IN (''canvas.created'',''canvas.updated'',''canvas.archived'',''canvas.restored'',''canvas.scene_updated''))';
END $$;
