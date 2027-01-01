CREATE TABLE timelines (
 id UUID PRIMARY KEY, world_id UUID NOT NULL REFERENCES worlds(id), name TEXT NOT NULL,
 description TEXT, time_mode TEXT NOT NULL CHECK(time_mode IN ('linear','cyclical')),
 calendar JSONB NOT NULL, created_by UUID NOT NULL REFERENCES accounts(id), updated_by UUID NOT NULL REFERENCES accounts(id),
 created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, deleted_at TIMESTAMPTZ,
 version INTEGER NOT NULL CHECK(version>=1), UNIQUE(world_id,id), CHECK(char_length(btrim(name)) BETWEEN 1 AND 200)
);
CREATE UNIQUE INDEX timelines_name_unique ON timelines(world_id,lower(btrim(name))) WHERE deleted_at IS NULL;
CREATE INDEX timelines_world_active ON timelines(world_id,id) WHERE deleted_at IS NULL;
CREATE TABLE timeline_eras (
 id UUID PRIMARY KEY, world_id UUID NOT NULL, timeline_id UUID NOT NULL,
 name TEXT NOT NULL, normalized_name TEXT NOT NULL, start_year INTEGER NOT NULL CHECK(start_year>=-999999),
 end_year INTEGER NOT NULL CHECK(end_year<=999999 AND end_year>=start_year), suffix TEXT,
 position INTEGER NOT NULL CHECK(position>=0), UNIQUE(world_id,timeline_id,id), UNIQUE(timeline_id,normalized_name), UNIQUE(timeline_id,position),
 FOREIGN KEY(world_id,timeline_id) REFERENCES timelines(world_id,id)
);
ALTER TABLE media_assets ADD CONSTRAINT media_assets_world_id_id_unique UNIQUE(world_id,id);
CREATE TABLE timeline_entries (
 id UUID PRIMARY KEY, world_id UUID NOT NULL, timeline_id UUID NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('age','event')), name TEXT NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 200),
 description TEXT, image_media_id UUID, color TEXT CHECK(color ~ '^#[0-9A-Fa-f]{6}$'), icon TEXT,
 display_order INTEGER NOT NULL DEFAULT 0 CHECK(display_order>=0), date JSONB, start_date JSONB, end_date JSONB,
 sort_key BIGINT[] NOT NULL, created_by UUID NOT NULL REFERENCES accounts(id), updated_by UUID NOT NULL REFERENCES accounts(id),
 created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, deleted_at TIMESTAMPTZ,
 version INTEGER NOT NULL CHECK(version>=1), UNIQUE(world_id,timeline_id,id),
 FOREIGN KEY(world_id,timeline_id) REFERENCES timelines(world_id,id),
 FOREIGN KEY(world_id,image_media_id) REFERENCES media_assets(world_id,id),
 CHECK((kind='event' AND date IS NOT NULL AND start_date IS NULL AND end_date IS NULL) OR (kind='age' AND date IS NULL AND start_date IS NOT NULL AND end_date IS NOT NULL))
);
CREATE INDEX timeline_entries_chronology ON timeline_entries(world_id,timeline_id,sort_key,display_order,id) WHERE deleted_at IS NULL;
CREATE TABLE timeline_entry_cards (
 world_id UUID NOT NULL, timeline_id UUID NOT NULL, entry_id UUID NOT NULL, card_id UUID NOT NULL,
 PRIMARY KEY(entry_id,card_id), FOREIGN KEY(world_id,timeline_id,entry_id) REFERENCES timeline_entries(world_id,timeline_id,id),
 FOREIGN KEY(world_id,card_id) REFERENCES cards(world_id,id)
);
CREATE TABLE world_calendar_presets (
 id UUID PRIMARY KEY, world_id UUID NOT NULL REFERENCES worlds(id), name TEXT NOT NULL, normalized_name TEXT NOT NULL,
 calendar JSONB NOT NULL, version INTEGER NOT NULL CHECK(version>=1), deleted_at TIMESTAMPTZ,
 created_by UUID NOT NULL REFERENCES accounts(id), updated_by UUID NOT NULL REFERENCES accounts(id)
);
CREATE UNIQUE INDEX world_calendar_presets_active_name ON world_calendar_presets(world_id,normalized_name) WHERE deleted_at IS NULL;
CREATE TABLE timeline_creation_keys (
 world_id UUID NOT NULL REFERENCES worlds(id), actor_id UUID NOT NULL REFERENCES accounts(id), key UUID NOT NULL,
 scope TEXT NOT NULL, request JSONB NOT NULL, response JSONB NOT NULL, version INTEGER NOT NULL,
 PRIMARY KEY(world_id,actor_id,key)
);
-- Timeline audit actions extend the shared bounded action list without dropping earlier feature actions.
DO $$ DECLARE expression TEXT; BEGIN
 SELECT pg_get_expr(conbin,conrelid) INTO expression FROM pg_constraint WHERE conrelid='audit_events'::regclass AND conname='audit_events_action_check';
 ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;
 EXECUTE 'ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK ((' || expression || ') OR action IN (''timeline.created'',''timeline.updated'',''timeline.deleted'',''timeline_entry.created'',''timeline_entry.updated'',''timeline_entry.deleted'',''calendar_preset.created'',''calendar_preset.updated'',''calendar_preset.deleted''))';
END $$;
