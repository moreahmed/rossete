# ROS-004: Create, view, edit, and delete Cards

## Status

Proposed — implementation-ready design, subject to backlog reconciliation

## Source

- Backlog ID: ROS-004
- User story and acceptance criteria: supplied in the feature request
- SRS: [§4.2 Cards, FR-004, FR-005, FR-006](../../Rossete_Software_Requirements_Specification.md)
- Dependency: [ROS-002 — Create and manage Worlds](./ROS-002-create-and-manage-worlds.md)
- API contract: [docs/contracts/openapi/ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml)

**Backlog discovery limitation:** The ClickUp connector was unavailable in this session, so the Rossete workspace, ROS-004 task details, parent/subtasks, dependencies, and discussions could not be inspected. This design uses the supplied acceptance criteria and repository SRS. Reconcile it with the approved ClickUp task before implementation if additional details become available.

## Problem

Creators need a consistent way to create and maintain structured knowledge in the currently selected World. Cards represent typed entities rather than ordinary pages; their names, aliases, images, properties, and content blocks must remain canonical so documents and other Cards can reuse references without copied or conflicting data.

## Scope

### In scope

- Create, list, search, view, update, and remove Cards inside an active World.
- Select system or World Card types and subtypes, and manage World-owned definitions.
- Store aliases, a cover-image reference and crop/rotation metadata, typed properties, and content blocks.
- Preserve Card references from documents, content blocks, and other Cards when a Card is removed.
- Enforce account status, World membership, World role, and applicable document permissions.
- Support World-scoped navigation, cached viewing, locally retained drafts, and conflict-aware synchronization.
- Provide clear empty, loading, validation, unavailable, authorization, conflict, and error states.

### Out of scope

- World creation, membership lifecycle, or role assignment (ROS-002, ROS-040, ROS-041).
- Binary media upload, media processing, or media-library management. Cards reference media assets managed by the media subsystem.
- Reusable Card templates (FR-007), publishing, or Wiki-specific presentation.
- A general-purpose relationship graph or relation-tree editor. Card-reference properties are supported; broader relationship views belong to the relevant relationship feature.
- Automatic AI recognition or linking. Stored Cards may be referenced by such features, but those workflows are separate.
- Permanent erasure, retention schedules, and bulk import/export.

## Product and architecture decisions

1. **Cards are canonical World-scoped entities.** A Card has one stable ID and one `worldId`. Documents and Cards refer to that ID; the client must not duplicate a Card as an alternate source of truth.
2. **Card CRUD is distinct from document editing.** Structured Card fields use regular API mutations. Content blocks follow the document/block model and are validated by the block-type registry; they are not treated as arbitrary HTML or a separate document.
3. **Cards can use system or World classifications.** The platform publishes types and subtypes with IDs shared across Worlds. A World may define and change its own types and subtypes. Card property definitions are associated with the selected type. [ROS-005/ROS-006](./ROS-005-006-card-type-template-catalog.md) defines catalog ownership and template resolution.
4. **Removal is soft deletion.** Deleting a Card marks it deleted and removes it from ordinary lists and lookups. Its row, authorship, media references, and inbound/outbound references remain. No permanent purge is defined here.
5. **References do not cascade.** A property or block referring to a deleted Card retains its target ID and renders as unavailable/deleted. Restoring is not exposed by this feature; adding Card restoration requires a separate product decision.
6. **World is the context boundary.** The current application selects a World in its workspace shell; there is no separate persisted workspace entity in ROS-002. A Card, its parent document, media asset, and referenced Cards must belong to the same World.
7. **Server state is authoritative.** TanStack Query and IndexedDB may cache data and retain drafts, but neither establishes access rights or resolves an update conflict silently.
8. **Concurrent writes are versioned.** Reads return an `ETag`; mutations require `If-Match`. A stale update never overwrites newer server content.
9. **Content block collaboration remains owned by the document system.** The Card API does not replace Yjs/Hocuspocus for collaborative block content. Card metadata and properties use versioned API mutations.

## Authorization model

All operations require an authenticated active account. The server derives World membership, role, and resource capabilities from persisted relationships; client-supplied account IDs, role names, or permission flags are never authoritative.

