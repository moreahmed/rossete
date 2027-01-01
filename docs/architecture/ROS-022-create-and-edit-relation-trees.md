# ROS-022: Create and edit Relation Trees

## Status

Proposed — implementation-ready design, subject to ClickUp discovery reconciliation.

## Source and traceability

- Backlog: ROS-022 — Create and edit Relation Trees (P1), Epic F — Maps, Timelines, Graphs, and Visual Tools.
- SRS: [§8.3 Relation Trees, §18 FR-019 and §21 Architectural Distinctions](../../Rossete_Software_Requirements_Specification.md).
- Dependencies: ROS-004 (Cards) and ROS-015 (explicit Card relationships). The supplied Jira/ClickUp dependency direction is that ROS-022 is blocked by both.
- Related: ROS-021 (Timelines), ROS-023 (World Graph), ROS-024 (Infinite Canvas), ROS-025 (Media Gallery), ROS-053 (save/sync), ROS-054 (revisions).
- Stack: [docs/tech-stack.md](../tech-stack.md) — Svelte 5/SvelteKit, TypeScript, TanStack Query, IndexedDB/Dexie, Go modular monolith, PostgreSQL, Svelte Flow.
- Contract: [docs/contracts/openapi/ROS-022-relation-trees.yaml](../contracts/openapi/ROS-022-relation-trees.yaml).

**Discovery limitation:** The repository was inspected, including the SRS, technical stack, ROS-004/015/021/010 designs and related contracts. The repository root has no README.md at its root. ClickUp discovery could not be completed because its connector reported the daily limit (100/100 calls); the workspace, task comments, parent/subtasks and Jira dependency metadata therefore remain unverified. The feature-specific backlog detail in the supplied ticket and the indexed backlog file were used. No ClickUp task was modified.

## Problem

Creators need to manually compose visual diagrams for family structures, hierarchies and interpersonal relationships. A Relation Tree is a World-owned visual artifact whose nodes, connections, layout, annotations and variants communicate a selected interpretation of the World. A node can reference a canonical Card or exist independently.

Relation Trees are not the canonical relationship database and are not the World Graph:
- ROS-015 stores reusable, explicit relationships between two Cards.
- ROS-022 stores a manually curated diagram and its presentation-specific graph.
- ROS-023 explores the broader network of World information.

A tree must not silently create, edit or delete ROS-015 relationships. A tree edge may optionally reference an existing ROS-015 relationship for traceability, but its label, line style, endpoints and placement remain tree-owned. The relation is never created as a side effect of drawing an edge.

## Goals

- Create, list, view, rename, describe and remove World-scoped Relation Trees.
- Add, move, edit and remove Card-backed or independent nodes.
- Connect nodes using configurable relationship labels and optional icons.
- Support solid, dashed and dotted connections, endpoint repositioning and directional placement.
- Add freehand drawings and text annotations.
- Mark character nodes as alive or deceased without changing their Cards.
- Create and switch between independent variants of the same tree.
- Persist edits, retain drafts on failure/offline, and resolve concurrent edits explicitly.
- Enforce World membership, role capabilities and relevant document permissions.

## Non-goals

- Card CRUD, Card types/properties or canonical relationship CRUD (ROS-004/005/007/015).
- Automatically generating/synchronizing a tree from Cards, mentions, ROS-015 relationships or AI.
- Network exploration, filtering and discovery (ROS-023).
- General-purpose whiteboarding or arbitrary canvas content (ROS-024).
- Real-time concurrent graph editing in this feature's first release; ROS-042/Yjs collaboration is a separate capability.
- Embedding a tree in documents in this feature's first release. This requires a separately agreed tool-block provider contract with ROS-010/011.
- Cross-World Card references or arbitrary external entities.

## Product and architecture decisions

