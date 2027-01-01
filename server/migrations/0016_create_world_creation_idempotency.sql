-- ROS-053: offline-safe World creation replays use a client-generated key
-- scoped to the authenticated account.
CREATE TABLE world_creation_idempotency (
    actor_id         UUID NOT NULL REFERENCES accounts (id),
    idempotency_key  UUID NOT NULL,
    world_id         UUID NOT NULL REFERENCES worlds (id),
    created_at       TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (actor_id, idempotency_key)
);

CREATE INDEX world_creation_idempotency_created_at_idx
    ON world_creation_idempotency (created_at);