| Operation | Required authorization |
|---|---|
| List or view a Card | Active World access and `cards.read`; any applicable parent-document read permission |
| Create a Card | Active World access and `cards.create`; create permission in the selected parent/document context, if any |
| Update a Card | Active World access and `cards.update`; applicable document write permission for edited content blocks |
| Delete a Card | Active World access and `cards.delete`; applicable parent/document permission |
| Manage Card types/subtypes | Active World access and the World-level Card-type management capability, normally owner/admin |

- `platform_admin` does not bypass World membership or document permissions. `super_admin` follows the explicit global World scope in ROS-002; such access is audited.
- The permission evaluator must use the authoritative role/capability service from the World/membership features. If a capability is unavailable or cannot be resolved, mutations fail closed.
- A Card ID from another World is never accepted as a parent, property reference, block reference, or media reference.
- A caller who is not authorized to see a World or Card receives `404` to avoid disclosing its existence. An authorized World member who lacks an operation capability receives `403`.
- A World-level permission does not override a more restrictive document permission. The service checks both where the Card is nested in or edits a protected document.

## Data model

### Card

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable server-generated identifier |
| `worldId` | UUID | Immutable owning World |
| `parentDocumentId` | UUID/null | Optional placement in the World document hierarchy |
| `name` | string | Required, trimmed, 1–200 characters |
| `aliases` | string[] | Trimmed, non-empty, unique within this Card, bounded count and length |
| `typeId` | UUID/null | System type or a type owned by the Card's World. Null for an untyped Card. |
| `subtypeId` | UUID/null | Subtype belonging to `typeId`, if selected; must be null when typeId is null |
| `coverImage` | object/null | Media asset ID and validated crop/rotation; binary data is not stored here |
| `properties` | object | Values validated against the Card type's property definitions |
| `contentBlocks` | object[] | Ordered registered block records; unknown block types are rejected |
| `status` | enum | `active`, `deleted` |
| `createdBy` / `updatedBy` | UUID | Account references retained for attribution |
| `createdAt` / `updatedAt` | timestamp | RFC3339 timestamps |
| `deletedAt` | timestamp/null | Set on soft deletion |
| `version` | integer | Monotonically increasing resource version |

`properties` supports the SRS value categories: text, number, date/time, boolean, select/options, and same-World Card references. For an untyped Card, `properties` is an empty object; its name, aliases, cover image, parent document, and content blocks remain fully supported. Type definitions establish property keys, labels, value kinds, and validation rules. Server validation rejects unknown property keys, incompatible value kinds, invalid options, and cross-World references.

`coverImage` is a reference to an existing media asset. The API validates that the asset is available to the caller and belongs to the same World. Crop and rotation values are bounded and normalized. Uploading or changing the binary asset is not part of this API. The frontend must provide a **Choose cover image** action that opens the media picker; users browse/search/preview assets available in the World or upload an image from that flow, then select it and preview/crop/rotate it. The client passes the selected asset's ID internally; users must never copy or type a media ID. The picker consumes the media subsystem's authoritative API and permission rules. No media endpoint is invented in ROS-004 because a media OpenAPI contract was not present in the inspected contract set.

Each content block is identified and ordered, contains a registered `type` and its type-specific `data`, and may contain media or Card references. The block registry owns accepted data shapes. Blocks cannot contain executable markup or bypass media/document authorization. Collaborative block editing and its synchronization protocol remain in the document subsystem.

### Card type and subtype

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable identifier |
| `worldId` | UUID | Owning World |
| `name` | string | Required, unique case-insensitively within World |
| `subtypes` | object[] | Subtype IDs and names, unique within the type |
| `propertyDefinitions` | object[] | Typed keys, labels, required/optional status, and allowed options where applicable |
| `status` | enum | `active`, `archived` |
| `version` | integer | Used for concurrency control |

Archiving a type or subtype prevents its selection for new Cards but does not invalidate existing Cards. Changing a property definition must not silently discard or coerce existing values. A type definition update that makes existing Cards invalid is rejected with a conflict and references to affected Cards; a migration workflow is outside this feature. A type cannot be deleted while active Cards use it; archive is the supported removal behavior.

## API contract

