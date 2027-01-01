# ROS-008: Manage Card aliases, cover images, and content blocks

## Status

Proposed — implementation-ready design, subject to ClickUp backlog reconciliation.

## Source and traceability

- Backlog ID: ROS-008.
- SRS: §4.2 Cards; FR-006; NFR-001, NFR-002, NFR-005, NFR-008, NFR-014.
- Depends on: ROS-004 (Card lifecycle and canonical Card resource), ROS-025 (media assets and reusable MediaPicker).
- Related: ROS-005 (Card type definitions), ROS-006 (Card templates), ROS-007 (typed properties), ROS-009/ROS-010 (document hierarchy and document content blocks), ROS-025 (media gallery).
- API contract: [ROS-008-card-enrichment.yaml](../contracts/openapi/ROS-008-card-enrichment.yaml), extending the canonical Card resource and concurrency rules in [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml).

**Backlog discovery limitation:** ClickUp's daily MCP limit was exhausted during discovery. The Rossete workspace and ROS-008 task, parent/subtasks, dependencies, and discussions could not be verified. Reconcile this design against the approved task before implementation.

## Problem

Cards need more than a name and typed properties to represent useful world knowledge. Creators need alternate names for discovery and reference, a representative image, and ordered rich content that can be reused wherever the Card is presented. These fields must remain part of the canonical Card rather than being copied into each consumer.

ROS-008 defines the Card-facing lifecycle and editing behavior for aliases, cover-image references, and Card content blocks. It does not create a second media library or a second general-purpose document system.

## Scope

### In scope

- Add, edit, reorder, and remove aliases on a Card.
- Search and resolve Cards by their canonical name or aliases through existing Card lookup/search behavior.
- Select, preview, crop, rotate, replace, and clear a Card cover image using the ROS-025 MediaPicker.
- Add, edit, reorder, and remove supported content blocks on a Card.
- Validate block types and payloads through a shared, versioned block-type registry.
- Preserve canonical data across Card detail views and authorized consumers.
- Persist changes with conflict detection and clear validation, unavailable-media, authorization, and network states.
- Apply World membership, role capabilities, and applicable document permissions.

### Out of scope

- Uploading, storing, processing, tagging, browsing, or deleting binary media assets (ROS-025).
- The World Media Gallery or implementation of the reusable MediaPicker (ROS-025).
- Document hierarchy, document-level content blocks, or document collaboration (ROS-009/ROS-010/ROS-042).
- Card type and property-definition management (ROS-005/ROS-007).
- Reusable Card templates and template lifecycle (ROS-006); ROS-006 may consume the same block and cover schemas.
- Automatic entity recognition, automatic alias generation, or automatic linking.
- General Card relationships, backlinks, and graph visualization.
- Public publishing or anonymous media delivery.

## Architectural decisions

1. **Card remains the source of truth.** Aliases, cover-image reference, and Card content blocks are fields of the canonical Card resource. Consumers reference the Card ID; they do not maintain independent copies of these fields.
2. **Aliases are discovery metadata, not separate Cards.** The canonical name remains distinct from aliases. Alias matching is case-insensitive after Unicode normalization and trimming. Duplicate aliases on one Card are rejected; aliases do not create global uniqueness constraints and do not change Card identity.
3. **Aliases are World-scoped through their owning Card.** A Card's aliases are searchable only within that Card's World and only among Cards the caller may access. A name/alias collision between different Cards is allowed; search results must disambiguate rather than silently merge entities.
4. **Cover images reference ROS-025 assets.** Persist only the media asset ID and per-use presentation settings. Never persist a client-provided URL, file path, or binary payload in the Card record.
5. **Image transformations belong to the reference.** Crop and rotation are per-Card-use metadata; the source media asset is immutable. Replacing an image means selecting another asset. Clearing the cover sets the reference to null and does not delete the asset.
6. **Media selection is permission-aware.** The picker returns an asset ID, but the Card API independently verifies that the asset is active, belongs to the same World, and is accessible to the caller. The client never asks users to type or paste IDs.
7. **Card content blocks are distinct from document content blocks.** Both use the shared block-type registry and safe rendering conventions, but Card blocks are owned and versioned with the Card. They are not document sections, and document Yjs state is not used to store Card blocks.
8. **Blocks are structured data, never arbitrary HTML.** Each block has a stable ID, registered type, schema version, and type-specific JSON data. The server validates all payloads and rejects executable markup, unknown types, and unsupported schema versions.
9. **Block order is explicit.** A Card's block collection is ordered. Reordering changes order only; it does not recreate blocks or change their IDs.
10. **Mutations are atomic and versioned.** Every alias, cover, or block mutation increments the Card version and updates the audit record in one transaction. Mutations require the Card ETag. A stale request never silently overwrites newer data.
11. **No silent data loss.** Failed saves retain the local draft. Removing a block or clearing a cover requires an explicit user action. Replacing the entire block collection is not the normal editing path.
12. **No new technology.** Use the existing Svelte 5/TypeScript, TanStack Query, IndexedDB/Dexie, Go/Chi, PostgreSQL/JSONB, and Tiptap stack. Do not add a service or storage platform.