1. **First-class World resource.** A tree has stable identity, metadata and variants. It is neither a Card nor a document nor a ROS-015 relationship.
2. **Variants are independent snapshots.** Each variant owns its own nodes, edges, annotations and viewport. Duplicating a variant creates new graph-element IDs while preserving Card and optional relationship references. Changes never leak between variants.
3. **Two node identity modes.** A node is either Card-backed (`cardId`) or independent (`cardId=null`). Card-backed nodes store presentation overrides only; canonical Card name/type are resolved from ROS-004 on read. Independent nodes require their own label.
4. **Repeated Card appearances are allowed.** A Card may appear multiple times in one variant; each appearance has its own node ID and position.
5. **Explicit detach.** Converting a Card-backed node to independent requires explicit user action and a confirmed label. It does not mutate or delete the Card.
6. **Presentation edges.** An edge connects two different nodes in one variant. It stores a required custom label, optional icon, directed/undirected state, line style, anchors and optional bend points. Parallel edges are allowed; self-edges are not.
7. **Optional canonical relationship reference.** An edge may carry `relationshipId` referencing an existing visible ROS-015 relationship. The referenced relationship must connect the Cards represented by the two endpoint nodes (in either order for undirected relationships). This reference is provenance/navigation only: edge presentation remains tree-owned and editing/removing the edge never changes ROS-015. An unavailable/deleted relationship reference is rendered as unavailable without deleting the edge.
8. **Custom relationship labels.** Labels are tree-local strings (1–100 characters). No global relationship-type catalog is introduced. Icons use the shared icon registry; arbitrary markup is rejected.
9. **Direction and style are independent.** Direction is `directed` or `undirected`; style is `solid`, `dashed` or `dotted`. Neither is inferred from the label.
10. **Authored layout.** Nodes store finite x/y coordinates and optional dimensions. Directional placement commands provide initial positions; users may move nodes freely. Reads never recompute layout.
11. **Endpoint geometry.** Source/target anchors are normalized x/y coordinates in 0..1 relative to the corresponding node. Optional bend points are in variant canvas coordinates. Repositioning an endpoint changes geometry, not edge identity.
12. **Character life status.** `lifeStatus` is null, `alive` or `deceased`, and is valid only for character nodes. It is diagram-specific and never inferred into or written back to a Card property.
13. **Annotations.** Text annotations are bounded plain text. Freehand strokes are bounded point arrays with validated color, width and opacity. No HTML, scripts, event handlers or arbitrary SVG.
14. **Card references are canonical.** Card-backed nodes must refer to active, same-World Cards. Canonical Card name/type changes appear on subsequent reads without rewriting tree data. If a Card becomes deleted or inaccessible, hide its protected summary but preserve the node and reference for safe recovery.
15. **World and document permissions.** Standalone operations require active World membership and the relevant tree capability. A tree opened from a document (if a future provider is registered) would require both document and tree permissions; no document embedding is added here.
16. **Soft removal.** Tree and variant removal are soft deletes. A tree must retain at least one active variant. Removing a node atomically removes its incident edges after explicit confirmation. Deleting an edge/annotation affects only that element.
17. **Atomic graph persistence.** A complete variant graph snapshot is validated and persisted in one transaction with its version and audit/change record. Mutations require the graph's current ETag; stale writes return 412.
18. **Separate concurrency boundaries.** Tree metadata and each variant graph have separate version/ETag boundaries. A metadata rename does not conflict with editing a variant; different variants can be edited independently.
19. **Local-first drafts, server authority.** TanStack Query and IndexedDB/Dexie cache authorized reads and retain pending drafts. Authorization and ETags are rechecked on every online mutation and offline replay.
20. **No stack expansion.** Use the existing Svelte Flow renderer, SvelteKit, TypeScript, TanStack Query, Dexie, Go modular monolith and PostgreSQL. Follow the runtime actually used by the current server (net/http, database/sql/libpq and embedded migrations) rather than migrating to the planned Chi/pgx/sqlc stack as part of this feature.

## Domain model

### RelationTree

| Field | Type | Rules |
|---|---|---|
| id | UUID | Server-generated, immutable |
| worldId | UUID | Immutable owning World |
| name | string | Required, trimmed, 1–200 characters; case-insensitive unique among active trees in the World |
| description | string/null | Maximum 10,000 characters |
| createdBy / updatedBy | UUID | Audit actor |
| createdAt / updatedAt | date-time | Server timestamps |
| deletedAt | date-time/null | Soft-delete timestamp |
| version | integer | Monotonically increasing metadata version |

