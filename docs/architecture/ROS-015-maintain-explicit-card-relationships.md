# ROS-015: Maintain explicit relationships between Cards

## Status
Implemented in the frontend and backend. Live PostgreSQL verification requires `ROSSETE_TEST_DATABASE_URL`.

## Source and traceability
- ClickUp: [ROS-015 — Maintain explicit relationships between Cards](https://app.clickup.com/t/124ebdj9kxn), Wisteria → Rossete → Development; priority High; status To do.
- SRS: §§4.2, 4.4, 6, 8.3, 8.4 and 21.
- ClickUp blockers: ROS-004 (Cards), ROS-005 (Card types/subtypes), ROS-007 (Card properties).
- Related: ROS-008, ROS-012, ROS-013 and ROS-014.
- Stack: docs/tech-stack.md — Svelte 5/SvelteKit, TypeScript, TanStack Query, IndexedDB/Dexie, Go/Chi, PostgreSQL/pgx/sqlc.
- Contract: docs/contracts/openapi/ROS-015-card-relationships.yaml.

The task contains the generic acceptance criteria, SRS references and three blockers. It has no subtasks or linked tasks. The workspace hierarchy confirms the Rossete Development list. The repository root README could not be retrieved at the configured path; the SRS, technical stack and relevant architecture/contracts were inspected.

## Problem
Cards need explicit, durable relationships independent of prose mentions and individual property values. Creators must be able to connect two Cards, describe the connection, inspect it from either endpoint, update it and remove it. Relationships become shared World data for authorized consumers.

A relationship is not:
- a Card-reference property value (ROS-007);
- a manual or automatic document mention (ROS-012/013);
- an entity-detection suggestion (ROS-014);
- a Relation Tree or World Graph's presentation-specific nodes, layout, variants or annotations.

## Goals
- CRUD explicit relationships between two Cards in the same World.
- Support directed and undirected relationships.
- Store a user-defined relationship label/type and optional description.
- Discover relationships from either endpoint without mirrored records.
- Enforce World membership, endpoint visibility, document permissions and role capabilities.
- Persist in PostgreSQL for consistent use by authorized consumers.
- Preserve relationship integrity through Card rename, type change, soft deletion and restoration.
- Reuse the existing stack and modular monolith.

## Non-goals
- Card property definitions/values, mentions, entity detection or AI inference.
- Automatically deriving relationships from properties, mentions or prose.
- Relation Tree/World Graph editing, layout, filtering, variants or automatic synchronization.
- Cross-World links, non-Card endpoints, notifications or subscriptions.
- A managed relationship-type catalog or ontology editor.

## Product and architecture decisions
1. Relationships are first-class World-scoped records in a dedicated relational table, not embedded in either Card's JSONB properties. This enables reverse lookup, constraints, authorization, audit and graph queries.
2. One record represents one connection. Directed edges preserve source/target orientation. Undirected edges are symmetric and are returned from either endpoint without a mirrored row.
3. Relationship type is a required, trimmed, user-defined label (1–100 characters), e.g. “parent of”, “member of”, “located in” or “rival of”. No relationship-type catalog CRUD is introduced.
4. Direction is explicit: directed or undirected. It is never inferred from the label. The server canonicalizes endpoint ordering for undirected uniqueness.
5. Self-links are invalid. Duplicate active relationships with the same World, canonical endpoints, normalized label and direction return 409. Different labels between the same Cards are allowed.
6. Both endpoints must belong to the path World, be active and readable when a relationship is created or retargeted. Cross-World/inaccessible targets are handled without disclosing existence.
7. Reads require visibility of both endpoint Cards. Mutations require the existing Card update/relationship-management capability and write permission for both endpoint document contexts. Reuse canonical World/document authorization services; never trust client roles.
8. A relationship remains stored when an endpoint Card is soft-deleted. Normal lists omit it while an endpoint is deleted or inaccessible. Restoring the Card makes it visible again, subject to authorization. Permanent erasure cleanup belongs to Card retention/lifecycle design.
9. Removal is explicit and affects only the relationship. DELETE is idempotent for an already removed relationship visible to the caller and records an audit event.
10. No implicit synchronization: changing a Card-reference property, mention, Relation Tree or World Graph does not create/update/delete a relationship. Any future synchronization needs its own approved contract.
11. Relationship resources expose ETag/version. PATCH and DELETE require If-Match; stale writes return 412 and missing preconditions 428.
12. Mutations and audit records commit atomically in one PostgreSQL transaction.
13. No new technology/service. Use Go/Chi, PostgreSQL, pgx/sqlc; SvelteKit, TanStack Query and Dexie.
14. Relationships are structured domain data, not collaborative rich text; use regular API operations, not Yjs/Hocuspocus.

## Data model
| Field | Type | Rules |
|---|---|---|
| id | UUID | Server-generated |
| worldId | UUID | Owning World; immutable |
| sourceCardId | UUID | First endpoint |
| targetCardId | UUID | Second endpoint; differs from source |
| type | string | Required, trimmed, 1–100 chars |
| direction | enum | directed or undirected; defaults to directed |
| description | string/null | Optional, max 2,000 chars |
| createdBy/updatedBy | UUID | Audit actor |
| createdAt/updatedAt | date-time | Server timestamps |
| deletedAt | date-time/null | Set on removal |
| version | integer | Monotonically increasing |

Use composite foreign keys tying (world_id, source_card_id) and (world_id, target_card_id) to Cards. Enforce no self-links and active uniqueness. Directed uniqueness preserves endpoint order; undirected uniqueness uses a canonical endpoint pair. Normalize the type for uniqueness while preserving the submitted display label.

Responses include minimal sourceCard/targetCard summaries (id, name, typeId where authorized), never full properties, content blocks, aliases or cover media.

### Lifecycle
- Card rename/type change does not alter relationship identity.
- Soft deletion does not erase relationships.
- Standard lists omit relationships whose opposite endpoint is deleted or unreadable, without leaking a placeholder.
- Restoration makes existing relationships visible again when authorized.
- New relationships/retargets cannot point to deleted Cards.

## Authorization
All operations require an authenticated active account and active World membership.
| Operation | Authorization |
|---|---|
| List/read | World access, cards.read, visibility of both endpoints |
| Create | cards.update/relationship-management permission and write access to both endpoint contexts |
| Update | Same for current endpoints and any replacement target |
| Remove | Same write permission for both current endpoints |

Reuse ROS-002/ROS-004 authorization. Non-members or inaccessible resources receive the standard non-disclosing response. Authorization dependency failures fail closed with 503.

## API contract
Authoritative contract: docs/contracts/openapi/ROS-015-card-relationships.yaml.

| Method | Path | Purpose |
|---|---|---|
| GET | /worlds/{worldId}/cards/{cardId}/relationships | List incoming, outgoing and undirected relationships |
| POST | /worlds/{worldId}/cards/{cardId}/relationships | Create relationship from path Card |
| GET | /worlds/{worldId}/relationships/{relationshipId} | Read one relationship |
| PATCH | /worlds/{worldId}/relationships/{relationshipId} | Update label, direction, description or target |
| DELETE | /worlds/{worldId}/relationships/{relationshipId} | Remove relationship |

List results include orientation relative to the path Card (outgoing, incoming, undirected), opaque cursor pagination, bounded page size, stable ordering, and optional exact type/direction filters. Both endpoint Cards must be readable.

POST accepts targetCardId, type, optional direction and description. PATCH is merge-patch; source Card and World are immutable, while targetCardId can be changed explicitly. Every mutation validates both endpoints and authorization transactionally. POST returns 201 and ETag; PATCH returns 200 and a new ETag; DELETE returns 204. Shared errors: 400, 401, 403, 404, 409 duplicate, 412 stale ETag, 422 invalid values, 428 missing If-Match, 503 unavailable.

## Frontend design
### Entry point
Add a Relationships section to Card detail. Show incoming/outgoing/undirected connections, label, other Card and navigation. Show edit/remove only when permitted.

### Create
1. Open Add relationship from Card detail.
2. Search/select an active, readable target in the same World using ROS-004 Card search.
3. Enter label, choose direction, optionally add description.
4. Review orientation and submit.
5. Update local query caches for both endpoints after success.
6. Preserve all form values on validation, conflict, offline or network errors.

### View/update/remove
- Show an explicit empty state and Add action when permitted.
- Distinguish incoming/outgoing; undirected uses symmetric presentation.
- Update may edit label, direction, description and target; target changes require a fresh same-World selection.
- Confirm removal; remove only the relationship.
- Invalidate/update queries for both old and new endpoints.
- Never reveal whether an inaccessible endpoint exists.

### UI states and accessibility
Loading skeletons; actionable empty state; field-level validation; offline/unavailable draft preservation; safe forbidden/not-found state; conflict recovery with draft retained. All controls and pickers must be keyboard accessible. Optimistic updates must roll back on failure and never grant access.

## Backend design

### Implementation alignment
The current server uses `net/http`, `database/sql` and `lib/pq`, with embedded SQL migrations, rather than the planned Chi/pgx/sqlc stack. ROS-015 follows those existing runtime and persistence boundaries in a dedicated `relationships` feature. This does not change the HTTP contract or introduce a stack migration. Relationship authorization reuses the Card service and its configured document-access boundary.

For UI permission hints, the existing Card-detail `X-Rossete-Can-Update-Cards` header must include that Card's parent-document write permission. World-list capability hints remain World-scoped. The Relationships section checks the actual source and target Cards, including incoming relationships, before exposing mutation controls. These hints do not replace authorization on each relationship mutation.

- Add a relationships feature module to the Go modular monolith.
- Handler parses route/query/body, authenticates, and maps errors to the shared envelope.
- Service enforces membership, endpoint/document permissions, endpoint lifecycle, duplicate and self-link rules.
- Repository uses pgx/sqlc and transaction boundaries for mutation plus audit.
- Reuse ROS-004 Card search; do not add a separate target search endpoint.
- List uses indexed incoming/outgoing lookups and bounded cursor pagination.
- Reuse existing structured change/audit mechanisms; do not add an event bus.

## Migration and indexes
Add a Goose migration for the relationship table:
- UUID primary key and composite same-World endpoint foreign keys.
- Self-link and direction check constraints.
- Partial unique indexes for active directed relationships and canonicalized undirected relationships, including normalized type.
- Active outgoing/incoming lookup indexes ordered by updated_at and id.
- Audit fields and soft-removal timestamp.
Do not backfill relationships from properties, mentions or visual-tool payloads.

## Failure and consistency
- Duplicate: 409; self-link: 422.
- Cross-World, deleted or inaccessible target: safe 404/422 per Card API disclosure policy.
- Stale update/removal: 412.
- Temporary database/authorization outage: 503; preserve draft.
- POST supports Idempotency-Key; same key/payload returns original result, changed payload with same key returns 409.
- Mutation and audit commit atomically. IndexedDB is cache/draft, never authority.

## Acceptance criteria mapping
1. World/Card-context access: Card detail section and World-scoped API.
2. Create/view/update/removal: relationship resource lifecycle.
3. Persistence/consistency: PostgreSQL canonical record, atomic audit and both-endpoint cache updates.
4. Authorization: World membership and both endpoint/document permissions.
5. Failure states: loading/empty/invalid/unavailable/conflict handling with draft preservation.

## Implementation work packages
Backend: migration/constraints/indexes/sqlc; service/handlers; bidirectional list/pagination; create/update/remove with ETags/idempotency/audit; authorization/lifecycle tests.
Frontend: typed API client/query mutations; Card detail section; target Card picker; create/edit/remove dialogs; directional presentation; loading/empty/error/offline/conflict states and accessibility.
Integration: contract conformance; reverse lookup; no coupling to properties/mentions/Relation Tree; soft-delete/restore; permission changes.

## Implementation verification
- From `server/`, run `go test ./...` and `go vet ./...`. Relationship service and HTTP tests cover CRUD, orientation, optimistic concurrency, duplicate/idempotency rules, pagination, endpoint visibility and atomic rollback. Card tests cover the canonical authorization bridge and document-aware capability hint.
- Set `ROSSETE_TEST_DATABASE_URL` to run the PostgreSQL relationship integration test. It applies migrations in a disposable schema and checks uniqueness, audit rollback, endpoint lifecycle and same-World constraints; it skips when the variable is absent.
- From `client/`, run `npm run check` and `npm run test:relationships`. The latter runs API/validation tests and an isolated browser workflow covering failed-draft retries, incoming-edge editing, stale-version recovery, removal and keyboard focus.
- The browser workflow uses an isolated API fixture; it does not substitute for a live client/server/PostgreSQL integration run.

## Open boundaries
- Exact permission capability naming must follow existing authorization vocabulary.
- A managed relationship-type catalog requires a separate approved feature.
- Relation Tree/World Graph synchronization requires a separate contract defining edge lifecycle and presentation ownership.
