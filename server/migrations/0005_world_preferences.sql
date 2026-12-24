-- ROS-003 World preference and workspace appearance schema.
-- Preferences live on the World aggregate and share its version for optimistic
-- concurrency. Existing Worlds are initialized with the documented defaults.

ALTER TABLE worlds
    ADD COLUMN IF NOT EXISTS preferences JSONB NOT NULL DEFAULT
        '{"ai":{"assistantEnabled":true,"entityDetectionEnabled":true,"autoLinkingEnabled":true},"appearance":{"colorMode":"system","accentColor":null}}'::jsonb;

ALTER TABLE worlds
    ADD COLUMN IF NOT EXISTS preferences_updated_at TIMESTAMPTZ;

UPDATE worlds
SET preferences_updated_at = updated_at
WHERE preferences_updated_at IS NULL;

ALTER TABLE worlds
    ALTER COLUMN preferences_updated_at SET NOT NULL;

ALTER TABLE worlds
    ALTER COLUMN preferences_updated_at SET DEFAULT now();

ALTER TABLE worlds
    DROP CONSTRAINT IF EXISTS worlds_preferences_valid;

ALTER TABLE worlds
    ADD CONSTRAINT worlds_preferences_valid CHECK (
        jsonb_typeof(preferences) = 'object'
        AND preferences ?& ARRAY['ai', 'appearance']
        AND preferences - 'ai' - 'appearance' = '{}'::jsonb
        AND jsonb_typeof(preferences -> 'ai') = 'object'
        AND (preferences -> 'ai') ?& ARRAY['assistantEnabled', 'entityDetectionEnabled', 'autoLinkingEnabled']
        AND (preferences -> 'ai') - 'assistantEnabled' - 'entityDetectionEnabled' - 'autoLinkingEnabled' = '{}'::jsonb
        AND jsonb_typeof(preferences -> 'ai' -> 'assistantEnabled') = 'boolean'
        AND jsonb_typeof(preferences -> 'ai' -> 'entityDetectionEnabled') = 'boolean'
        AND jsonb_typeof(preferences -> 'ai' -> 'autoLinkingEnabled') = 'boolean'
        AND jsonb_typeof(preferences -> 'appearance') = 'object'
        AND (preferences -> 'appearance') ?& ARRAY['colorMode', 'accentColor']
        AND (preferences -> 'appearance') - 'colorMode' - 'accentColor' = '{}'::jsonb
        AND jsonb_typeof(preferences -> 'appearance' -> 'colorMode') = 'string'
        AND (preferences -> 'appearance' ->> 'colorMode') IN ('light', 'dark', 'system')
        AND (
            jsonb_typeof(preferences -> 'appearance' -> 'accentColor') = 'null'
            OR (
                jsonb_typeof(preferences -> 'appearance' -> 'accentColor') = 'string'
                AND (preferences -> 'appearance' ->> 'accentColor') ~ '^#[0-9A-Fa-f]{6}$'
            )
        )
    );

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
    'world.preferences.reset'
));
