-- ROS-001 super_admin role, audit World context, credential and refresh-session
-- persistence.

ALTER TABLE accounts DROP CONSTRAINT IF EXISTS accounts_platform_role_check;
ALTER TABLE accounts ADD CONSTRAINT accounts_platform_role_check
    CHECK (platform_role IN ('super_admin', 'platform_admin', 'user'));

ALTER TABLE audit_events ADD COLUMN IF NOT EXISTS world_id UUID;

ALTER TABLE audit_events DROP CONSTRAINT IF EXISTS audit_events_action_check;
ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK (action IN (
    'account.created',
    'account.updated',
    'account.deactivated',
    'account.reactivated'
));

CREATE TABLE account_credentials (
    account_id          UUID PRIMARY KEY REFERENCES accounts (id) ON DELETE CASCADE,
    password_hash       TEXT NOT NULL,
    password_changed_at TIMESTAMPTZ,
    failed_login_count  INTEGER NOT NULL DEFAULT 0 CHECK (failed_login_count >= 0),
    locked_until        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE refresh_sessions (
    id                  UUID PRIMARY KEY,
    account_id          UUID NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    refresh_token_hash  TEXT NOT NULL UNIQUE,
    created_at          TIMESTAMPTZ NOT NULL,
    expires_at          TIMESTAMPTZ NOT NULL,
    revoked_at          TIMESTAMPTZ,
    CONSTRAINT refresh_sessions_expiry_after_creation CHECK (expires_at > created_at)
);

CREATE INDEX refresh_sessions_account_id_idx ON refresh_sessions (account_id, created_at);
CREATE INDEX refresh_sessions_active_idx ON refresh_sessions (account_id) WHERE revoked_at IS NULL;