The complete OpenAPI contract is [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml). Routes use `/api/v1`, require bearer authentication, and use the shared `{ code, message, fieldErrors? }` error envelope.

| Method | Path | Behavior |
|---|---|---|
| `GET` | `/worlds/{worldId}/cards` | List/search accessible active Cards with cursor pagination and optional type, parent, and query filters |
| `POST` | `/worlds/{worldId}/cards` | Create a Card in the World; returns `201` and `ETag` |
| `GET` | `/worlds/{worldId}/cards/{cardId}` | Retrieve a visible active Card and its canonical content |
| `PATCH` | `/worlds/{worldId}/cards/{cardId}` | Update mutable fields with `If-Match`; returns updated Card and `ETag` |
| `DELETE` | `/worlds/{worldId}/cards/{cardId}` | Soft-delete a Card with `If-Match`; returns `204` |
| `GET` | `/worlds/{worldId}/card-types` | List available system and World type/subtype definitions |
| `POST` | `/worlds/{worldId}/card-types` | Create a World-specific type with subtypes/property definitions |
| `PATCH` | `/worlds/{worldId}/card-types/{typeId}` | Update a World-owned type with `If-Match` |
| `DELETE` | `/worlds/{worldId}/card-types/{typeId}` | Archive a World-owned type with `If-Match` |

### Contract and consistency rules

- `GET /cards` returns only active Cards visible to the caller, with stable order (`updatedAt` descending, then `id` ascending), bounded page size (default 25, maximum 100), and a cursor.
- Search is scoped to the World and authorized Card set. It may match names and aliases; it must not reveal inaccessible Cards through result counts, suggestions, or errors.
- Card creation initializes its version and audit event in one transaction. Duplicate names are allowed; aliases are unique within one Card but are not global identifiers.
- Card update is partial merge-patch. Omitted fields remain unchanged; `null` clears only nullable fields (`parentDocumentId`, `subtypeId`, `coverImage`). Empty patches and immutable fields are rejected.
- `If-Match` is required on Card and Card-type mutations. Missing preconditions return `428`; stale ETags return `412` and do not modify data.
- Successful reads and writes return canonical persisted values. Any query/cache invalidation or local synchronization must eventually converge on that representation.
- `DELETE` does not cascade-delete children, properties, references, content blocks, documents, or media. It leaves a tombstone so references can resolve safely. Repeated deletion by an authorized caller is idempotent.
- Card-type archive does not rewrite existing Cards. Property-definition updates that would invalidate existing Card data fail with `409` and identify the affected keys/Cards without exposing unauthorized content.
- Mutations and audit entries commit atomically. Audits include actor, World ID, Card/type ID, action, changed field names, timestamp, and correlation ID; they do not include full content, credentials, or media bytes.
- Unknown fields, client-assigned IDs, and cross-World references are rejected.

## Frontend design

Add a Cards collection and detail/editor surfaces within the active World. The route/context must include the World ID and Card ID, and server-side capability responses control which actions are shown.

### Core flows

1. **Browse:** show authorized Cards, query by name/alias, filter by type and parent document, and page results.
2. **Create:** choose a type/subtype or explicitly choose **No type**, enter a name and aliases, choose an optional cover image through the media picker, fill typed properties only when a type is selected, add supported content blocks, and optionally choose a parent document. Untyped Cards are not forced to create or select a type.
3. **View:** present the canonical Card details, cover image, properties (none for untyped Cards), blocks, and links to referenced Cards. The type display clearly indicates when a Card is untyped.
4. **Edit:** edit fields through a local draft; save using the latest ETag. Changing a typed Card to untyped requires explicit confirmation and explicit clearing of typed properties; never discard them silently. Manage Card content blocks through the versioned block operations in ROS-008; these blocks are independent of document blocks and document synchronization. Cover-image selection/replacement/removal uses the same picker and preview flow as creation.
5. **Delete:** explain that the Card will be removed from normal views while existing references are retained; require explicit confirmation.
6. **Configure types:** authorized World owners/admins can create, edit, and archive World-owned definitions. System definitions are read-only.

### UI states and draft behavior