Tree creation atomically creates one empty initial variant.

### RelationTreeVariant

| Field | Type | Rules |
|---|---|---|
| id | UUID | Server-generated, immutable |
| treeId / worldId | UUID | Owning tree and World |
| name | string | Required, trimmed, 1–120 characters; unique among active variants in a tree |
| description | string/null | Maximum 2,000 characters |
| position | integer | Non-negative display order |
| graphVersion | integer | Monotonically increasing graph version |
| createdAt / updatedAt / deletedAt | date-time | Audit and lifecycle metadata |

### Node

- `id`: UUID stable within the variant.
- `cardId`: UUID/null. When set, it references an active, readable Card in the same World.
- `label`: nullable, max 200 characters. Required for independent nodes; optional override for Card-backed nodes.
- `kind`: `character`, `entity`, `group`, `place` or `other`.
- `description`: nullable plain text, max 2,000 characters.
- `imageMediaId`: nullable reference to an authorized ROS-025 asset in the same World.
- `lifeStatus`: null, `alive` or `deceased`; only valid for `kind=character`.
- `position`: finite x/y canvas coordinates bounded to +/-1,000,000.
- `size`: optional width/height, each greater than zero and at most 2,000.
- `style`: optional validated hex color and shared icon key.

Do not copy Card properties, aliases, or content blocks into a node.

### Edge

- `id`, `sourceNodeId`, `targetNodeId`: UUIDs; endpoints must be distinct nodes in the same variant.
- `label`: required trimmed string, 1–100 characters.
- `icon`: nullable shared icon-registry key, max 100 characters.
- `relationshipId`: nullable ROS-015 relationship ID; optional provenance reference only.
- `direction`: `directed` or `undirected`.
- `lineStyle`: `solid`, `dashed` or `dotted`.
- `sourceAnchor` / `targetAnchor`: normalized x/y in 0..1.
- `bendPoints`: 0–20 finite canvas points.
- `color`: nullable validated six-digit hex color.

### Annotation and viewport

- Text annotation: stable ID, plain text (1–5,000 characters), position, dimensions and optional validated text style.
- Freehand stroke: stable ID, 2–10,000 ordered points, validated color, width 0.5–64 and opacity 0–1.
- Viewport: optional finite x/y and zoom bounded to 0.1–4.0. It is variant-specific presentation state.

All geometry must be finite. Graph limits: 2,000 nodes, 5,000 edges, 2,000 annotations, 5 MiB serialized snapshot. Reject oversized payloads; never truncate.

## API contract

The authoritative OpenAPI contract is [ROS-022-relation-trees.yaml](../contracts/openapi/ROS-022-relation-trees.yaml). Routes use `/api/v1`, bearer authentication and the shared `{ code, message, fieldErrors? }` error envelope.

| Method | Path | Purpose |
|---|---|---|
| GET | `/worlds/{worldId}/relation-trees` | List active trees |
| POST | `/worlds/{worldId}/relation-trees` | Create tree and initial variant |
| GET/PATCH/DELETE | `/worlds/{worldId}/relation-trees/{treeId}` | Read, update metadata, soft-delete |
| GET/POST | `/worlds/{worldId}/relation-trees/{treeId}/variants` | List/create or duplicate variants |
| GET/PATCH/DELETE | `/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}` | Read, update metadata, soft-delete variant |
| GET/PUT | `/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}/graph` | Read or atomically replace graph snapshot |

Lists use opaque cursors, limits 1–100 and stable ordering. Create operations accept an optional Idempotency-Key. Metadata and graph writes require If-Match. The graph PUT is a full snapshot replacement: existing IDs are retained, new elements may omit IDs and receive server IDs, and omitted existing elements are removed. The server validates all references and elements before committing. The response returns the canonical snapshot and new ETag.

