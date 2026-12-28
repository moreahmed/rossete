-- ROS-006 reusable World-scoped Card templates and starter catalog seeding.
-- Templates retain stable IDs and archived rows; active names stay unique per
-- World and Card type.

CREATE TABLE card_templates (
    id                UUID PRIMARY KEY,
    world_id          UUID NOT NULL REFERENCES worlds (id),
    name              TEXT NOT NULL,
    type_id           UUID NOT NULL,
    subtype_id        UUID,
    property_values   JSONB NOT NULL DEFAULT '{}'::jsonb,
    content_blocks    JSONB NOT NULL DEFAULT '[]'::jsonb,
    status            TEXT NOT NULL CHECK (status IN ('active', 'archived')),
    created_at        TIMESTAMPTZ NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL,
    version           INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    CONSTRAINT card_templates_name_valid CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    CONSTRAINT card_templates_property_values_object CHECK (jsonb_typeof(property_values) = 'object'),
    CONSTRAINT card_templates_blocks_array CHECK (jsonb_typeof(content_blocks) = 'array'),
    CONSTRAINT card_templates_type_world_fkey FOREIGN KEY (type_id, world_id)
        REFERENCES card_types (id, world_id),
    CONSTRAINT card_templates_id_world_unique UNIQUE (id, world_id)
);

CREATE UNIQUE INDEX card_templates_active_name_unique
    ON card_templates (world_id, type_id, lower(name))
    WHERE status = 'active';

CREATE INDEX card_templates_listing_idx
    ON card_templates (world_id, status, type_id, lower(name), id);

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
    'card_type.archived',
    'card_template.created',
    'card_template.updated',
    'card_template.archived'
));