- **Loading:** keep World navigation usable and show a non-blocking list/detail loading state.
- **Empty:** distinguish “no Cards yet” from “no Cards match this search”; offer create only when authorized.
- **Invalid:** show field-level validation messages and retain the user's draft and block-editor state.
- **Unavailable/network:** retain drafts in IndexedDB and offer retry. Do not display success unless the server confirms the mutation.
- **Offline:** cached Cards remain viewable subject to their last known state; unsent changes are clearly marked pending. On reconnect, create retries use an idempotency key, while updates/deletes use the captured base ETag. A stale write remains a draft and requires explicit reload/compare/resolve; never silently overwrite remote changes.
- **Forbidden/not found/deleted:** show a safe message and a route back to the World/Card list without exposing inaccessible data.
- **Conflict:** retain all local inputs, show that the server changed, and provide reload or compare/copy-draft actions.
- **Delete:** remove from the active list only after server success; preserve a visible error and current content when deletion fails.

The UI may optimistically update cached list presentation only when it can roll back on failure; it must not claim persistence or change permissions from local state.

## Backend design

### Components

- Card HTTP handlers and strict request/response validation.
- Card application service for list, get, create, update, and soft-delete.
- Card type/subtype and property-definition service.
- PostgreSQL repositories and migrations for Cards, types, and audit actions.
- Access checks integrated with ROS-002 and the membership/role/document-permission services.
- Media asset lookup and document block-type registry integration.
- Audit writer and correlation-ID middleware consistent with the existing API.

### Persistence and synchronization

- PostgreSQL is the source of truth. Store Card metadata and typed properties in relational/JSONB structures with World and type foreign keys; keep large media bytes in the media subsystem.
- Allow a Card to use a system type or a type owned by its World. Require any subtype to belong to the selected type. Enforce same-World constraints for parent, media, and Card-reference IDs at the application boundary and, where practical, database constraints.
- Update a Card and its audit row in one transaction, incrementing its `version`.
- Store soft-deletion status and timestamp without cascading into referenced content.
- Use an idempotency key for retried offline Card creation so one queued create cannot produce duplicates. The key is scoped to caller and World and retained for a bounded retry window.
- Do not use client-provided cached permissions during replay. Re-evaluate authorization when queued operations reach the server; rejected operations remain locally available for user recovery.
- Publish any future Card lifecycle event only after commit. Consumers use stable Card IDs and handle deleted-card tombstones.

### Validation and limits

- Trim the required name and aliases; enforce documented length/count limits.
- If `typeId` is null, require `subtypeId` null and `properties` empty; the Card remains a valid first-class untyped Card.
- For a new classification, require an active system or same-World type and require any selected subtype to be active under that type.
- Converting a typed Card to untyped requires an explicit atomic patch setting `typeId=null`, `subtypeId=null`, and `properties={}` when typed properties exist. Reject conversion that would discard properties implicitly.
- Validate property keys, value types, required values, and select options against the active type definition.
- Validate references and parent/media assets belong to the same World and are accessible to the caller.
- Validate block types and payloads against the registry; reject unsupported or malformed blocks with field-path errors.
- Bound request payload sizes, block counts, and alias/property counts using shared API limits. Report limit errors without truncating user data.

## Error states

| Case | HTTP response |
|---|---|
| Malformed request or invalid UUID | `400` |
| Field/type/property/block validation failure | `422` with field errors |
| No authentication or inactive account | `401` |
| Caller lacks World, role, or document capability | `403` or non-disclosing `404` |
| Card, type, or World missing/not visible | `404` |
| Conflicting type definition, type in use, or invalid lifecycle transition | `409` |
| Stale `If-Match` | `412` |
| Missing `If-Match` | `428` |
| Database, authorization, block registry, or media lookup unavailable | `503` |

All failures use the shared error envelope and actionable safe messages. The client preserves drafts on all validation, conflict, and unavailable errors; it does not convert an error into a success-shaped response.

## Acceptance-criteria mapping

- **World and workspace context:** Card routes are scoped by `worldId`; every reference is checked against that World and the active World context.
- **Create, view, update, removal:** the API defines create/list/read/update/soft-delete flows, with type/subtype selection and a safe delete confirmation.
- **Persistence and reuse:** Cards are canonical persisted records; all consumers and references resolve the stable Card ID. Tombstones preserve references after removal.
- **Membership, document permission, role:** the backend checks account status, World membership/role, and document permission on every operation; platform admin is not a membership bypass.
- **Empty, invalid, unavailable, error:** list/editor/delete states are explicit, field errors are actionable, and drafts survive failed or conflicting saves.

