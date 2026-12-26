-- ROS-005: archived Card type names are reusable; active names stay unique per World.
DROP INDEX IF EXISTS card_types_world_name_unique;

CREATE UNIQUE INDEX card_types_world_name_unique
    ON card_types (world_id, lower(name))
    WHERE status = 'active';