When a new node is connected by an edge in the same PUT, the client supplies a temporary UUID for that node so the edge can name its endpoint. The server assigns a canonical node UUID, remaps the edge endpoint in the stored graph and response, and never treats the temporary UUID as an existing element ID.

## Authorization

All operations require an authenticated active account. The server derives membership and capabilities from authoritative services; client role flags are never trusted.

| Operation | Required access |
|---|---|
| List/read tree and variants | Active World membership and `relation_trees.read` |
| Create tree | `relation_trees.create` |
| Update tree/variant/graph | `relation_trees.update` |
| Delete tree/variant | `relation_trees.delete` |
| Add/retarget Card-backed node | Tree update plus Card visibility and applicable Card/document write permission |
| Read Card-backed node summary | Tree read plus referenced Card visibility |
| Add relationshipId to edge | Tree update plus visibility of the ROS-015 relationship and both endpoint Cards |
| Add/replace imageMediaId | Tree update plus ROS-025 asset visibility |

Reuse ROS-002 World membership, ROS-004 Card authorization, ROS-015 relationship visibility and ROS-025 media authorization. A World capability does not override a more restrictive document permission where the Card's applicable context is document-scoped. Missing/inaccessible resources follow existing non-disclosing 404 behavior; authorization dependency failures fail closed with 503.

## Frontend design

### Entry points and lifecycle

Add a Relation Trees tool entry inside the active World workspace. The selected World remains visible in navigation and route context. Provide list/create/open/rename/remove flows with loading, empty and error states. Use one shared Svelte Flow graph editor for each selected variant.

### Tree and variant flows

1. Create a tree with a required name, optional description and initial empty variant.
2. Open the tree and select a variant.
3. Create a blank variant or duplicate an existing one. A duplicate receives new node/edge/annotation IDs while preserving valid Card and relationship references.
4. Rename and reorder variants; soft-remove with confirmation. The final active variant cannot be removed.
5. Rename, describe or soft-remove the tree with confirmation.

### Graph editor

- Use Svelte Flow for node/edge rendering, pan/zoom, selection and custom node/edge components.
- Add Card nodes through the ROS-004 same-World Card picker; display canonical Card name/type and navigate to the Card only when authorized.
- Add independent nodes with label, kind, optional description/image and optional life status.
- Support left/right/above/below/child placement as initial-position commands, then allow free movement.
- Allow repeated appearances of the same Card in a variant.
- Create/edit edges with label, optional icon, optional existing ROS-015 relationship reference, direction, line style, color, anchors and bend points.
- Add text annotations and freehand strokes. Provide local undo/redo for unsaved edits.
- Show alive/deceased only when explicitly set on a character node; never write it to Card properties.
- Provide fit-to-content/reset viewport and an accessible node/edge outline. Do not communicate relationships by color or position alone.

### Persistence and resilience

- Load each graph with its ETag. Maintain a local draft and debounce autosave through the graph PUT operation.
- Show distinct local-pending, saving, saved, offline, unavailable and conflict states.
- Persist edits locally before queuing offline work. On replay, recheck authorization and use the captured ETag.
- On validation, size, network or 503 failure, retain the entire draft and identify invalid elements; never truncate or discard.
- On 412, retain the draft and offer reload/compare/duplicate-as-variant recovery. Never silently overwrite remote changes.
- Refresh tree, variant, Card-summary, relationship-summary and media queries after successful saves.
- Inaccessible Card/media/relationship references render as unavailable without leaking protected names; retain IDs.
- Empty graph states offer a first-node action when authorized.

## Backend design

### Components

- HTTP handlers with strict request/response validation.
- Application services for tree/variant CRUD and graph snapshot replacement.
- Domain validation for node identity, topology, geometry, annotation limits and lifecycle.
- PostgreSQL repositories and migrations following the current server's migration conventions.
- Adapters to ROS-002 authorization, ROS-004 Card resolution, ROS-015 relationship lookup and ROS-025 media authorization.
- Existing audit/change-feed mechanisms and request correlation IDs.

### Persistence