## Data model

### Card enrichment fields

| Field | Type | Rules |
|---|---|---|
| `aliases` | string[] | Optional; normalized, trimmed, unique within the Card |
| `coverImage` | object or null | Optional ROS-025 media reference plus crop/rotation |
| `contentBlocks` | ordered object[] | Optional ordered blocks validated by the block registry |

These fields are returned by Card read endpoints as part of the canonical Card representation. They are updated through the Card API; block-level operations are exposed by the ROS-008 contract to avoid routine full-array replacement.

### Alias

- Stored as a string on the owning Card.
- Trim surrounding whitespace and normalize Unicode to NFC before persistence.
- Case-insensitive duplicate detection uses Unicode case folding after normalization.
- Empty values and values over 100 Unicode code points are rejected.
- Maximum 50 aliases per Card.
- The canonical Card name is not automatically copied into aliases. An alias equal to the Card's own canonical name is rejected.
- Alias order is preserved as user-defined presentation order; it has no identity or priority semantics.
- Renaming a Card does not silently rewrite aliases.

### Cover image

```json
{
  "mediaId": "uuid",
  "crop": {
    "x": 0.1,
    "y": 0.1,
    "width": 0.8,
    "height": 0.8
  },
  "rotation": 0
}
```

- `mediaId` is required when `coverImage` is non-null and must resolve to an active image in the same World.
- Crop coordinates are normalized to the oriented source image, in the range 0–1. Width and height must be greater than zero and the crop rectangle must remain within the image bounds.
- Rotation is one of 0, 90, 180, or 270 degrees clockwise.
- Crop and rotation are optional; omitted values mean the full image and zero rotation.
- The source asset's EXIF orientation is already normalized by ROS-025. Crop is applied before rotation, following the ROS-025 convention.
- The API returns metadata and the media ID, not a public URL. The client loads bytes through the authenticated ROS-025 content endpoint.
- A deleted or unavailable existing asset remains represented by its ID and is rendered as unavailable. Unrelated Card edits must remain possible. A newly introduced or changed media ID must pass current media validation.

### Card content block

Each block has this shape:

```json
{
  "id": "uuid",
  "type": "text",
  "schemaVersion": 1,
  "data": {
    "text": "A short description."
  }
}
```

- `id`: stable server-generated UUID, immutable for the block lifetime.
- `type`: registered block type, initially the types explicitly enabled by the Card block registry (for example, text, heading, quote, image, and divider). The registry is authoritative; this list is not permission to accept unregistered types.
- `schemaVersion`: positive integer supported by the registry.
- `data`: type-specific JSON object validated against the registered schema.
- Maximum 100 blocks per Card and 256 KiB serialized data per Card block collection. The implementation must enforce request/body limits before persistence.
- Block data may reference same-World Cards or ROS-025 media assets only through typed IDs supported by the block schema. Each reference is authorized independently.
- Unknown fields are rejected. HTML/script payloads, event handlers, unsafe URLs, and arbitrary embedded executable content are rejected.
- Block IDs are unique within the Card. Moving a block preserves its ID and data.
- Schema upgrades must be explicit and versioned. Unsupported versions are returned read-only where safe, and cannot be overwritten by an older client.

## Authorization

All requests require an authenticated active account and an accessible World.

| Operation | Required authorization |
|---|---|
| Read aliases, cover, and blocks | World access, `cards.read`, and applicable parent-document read permission |
| Add, update, reorder, or remove aliases | World access and `cards.update`; applicable document write permission where the Card is document-scoped |
| Set, replace, crop, rotate, or clear cover | World access and `cards.update`; selected media must be accessible and same-World |
| Add, update, reorder, or remove Card blocks | World access and `cards.update`; applicable document write permission where required |
| Read referenced media or Cards | Independently authorize each referenced resource |

- The server derives capabilities from the authoritative World membership/role and document-permission services. Client flags are never authorization.
- A cross-World or inaccessible media/Card reference must not disclose target existence; use the established non-disclosing not-found behavior.
- A Viewer may read enrichment fields when the Card itself is visible but cannot mutate them.
- Platform administrators do not bypass World membership or document permissions. Super-admin behavior follows ROS-002 and is audited.
- If an authorization dependency is unavailable, fail closed with 503.

## API contract

The detailed paths and schemas are in [ROS-008-card-enrichment.yaml](../contracts/openapi/ROS-008-card-enrichment.yaml). All paths are under `/api/v1` and require bearer authentication.

