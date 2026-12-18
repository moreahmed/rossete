-- ROS-001 user account administration schema.
-- Canonical PostgreSQL schema for persistent account administration.

CREATE TABLE accounts (
    id              UUID PRIMARY KEY,
    email           TEXT NOT NULL,
    display_name    TEXT NOT NULL,
    avatar_url      TEXT,
    status          TEXT NOT NULL CHECK (status IN ('pending', 'active', 'deactivated')),
    platform_role   TEXT NOT NULL CHECK (platform_role IN ('super_admin', 'platform_admin', 'user')),
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    deactivated_at  TIMESTAMPTZ,
    version         INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    CONSTRAINT accounts_email_normalized CHECK (email = lower(btrim(email))),
    CONSTRAINT accounts_deactivated_at_consistent CHECK (
        (status = 'deactivated' AND deactivated_at IS NOT NULL) OR
        (status <> 'deactivated' AND deactivated_at IS NULL)
    )
);

CREATE UNIQUE INDEX accounts_email_unique ON accounts (email);

CREATE TABLE audit_events (
    id              UUID PRIMARY KEY,
    actor_id        UUID NOT NULL,
    account_id      UUID NOT NULL REFERENCES accounts (id),
    action          TEXT NOT NULL CHECK (action IN (
                        'account.created',
                        'account.updated',
                        'account.deactivated',
                        'account.reactivated'
                    )),
    changed_fields  TEXT[] NOT NULL DEFAULT '{}',
    world_id        UUID,
    reason          TEXT,
    correlation_id  TEXT,
    occurred_at     TIMESTAMPTZ NOT NULL
);

CREATE INDEX audit_events_account_id_idx ON audit_events (account_id, occurred_at);

-- World memberships intentionally remain separate from the account aggregate.
CREATE TABLE world_memberships (
    world_id        UUID NOT NULL,
    account_id      UUID NOT NULL REFERENCES accounts (id),
    role_id         TEXT NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('invited', 'active', 'removed')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (world_id, account_id)
);
