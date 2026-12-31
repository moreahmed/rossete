# ROS-010: Build documents using content blocks

## Status

Proposed — implementation-ready design, aligned with the Rossete SRS, product backlog, ROS-009, and current technical architecture.

## Source and traceability

- Backlog: ROS-010, Epic C — Documents, Sections, and Content Blocks; priority P0.
- ClickUp: [ROS-010 — Build documents using content blocks](https://app.clickup.com/t/124ebdj9kxf).
- SRS: §3 Main System Structure, §5 Document Sections and Content Blocks, §5.1 Content Block System, §5.2 Organization and Sections, §8 Specialized Worldbuilding Tools, FR-009, FR-023.
- Dependency: [ROS-009 — Create and organize documents and folders](./ROS-009-create-and-organize-documents-and-folders.md), complete in ClickUp.
- API contract: [ROS-010-content-blocks.yaml](../contracts/openapi/ROS-010-content-blocks.yaml).

The ClickUp task currently uses generic capability-level acceptance criteria. The approved Scrum backlog provides the feature-specific criteria: add, edit, reorder, and remove supported blocks; support text and media; allow multiple blocks; persist blocks with their parent document; and preserve the rest of a document when a block type is unsupported or unavailable. This design uses those specific criteria as the feature baseline.

## Problem

A Rossete document must support more than one rigid text body. Creators need to compose a document from independently editable, ordered content blocks while retaining a single canonical document identity in the World document hierarchy.

The content-block system must be extensible so specialized tools can contribute block types without forcing ROS-010 to implement each tool. It must also tolerate block types that are unknown to, or temporarily unavailable in, a particular client.

## Goals

- Define a canonical, ordered block collection owned by a ROS-009 document.
- Support baseline text and media block types.
- Allow supported blocks to be added, read, edited, reordered, and removed.
- Persist block data with its parent document and preserve stable block IDs.
- Make block-type handling extensible through a type registry and versioned payloads.
- Ensure an unknown or unavailable block never causes sibling content to be dropped or rewritten.
- Enforce World/document permissions and optimistic concurrency.
- Provide a stable contract for downstream features and independent frontend/backend implementation.

## Scope

### In scope

- Document content-block collection and lifecycle.
- Baseline text block with structured rich-text content.
- Baseline media block referencing an existing authorized media asset.
- Block ordering within a document.
- Block type and payload version metadata.
- Unsupported-block preservation and fallback presentation.
- Validation, authorization, conflict, and unavailable states.
- Contract hooks for later specialized block providers and collaboration.

### Out of scope

- Document/folder hierarchy, rename, move, archive, and restore (ROS-009).
- Media upload, asset storage, media gallery, and asset lifecycle (ROS-025). A media block references an existing media asset; it does not upload or own the asset.
- Specialized map, canvas, timeline, relation-tree, table, note, or external-tool block behavior. These are provided by the relevant tool features, including ROS-011 and ROS-026.
- Card mentions, automatic linking, and entity detection (ROS-012–014).
- Real-time multi-user editing and Yjs transport/presence (ROS-042). ROS-010 establishes stable block identity and persisted content boundaries for that feature.
- AI-generated content and contextual writing assistance.
- Document revision history and synchronization policy beyond normal persistence guarantees (ROS-053/054).

## Product and architecture decisions

1. **A document owns an ordered list of blocks.** Blocks are children of a document, not independent document-tree nodes. Folders cannot own blocks.
2. **Block IDs are stable.** Each block receives a server-generated UUID. Reordering or editing a block does not change its ID. References use IDs, never array indices.
3. **The collection order is authoritative.** The server persists an explicit non-negative position for each block and normalizes positions after insert, move, or delete. The API returns blocks in canonical order.
4. **Block types are namespaced stable keys.** The baseline keys are text and media. Tool-provided types use a stable provider namespace, for example tool.providerKey.blockKey; clients must not infer semantics from display names.
5. **Payloads are versioned.** Every block carries schemaVersion. A type provider owns validation and migration of its payload. The generic block service validates envelope invariants and delegates type-specific validation to the registered provider.
6. **Unknown blocks are preserved as opaque data.** A client that does not recognize a type must render a safe placeholder, retain the original type, schema version, and data, and avoid sending a destructive rewrite of the collection. Unsupported blocks can be moved or removed only through explicit user action; their payload cannot be edited by a client without a compatible provider.
7. **Text uses structured editor JSON.** Text block content is a Tiptap/ProseMirror-compatible document JSON value, not HTML. The backend treats it as structured JSON and validates allowed node/mark structure through the text provider. The frontend must sanitize any HTML generated for display and must not execute embedded scripts or arbitrary HTML.
8. **Media blocks reference ROS-025 assets.** The block stores a media asset ID and optional presentation metadata. It does not duplicate media bytes, expose public URLs, or bypass ROS-025 authorization.
9. **Mutations are versioned at the document-content collection boundary.** Each successful mutation increments the document content version and returns a strong ETag. Mutations require If-Match; stale writes return 412. This prevents lost updates across separate blocks in the same document.
10. **Collection replacement is not the normal editing path.** Clients use block-level create/update/move/delete operations. No general-purpose full-array replacement endpoint is exposed, preventing an older client from deleting unknown blocks accidentally.
11. **Document lifecycle is owned by ROS-009.** A block mutation first resolves the canonical document and verifies that it is active and belongs to the path World. Archived or inaccessible documents cannot be edited.
12. **Authorization is server-side.** The service consumes the existing World membership, role-capability, and effective document permission services. UI visibility is not authorization.
13. **The backend remains a modular monolith.** Use Go/Chi, PostgreSQL, pgx/sqlc, and JSONB as prescribed by docs/tech-stack.md. Do not introduce a new service or storage technology.
14. **Collaboration is a later extension.** The persisted block and text payload boundaries must remain addressable by stable IDs so ROS-042 can add Yjs/Hocuspocus collaboration without changing document hierarchy ownership.

## Block model

### Common envelope

| Field | Type | Meaning |
|---|---|---|
| id | UUID | Immutable server-generated block ID |
| documentId | UUID | Parent ROS-009 document |
| type | string | Stable type key, e.g. text or media |
| schemaVersion | integer | Positive payload schema version |
| position | integer | Canonical zero-based sibling order |
| data | JSON object | Type-specific payload |
| createdBy / updatedBy | UUID | Actor references |
| createdAt / updatedAt | timestamp | RFC3339 timestamps |

The collection response also contains documentId, version, and the ordered items array. The collection version is represented by the response ETag.

### TextBlock — schemaVersion 1

~~~json
{
  "id": "uuid",
  "documentId": "uuid",
  "type": "text",
  "schemaVersion": 1,
  "position": 0,
  "data": {
    "content": {
      "type": "doc",
      "content": [
        { "type": "paragraph", "content": [{ "type": "text", "text": "A paragraph." }] }
      ]
    }
  }
}
~~~

- content is a Tiptap/ProseMirror JSON document.
- Empty content is a valid initial state.
- The text provider defines the supported nodes and marks. Arbitrary HTML, scripts, event handlers, and unregistered extensions are rejected.
- Text content is not silently converted to plain text when a client lacks a node/mark extension; the block is shown in a recoverable unsupported-content state.

### MediaBlock — schemaVersion 1

~~~json
{
  "id": "uuid",
  "documentId": "uuid",
  "type": "media",
  "schemaVersion": 1,
  "position": 1,
  "data": {
    "mediaId": "uuid",
    "caption": "Optional caption",
    "altText": "Accessible description"
  }
}
~~~

- mediaId references an existing ROS-025 asset.
- The backend verifies that the asset belongs to the same World and is visible to the caller.
- caption and altText are optional bounded strings.
- The client obtains the authorized media representation through ROS-025; it must not construct a public asset URL.

### Future block providers

A provider registers a stable type key, supported schema versions, validation, migration, and renderer/editor capabilities. Registration does not grant authorization to the underlying resource. The provider must enforce its own resource permissions in coordination with the document permission check.

ROS-010 does not prescribe a plugin runtime or a new developer SDK. Existing tool infrastructure (ROS-027/048) may register providers through an internal interface. A missing provider results in an opaque unsupported block, not a failed document read.

## Persistence model

Recommended PostgreSQL representation:

- document_content_state: one row per document, containing document_id, world_id, monotonic version, and timestamps.
- document_content_blocks: one row per block, containing the common envelope fields and data JSONB.
- Unique constraint on id; foreign key to the ROS-009 document node; unique active (document_id, position).
- Index on (document_id, position).
- Enforce that only active document-kind nodes can own blocks and that the block world_id matches the parent document's World.
- Store JSONB payloads without flattening or normalizing provider-owned fields.

A mutation must update the block rows, normalize affected positions, increment the document content version, and write the audit record in one database transaction. No partial reorder or partial collection mutation is allowed.

If the existing database model already stores document body/content metadata, extend that canonical model rather than creating a parallel source of truth. The implementation agent must inspect current migrations before adding tables.

## API contract

The authoritative OpenAPI contract is docs/contracts/openapi/ROS-010-content-blocks.yaml.

All routes use /api/v1, bearer authentication, and the World/document scope:

| Method | Path | Behavior |
|---|---|---|
| GET | /worlds/{worldId}/documents/{documentId}/content-blocks | Read ordered blocks and collection version |
| POST | /worlds/{worldId}/documents/{documentId}/content-blocks | Insert a supported block at an optional position |
| GET | /worlds/{worldId}/documents/{documentId}/content-blocks/{blockId} | Read one block |
| PATCH | /worlds/{worldId}/documents/{documentId}/content-blocks/{blockId} | Update a supported block payload |
| POST | /worlds/{worldId}/documents/{documentId}/content-blocks/{blockId}/move | Move a block to a new position |
| DELETE | /worlds/{worldId}/documents/{documentId}/content-blocks/{blockId} | Remove a block |

Every mutation requires the current collection ETag in If-Match and returns the updated collection ETag. Creation also accepts an optional Idempotency-Key.

## Frontend behavior

### Document editor

- Open the document by its ROS-009 canonical ID.
- Load the ordered block collection and ETag.
- Render each block using its registered type renderer.
- Provide an add-block affordance for supported types.
- Allow users to edit text and media block fields, reorder blocks, and remove blocks.
- Keep the editor's content surface primary; block actions should be contextual and keyboard accessible.
- Use stable block IDs as component keys.

### Unsupported blocks

- Render a non-destructive placeholder showing the type label/key and that the block is unavailable in this client.
- Preserve the raw block payload in client state.
- Do not serialize the full collection from local state when saving an unrelated supported block.
- Do not offer payload editing unless a compatible provider is registered.
- Permit explicit move/remove actions only after user intent is clear and the server authorizes the operation.
- A failed or unsupported block must not hide, reorder, or delete its siblings.

### Save and error behavior

- Preserve the user's local draft when a request fails.
- On 412, reload the latest collection and present a recoverable conflict state; do not silently overwrite the server version.
- On network loss, retain unsaved edits locally using the established IndexedDB/Dexie strategy, but clearly distinguish local pending changes from server-persisted changes.
- A successful mutation replaces the local block and ETag with the canonical server response.
- Empty documents show a clear add-first-block state.
- Media blocks with unavailable assets show a safe unavailable-media state while retaining the media reference.

## Authorization

All operations require an authenticated active account and active World membership.

| Operation | Required capability |
|---|---|
| Read collection/block | Effective document read |
| Add block | Effective document write plus documents.content.create |
| Edit block | Effective document write plus documents.content.update |
| Reorder block | Effective document write plus documents.content.reorder |
| Remove block | Effective document write plus documents.content.delete |

- The backend resolves permissions using the existing authorization service; no new ACL model is introduced.
- World and document IDs must match the resolved parent node.
- Archived documents are read-only and cannot receive block mutations.
- A media asset must be visible to the caller and belong to the same World.
- Return 404 for missing, cross-World, or inaccessible resources where required to avoid existence leaks; return 403 for an authenticated caller lacking a visible resource's mutation capability.
- Fail closed when authorization or media ownership cannot be resolved.

## Validation and error semantics

- Reject blank/unknown block type keys, unsupported schema versions for creation/update, invalid payloads, negative positions, and cross-World media references.
- Unknown existing types remain readable as opaque data. Do not reject the entire collection because one block type is unsupported.
- Use the shared Rossete error envelope { code, message, fieldErrors? }.
- 400: malformed request or invalid UUID.
- 401: missing/invalid authentication.
- 403: caller lacks required capability.
- 404: document/block/asset missing or not visible.
- 409: invalid lifecycle or provider conflict.
- 412: stale If-Match.
- 422: valid JSON with invalid block type, payload, position, or media reference.
- 428: missing required If-Match.
- 503: database, authorization, or media dependency unavailable.

## Audit and observability

Record actor, World ID, document ID, block ID, operation, old/new position where relevant, changed field names, collection version, timestamp, and correlation ID. Do not log rich-text contents, media bytes, credentials, or full opaque payloads. Operational logs may include block type and payload size.

## Acceptance criteria

1. A user with document write permission can add a text block and a media block to an active document.
2. A document can contain multiple blocks of mixed supported types.
3. A user can edit a supported block without changing the IDs or content of other blocks.
4. A user can reorder blocks; returned order and persisted positions are consistent.
5. A user can remove a block without damaging remaining blocks.
6. A successful mutation is persisted and survives reload.
7. A text block stores structured editor JSON and validates against the supported text schema.
8. A media block references an existing authorized ROS-025 asset; ROS-010 does not upload or duplicate the asset.
9. A client without a block provider can read the document, display an unsupported placeholder, and preserve the unknown block payload.
10. Mutations use collection-level optimistic concurrency; stale writes are rejected without losing content.
11. A folder cannot receive blocks, and archived documents cannot be mutated.
12. Authorization is enforced server-side for every read and mutation.
13. Empty, invalid, unavailable, conflict, and error states are recoverable and do not silently discard user content.

## Downstream integration

- ROS-011 adds specialized tool embeds. It should register a provider/type and preserve the same stable envelope and ordering semantics. The underlying tool resource remains canonical; embedding must not duplicate it.
- ROS-012–014 use text block boundaries and stable block IDs for Card mentions and entity recognition. Mention annotations must not be flattened into ordinary text.
- ROS-026 provides a table block provider and table-specific data contract; ROS-010 only hosts and orders the block.
- ROS-042 adds collaborative editing using Yjs/Hocuspocus. It must coordinate text-block identity and collection-level structural operations without replacing ROS-009 hierarchy ownership.
- ROS-053/054 build on the established persistence and version boundaries for synchronization and revision history.

## Implementation handoff

### Backend agent

- Inspect current document persistence and migrations before choosing whether to add or extend tables.
- Implement the block envelope, provider registry, text/media validators, ordering transactions, ETag/version checks, permission checks, and OpenAPI contract.
- Reuse ROS-009 document lookup and authorization services and ROS-025 media authorization.
- Add integration tests for mixed blocks, unknown block preservation, ordering, stale writes, archived documents, cross-World IDs, and rollback atomicity.

### Frontend agent

- Implement the block renderer/editor registry and document block list using Svelte 5, TypeScript, and Tiptap.
- Implement text/media insertion, editing, reordering, removal, empty/loading/error/conflict states, and unsupported placeholders.
- Use TanStack Query for server state and IndexedDB/Dexie for recoverable local drafts.
- Never overwrite unknown blocks by serializing a partial local representation.

### Shared completion gate

Both agents must use the OpenAPI contract in this directory as the source of truth. Any contract change must be agreed and reflected in both implementations before merging.