| Method | Path | Purpose |
|---|---|---|
| `PATCH` | `/worlds/{worldId}/cards/{cardId}` | Update aliases and/or coverImage through the existing Card partial-update contract |
| `POST` | `/worlds/{worldId}/cards/{cardId}/content-blocks` | Append a validated block |
| `PATCH` | `/worlds/{worldId}/cards/{cardId}/content-blocks/{blockId}` | Update one block's type/data using a compatible schema version |
| `DELETE` | `/worlds/{worldId}/cards/{cardId}/content-blocks/{blockId}` | Remove one block |
| `PUT` | `/worlds/{worldId}/cards/{cardId}/content-block-order` | Reorder existing blocks by ID |

All mutations require `If-Match`. Successful mutations return the canonical Card representation and new ETag, except delete which returns 204 plus the new ETag. Missing preconditions return 428; stale ETags return 412. Validation errors use the shared `{ code, message, fieldErrors? }` envelope.

### Alias and cover mutation semantics

- Card PATCH uses merge-patch semantics. Omitted fields remain unchanged.
- `aliases: []` clears all aliases. `aliases: null` is invalid.
- `coverImage: null` clears the cover. A non-null value replaces the reference and its crop/rotation atomically.
- If an unchanged `mediaId` is already deleted, resending that same ID while changing crop/rotation or another Card field is permitted; a new or changed media ID must be active and valid.
- Empty PATCH bodies and immutable fields are rejected.
- Alias changes are committed with the Card version and audit event. No separate alias resource or alias ID is required.

### Content-block mutation semantics

- Create assigns the block ID server-side; a client-supplied ID is rejected.
- Update preserves block ID and order unless a separate reorder request is made.
- Reorder accepts the complete ordered list of currently existing block IDs. Missing, duplicate, foreign, or unknown IDs return 422; no partial reorder is committed.
- Delete is idempotent only when the block is already absent from the current Card representation; the server still requires an authorized, current Card version.
- Every operation is atomic. A failed validation or conflict leaves all blocks unchanged.
- Block payloads are not merged recursively. The update request supplies the complete desired `type`, `schemaVersion`, and `data` for that block.

## Frontend design

### Card editor

Add three clear sections to the existing Card editor:

1. **Aliases:** compact editable list with add, remove, and reorder controls. Show inline validation and prevent duplicate aliases in the current draft. Explain that aliases improve finding the same Card and do not create separate Cards.
2. **Cover image:** preview the selected image, with Choose, Change, Adjust, and Remove actions. Choose/Change opens the ROS-025 MediaPicker. Crop/rotate controls preview the per-Card presentation without modifying the source asset. Show an unavailable placeholder when a previously selected asset has been removed or cannot be loaded.
3. **Content:** ordered block editor using registered block editors. Add-block menu lists only supported types. Each block can be edited, moved, or removed. Unknown future blocks must not be destroyed by an older client; show a safe read-only placeholder and block incompatible whole-collection writes.

### Interaction and state behavior

- Keep local edits in a draft until explicitly saved or autosaved under the existing Card save behavior.
- Preserve the draft on validation errors, authorization errors, network failure, or 412 conflict.
- Use keyboard-accessible controls, visible focus, touch-sized targets, and accessible labels.
- Show distinct loading, empty, unsupported block, unavailable media, offline, forbidden, not-found, validation, and stale-version states.
- A user must see the server-confirmed save result before the UI reports persistence.
- On stale writes, retain the local draft and offer reload/compare/copy-draft recovery; never silently replace server content.
- Cache invalidation updates Card detail, Card search, and any visible Card previews using the same canonical Card ID.

## Backend design

- Extend the existing Card application service and repository; do not create a separate enrichment microservice.
- Persist aliases and cover reference in the Card row/JSONB according to the ROS-004 schema. Persist ordered blocks in the Card's structured block payload or the existing Card block table if ROS-004 has already established one; do not create a competing storage representation.
- Add a registry interface for block type/schema validation. The registry must be deterministic and shared by create/update validation and safe rendering metadata.
- Add block-level service operations with World/Card authorization, ETag checks, validation, transaction boundaries, and audit events.
- Resolve media IDs through ROS-025's media service interface. Do not duplicate media metadata or file storage.
- Reuse the existing audit event mechanism. Record actor, World/Card IDs, action, changed field names/block IDs, timestamp, and correlation ID; do not log full block content or media bytes.
- Maintain same-World integrity for all references. Where practical, enforce ownership with database constraints; always validate through the application service.

## Error handling