## Implementation work items

### Frontend

1. Add typed API client operations and World-scoped Cards list/detail navigation.
2. Implement Card create/edit/view forms for aliases, cover references, typed properties, and registered blocks.
3. Implement search, type/parent filters, pagination, empty/loading/error states, and permission-aware actions.
4. Implement delete confirmation and tombstone-aware rendering for references.
5. Preserve drafts offline, replay creates idempotently, and handle stale updates without draft loss.
6. Add Card-type/subtype and property-definition configuration for authorized users.
7. Add focused tests for CRUD, permissions, validation, deletion references, offline retry, and stale-write handling.

### Backend

1. Add Card, Card-type, and audit schema/migrations with same-World integrity constraints.
2. Implement Card list/get/create/update/soft-delete and type management endpoints.
3. Integrate World membership, role, parent-document permissions, media authorization, and block validation.
4. Implement typed property and cross-World reference validation.
5. Add ETag concurrency, create idempotency, transactional audit, and stable pagination.
6. Add tests for CRUD, role/document access, invalid references, type changes, tombstones, stale writes, and idempotent create retry.

## Verification

- An authorized member can create a Card in the selected World, retrieve it, update it, and remove it.
- Unauthorized members cannot infer the existence or contents of inaccessible Cards from list/search/API behavior.
- System type IDs can be used consistently across Worlds. World-owned definitions and media, parent, property, and block references must belong to the Card's World.
- Card fields and property values persist and are consistent across Card views and every consumer using the canonical Card ID.
- Deleting a Card hides it from ordinary lists but preserves inbound references as unavailable/deleted references and does not delete associated documents or media.
- A stale mutation returns `412` without overwriting server content; the client retains the full draft.
- Retrying an offline create with the same idempotency key creates at most one Card.
- Invalid properties, blocks, and aliases return field errors without discarding user input.
- Card-type changes do not silently invalidate or rewrite existing Card values.
- Backend/frontend tests and OpenAPI validation pass.


## Superseding decisions: untyped Cards and cover-image selection

These decisions supersede any earlier wording in this document that implies every Card must have a type or that users directly supply a media ID.

### First-class untyped Cards

A Card may be typed or untyped:

- **Typed:** non-null `typeId`; optional `subtypeId`; properties validated against the selected type's definitions.
- **Untyped:** `typeId=null`, `subtypeId=null`, and `properties={}`; name, aliases, parent document, cover image, and content blocks remain available.
- Blank creation supports both choices. No World-specific type must be created merely to create a Card.
- Untyped Cards participate in ordinary Card list/search/read/update/delete and reference behavior. Type-filtered lists exclude untyped Cards unless the caller explicitly requests them through a future filter extension.

Converting typed to untyped is a destructive schema transition only with explicit user intent. The update must atomically set typeId and subtypeId to null and explicitly clear non-empty properties with `properties={}`; otherwise return a conflict/validation error and preserve the existing Card unchanged. Do not silently retain values that no longer have definitions or silently drop them.

### Cover image picker

The Card editor presents a media picker rather than a raw media-ID field:

1. Open **Choose cover image**.
2. Browse or search media available to the active World and preview candidates.
3. Upload a new image from the same flow when authorized.
4. Select an image and preview it on the Card.
5. Adjust crop and rotation, then confirm; removal is an explicit action.
6. Persist only the selected media asset ID plus crop/rotation in the Card API.

The backend remains responsible for World ownership, availability, permissions, supported image media type, and deleted/unavailable asset handling. The frontend handles loading, empty gallery, upload progress/failure, preview, unsupported file, authorization, and retry states. A deleted or inaccessible asset must render as unavailable and cannot be silently substituted.

The media gallery/upload API is owned by the media subsystem. The inspected repository contract set does not currently provide its OpenAPI contract; the frontend/backend agents must integrate with that authoritative contract when available rather than inventing duplicate media endpoints in ROS-004.
