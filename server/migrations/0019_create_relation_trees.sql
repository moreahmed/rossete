CREATE TABLE relation_trees (
  id UUID PRIMARY KEY,
  world_id UUID NOT NULL REFERENCES worlds(id),
  name TEXT NOT NULL,
  description TEXT,
  created_by UUID NOT NULL,
  updated_by UUID NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at TIMESTAMPTZ,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  UNIQUE (world_id, id)
);
CREATE UNIQUE INDEX relation_trees_active_name ON relation_trees(world_id, lower(btrim(name))) WHERE deleted_at IS NULL;
CREATE INDEX relation_trees_active_world ON relation_trees(world_id, id) WHERE deleted_at IS NULL;

CREATE TABLE relation_tree_variants (
  id UUID PRIMARY KEY,
  tree_id UUID NOT NULL,
  world_id UUID NOT NULL,
  name TEXT NOT NULL,
  description TEXT,
  position INTEGER NOT NULL CHECK (position >= 0),
  graph_version INTEGER NOT NULL DEFAULT 1 CHECK (graph_version >= 1),
  metadata_version INTEGER NOT NULL DEFAULT 1 CHECK (metadata_version >= 1),
  created_by UUID NOT NULL,
  updated_by UUID NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at TIMESTAMPTZ,
  FOREIGN KEY (world_id, tree_id) REFERENCES relation_trees(world_id, id),
  UNIQUE (world_id, tree_id, id)
);
CREATE UNIQUE INDEX relation_tree_variants_active_name ON relation_tree_variants(tree_id, lower(btrim(name))) WHERE deleted_at IS NULL;
CREATE INDEX relation_tree_variants_active_position ON relation_tree_variants(tree_id, position, id) WHERE deleted_at IS NULL;

CREATE TABLE relation_tree_graphs (
  variant_id UUID PRIMARY KEY REFERENCES relation_tree_variants(id),
  graph JSONB NOT NULL DEFAULT '{"nodes":[],"edges":[],"annotations":[],"viewport":null}'::jsonb,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE relation_tree_creation_keys (
  world_id UUID NOT NULL REFERENCES worlds(id),
  actor_id UUID NOT NULL REFERENCES accounts(id),
  key UUID NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('tree','variant')),
  request JSONB NOT NULL,
  response JSONB NOT NULL,
  PRIMARY KEY(world_id,actor_id,key)
);

DO $$
DECLARE expression TEXT;
BEGIN
 SELECT pg_get_expr(conbin,conrelid) INTO expression FROM pg_constraint WHERE conrelid='audit_events'::regclass AND conname='audit_events_action_check';
 ALTER TABLE audit_events DROP CONSTRAINT audit_events_action_check;
 EXECUTE 'ALTER TABLE audit_events ADD CONSTRAINT audit_events_action_check CHECK ((' || expression || ') OR action IN (''relation_tree.created'',''relation_tree.updated'',''relation_tree.deleted'',''relation_tree_variant.created'',''relation_tree_variant.updated'',''relation_tree_variant.deleted'',''relation_tree_graph.updated''))';
END $$;