| Condition | Response |
|---|---|
| Invalid syntax, UUID, or request shape | 400 |
| Missing authentication or inactive account | 401 |
| Missing capability | 403 |
| World, Card, or inaccessible referenced resource | 404 |
| Conflicting lifecycle or duplicate block identity | 409 |
| Stale Card ETag | 412 |
| Invalid alias, crop, rotation, block schema, or order | 422 |
| Missing If-Match | 428 |
| Database, permission service, block registry, or media resolver unavailable | 503 |

Use stable error codes including `invalid_alias`, `duplicate_alias`, `invalid_cover_image`, `media_unavailable`, `unsupported_block_type`, `unsupported_block_schema`, `invalid_block_data`, `invalid_block_order`, and `card_version_conflict`.

## Implementation work split

### Backend agent

1. Extend Card schema and repository without duplicating ROS-004 storage.
2. Implement alias normalization, validation, and search integration.
3. Implement cover reference validation against ROS-025 and preserve unchanged removed references.
4. Implement block registry validation and block-level CRUD/reorder operations.
5. Enforce ETags, permissions, audit, transactionality, and same-World reference rules.
6. Add migration only if the existing Card schema requires it; do not add a new table merely to mirror JSONB already owned by ROS-004.
7. Add unit, integration, authorization, and contract tests.

### Frontend agent

1. Add alias editor and validation to the existing Card form.
2. Integrate the ROS-025 MediaPicker and per-use crop/rotation preview.
3. Add ordered Card block editor using registry-provided types and schemas.
4. Wire optimistic/cache updates with rollback and server-confirmed persistence.
5. Implement offline, unavailable, permission, validation, and stale-version states.
6. Add keyboard/touch accessibility and component/flow tests.

## Acceptance criteria and verification

| Requirement | Verification |
|---|---|
| User can manage aliases | Create, edit, reorder, remove, and search by alias within the active World |
| Cover image can be selected and adjusted | Picker selects same-World media; crop/rotation persists per Card and does not mutate source asset |
| Card content blocks can be managed | Add, edit, reorder, and remove registered blocks with stable IDs |
| Changes persist and are reused consistently | Reload and read through all Card consumers returns the same canonical fields |
| Permissions are respected | Viewer reads but cannot mutate; cross-World/inaccessible references are rejected without disclosure |
| Invalid/unavailable states are clear | Validation, removed media, unsupported block, offline, and conflict states preserve drafts |
| Concurrent edits do not overwrite each other | Stale ETag returns 412 and leaves server state unchanged |

Required tests include Unicode/case-insensitive alias duplicates; alias search authorization; invalid and cross-World media IDs; crop bounds and rotation values; unchanged removed media references; unknown block types/schema versions; malicious block payloads; duplicate/foreign/missing reorder IDs; Viewer mutation denial; stale ETag; audit atomicity; and draft preservation after failed requests.

## Open questions for backlog reconciliation

1. Confirm the product-approved block types and whether any block types are intentionally excluded from Cards.
2. Confirm alias maximum count/length and whether alias ordering is user-visible.
3. Confirm whether a Card can be created with no cover and no blocks (this design assumes yes).
4. Confirm whether Card content blocks are expected to support rich text collaboration; this design assumes ordinary versioned Card mutations, not Yjs collaboration.

## Repository implementation notes

- Card block CRUD and reorder use the ROS-008 routes and the existing Card JSONB storage, version checks, authorization, audit transaction, and change events. Card blocks are independent of document blocks.
- The enabled version-1 registry retains the existing types: `text`, `note`, `notes`, `media`, `cardReference`, `embed`, `table`, `map`, `canvas`, `timeline`, and `relationTree`. The example types earlier in this design do not add registry entries. Text uses `text` (with legacy `content` accepted for text blocks); media and Card references use `mediaId` and `cardId`; embeds use an HTTP(S) `url`; tables use `rows`; specialized configuration blocks use a `config` object.
- Legacy Card creation and template payloads may omit `schemaVersion`, which means version 1. New block mutation payloads must supply it. Unsupported versions remain read-only in the editor and survive unrelated changes.
- The editor saves ordinary Card fields and individual block operations sequentially. Each successful response advances the ETag and retry baseline; a later failure retains the remaining draft and server-assigned IDs. This is not a single transaction across the entire editor save; each API mutation is atomic.
- Card lookup applies the same NFC normalization and Unicode case folding in the memory and PostgreSQL repositories. PostgreSQL narrows candidates by World, type, and parent, then applies text matching in Go so results do not depend on database locale.
- Cover preview and Card detail load authenticated media, apply crop before rotation, and show unavailable media with retry controls.
- Verification commands: `go test ./...` and `go vet ./...` from `server/`; `npm run check` and `npm run test:card-enrichment` from `client/`. The focused client command runs Node regressions and a production-build browser flow against an isolated API fixture. Database-backed integration tests require a configured test database.