Use relational tables for tree/variant identity and a bounded JSONB graph snapshot, consistent with existing flexible content patterns:
- `relation_trees`: World, metadata, audit, soft deletion and metadata version.
- `relation_tree_variants`: tree/World, name/description/position, graph version, audit and soft deletion.
- `relation_tree_graphs` (or equivalent): variant ID, graph JSONB, updated timestamp/version.

Add active-tree-by-World and active-variant-by-tree/position indexes. Enforce same-World ownership for tree/variant/Card/media references in service validation and database constraints where practical. Graph replacement, graph-version increment, audit and change record commit atomically. Do not create duplicate Card or relationship tables.

### Validation and failure behavior

Validate unique element IDs, valid node references, distinct edge endpoints, relationshipId endpoint correspondence, same-World Card/media references, finite geometry, icon registry keys and all field/count/serialized-size limits. Reject lifeStatus on non-character nodes and reject markup in labels/annotations.

- 400 malformed JSON, UUID or query.
- 401 unauthenticated/inactive account.
- 403 missing operation capability.
- 404 World/tree/variant/Card/media/relationship missing, deleted or not visible.
- 409 duplicate active name or invalid lifecycle transition.
- 412 stale ETag.
- 413 graph snapshot exceeds 5 MiB.
- 422 invalid node/edge/geometry/reference/annotation.
- 428 missing If-Match.
- 429 rate limit; return Retry-After.
- 503 persistence or authorization/Card/media/relationship dependency unavailable.

Empty lists and empty graphs are successful responses. Mutations and audit/change records are atomic. Soft-deleted trees/variants are omitted from ordinary reads; references to deleted Cards do not cascade-delete graph nodes.

## Acceptance criteria mapping

1. **World/workspace context:** World-scoped tool entry, route and APIs; same-World validation.
2. **Create/view/update/removal:** Tree and variant lifecycle plus graph node/edge/annotation editing.
3. **Persistence/reuse:** Canonical graph snapshots; Card IDs resolve to current Card data; optional ROS-015 relationship references remain references rather than copies.
4. **Authorization:** World membership, role capabilities, Card/relationship/media visibility and applicable document permissions.
5. **Failure states:** Empty, invalid, unavailable, offline and conflict states retain user drafts.

## Implementation work packages

### Backend agent

- Add tree/variant/graph schema, migrations, indexes, constraints, soft deletion and version columns.
- Implement tree/variant CRUD, cursor pagination, idempotent creation and ETags.
- Implement graph snapshot validation and atomic replacement for nodes, edges, annotations and viewport.
- Integrate World/role authorization, Card resolution, ROS-015 relationship validation and ROS-025 media authorization.
- Test duplicate names, variant lifecycle, Card/independent node modes, repeated Card nodes, relationship-reference endpoint matching, dangling/self edges, geometry, life status, annotation limits, cross-World references, soft deletion, stale ETags and permissions.

### Frontend agent

- Add World Relation Trees list/create/open/rename/remove flows.
- Build variant list/create/duplicate/rename/reorder/remove.
- Build Svelte Flow editor with Card/independent nodes, placement, edge editing/anchors, text annotations and freehand drawing.
- Implement canonical Card summaries, relationship reference picker and media picker.
- Implement accessible outline, empty/loading/invalid/offline/conflict/unavailable states, local drafts, autosave and recovery.

### Cross-agent contract

Both agents must use [ROS-022-relation-trees.yaml](../contracts/openapi/ROS-022-relation-trees.yaml) as the shared source of truth. Changes to node identity, edge direction/style, anchors, annotations, variant isolation, Card references, relationship references or ETag semantics must be agreed and reflected in both implementations.

## Open boundaries

- Exact `relation_trees.*` capability identifiers must be mapped to the existing authorization vocabulary during implementation; do not invent a parallel permission system.
- This release does not embed Relation Trees in ROS-010 documents. A future embed must register through ROS-011 and must preserve the canonical tree/variant identity rather than copying graph content.
- No automatic relationship synchronization is defined. Any future two-way synchronization between ROS-015 and tree edges requires a separate explicit contract.
- Real-time multi-user graph collaboration is deferred; the initial concurrency model is ETag-based with recoverable local drafts.
