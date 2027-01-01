# ROS-024: Create and edit an Infinite Canvas

## Status

Proposed — implementation-ready design; ClickUp discovery reconciled.

## Source and traceability

- Backlog: ROS-024 — Create and edit an Infinite Canvas (P1), Epic F — Maps, Timelines, Graphs, and Visual Tools.
- SRS: §3 Main System Structure, §5.1 Content Block System, §8.5 Infinite Canvas, §11 Collaboration, §14 Workspace, §15 Media, §16.1 Automatic Saving, §18 FR-021, and §19 NFR-001–NFR-010.
- Dependencies: ROS-004 (Cards), ROS-009 (documents and folders), and ROS-025 (World Media Gallery); ClickUp confirms ROS-024 is blocked by each.
- Related capabilities: ROS-010 (document content blocks and embedded tool providers), ROS-042 (real-time collaboration), ROS-053 (automatic save/synchronization), ROS-054 (revision history), ROS-056 (archive/restore).
- Stack: docs/tech-stack.md — Svelte 5/SvelteKit, TypeScript, TanStack Query, IndexedDB/Dexie, Go modular monolith, PostgreSQL, and tldraw for Infinite Canvas.
- API contract: docs/contracts/openapi/ROS-024-infinite-canvas.yaml.

**Discovery:** The configured repository root has no retrievable README.md. The SRS, docs/tech-stack.md, ROS-009/010/022/053 architecture documents, and relevant OpenAPI contracts were inspected. ClickUp's connected workspace is named **Workspace**, not Rossete; the ROS-024 task is in the Rossete folder under the Wisteria space, in its Development list. The task is high priority and to do, has no subtasks or parent, and retains its generic acceptance criteria. Its three blocking prerequisites (ROS-004, ROS-009, ROS-025) are complete. Searches for “infinite canvas,” “canvas,” and “moodboard” found no overlapping Rossete feature work beyond ROS-024. No ClickUp task was modified.

## Problem

Creators need a spatial, free-form environment for arranging canonical World content and original visual material. A Canvas supports brainstorming, mind maps, moodboards, visual references, and other non-linear organization. It is not a replacement for structured documents, Cards, the Media Gallery, or the World Graph.

A Canvas is a specialized World-scoped tool resource with a stable identity and editable scene. It can be opened as a standalone tool document and embedded by reference in a supported ROS-009 document. The standalone Canvas and every embed display the same canonical scene; an embed is not a copy or independent fork.

## Goals

- Create, list, open, rename, describe, and remove Canvases within the active World.
- Add, move, resize, edit, group, ungroup, and remove supported scene elements.
- Represent Cards by stable Card references, images by ROS-025 media references, and text as Canvas-owned text elements.
- Support freehand drawing, spatial frames/sections, and mind-map/moodboard composition.
- Persist scene content and viewport state, reopen it, and embed a Canvas in a supported document.
- Preserve local edits across transient network failures and recover safely from stale writes.
- Enforce World membership, role capabilities, Canvas permissions, and effective permissions of embedding documents and referenced resources.

## Non-goals

- Replacing ROS-004 Card CRUD or copying Card properties/content into the Canvas.
- Replacing ROS-025 media storage, upload, or lifecycle management.
- General-purpose rich-text document editing; text elements are bounded plain text, not Tiptap documents.
- Automatically deriving or synchronizing Canvas layout from Cards, relationships, timelines, or the World Graph.
- A new general-purpose drawing engine or custom graphics format; use the tldraw package already selected by docs/tech-stack.md.
- Cross-World references, public publishing, or external embeds.
- Simultaneous multi-user scene editing, cursors, and presence in this feature's initial release; ROS-042 owns real-time collaboration. The persisted model must remain compatible with a future collaboration provider.
- Revision browsing/restoration; ROS-054 owns user-facing revision history.
- A new backend service, database, queue, or storage technology.

## Product and architecture decisions

1. **World-scoped first-class resource.** A Canvas has its own stable ID, metadata, lifecycle, and scene version. It is not a Card and is not itself a ROS-009 hierarchy node. The tool entry point is scoped to the active World.
2. **Document embedding is by reference.** A supported ROS-009 document embeds a Canvas through a ROS-010 provider block whose payload contains `canvasId` and presentation options. The embed never copies scene elements. Multiple documents may embed the same Canvas and see its canonical updates.
3. **Two permission checks for embeds.** Rendering or editing an embed requires access to the containing document and read/write access to the referenced Canvas respectively. A document's permission does not grant Canvas access; Canvas membership access does not bypass a more restrictive document permission. An inaccessible Canvas is represented as unavailable without leaking its name or contents.
4. **Canonical references, not duplicated entities.** Card elements store `cardId`; image elements store `mediaId`. Card names and other displayed metadata are resolved from ROS-004 at read time. Image bytes and metadata remain owned by ROS-025. Canvas text, shapes, frames, and strokes are Canvas-owned.
5. **Stable element identity.** Every element and group receives a stable UUID. Repositioning, resizing, reordering, or changing style never changes its ID. References use IDs, never array indices.
6. **Supported element types.** Initial scene elements are `card`, `image`, `text`, `shape`, `frame`, and `draw`. The shape set is limited to rectangle, ellipse, and line. No arbitrary HTML, scripts, event handlers, or arbitrary SVG is accepted.
7. **Groups are first-class scene structures.** A group contains references to existing top-level element IDs and may contain nested groups up to a bounded depth. Elements cannot belong to two groups at the same level. Grouping/ungrouping preserves world-space geometry and child IDs.
8. **Frames organize rather than own content.** A frame is a visual section/container with a title and bounds. Elements may overlap or sit outside frames; frame membership is not a parent-child ownership relationship and moving a frame does not implicitly move its contents unless the user explicitly selects a move-with-contents operation.
9. **Canvas geometry is authored.** Elements store finite world-space x/y coordinates and dimensions. The editor does not recompute or auto-layout the scene on read. Viewport pan/zoom is presentation state and does not alter element geometry.
10. **Coordinate and size bounds.** Coordinates are finite and within +/-1,000,000. Width/height are positive and at most 20,000. Rotation is finite and bounded to +/-360 degrees. Zoom is bounded to 0.05–8.0.
11. **Text and drawing safety.** Text is plain text with bounded length. Freehand strokes contain ordered points with validated color, width, and opacity. SVG/path payloads and executable markup are rejected.
12. **Media deletion safety.** Removing a media asset in ROS-025 must not silently corrupt a Canvas. A missing or inaccessible media reference remains represented as unavailable; the Canvas element is preserved so the user can replace or remove it.
13. **Card lifecycle safety.** Card rename/type changes appear on subsequent reads through canonical lookup. If a Card is archived, deleted, or becomes inaccessible, the element remains with its reference but protected Card data is not exposed. A user may explicitly detach it into a Canvas-owned text/label element.
14. **Atomic scene writes.** The complete bounded scene snapshot is validated and persisted in one database transaction. Each Canvas has a monotonically increasing scene version and strong ETag. A mutation must use If-Match; stale writes return 412 and never silently overwrite.
15. **Separate metadata and scene versions.** Canvas metadata updates and scene edits have separate version boundaries. Renaming a Canvas does not conflict with a scene edit.
16. **Idempotent creation.** Canvas creation accepts an optional Idempotency-Key. Retried creates must not create duplicate Canvases.
17. **Local-first editing.** The client updates the scene immediately and commits a recoverable draft to IndexedDB/Dexie before network synchronization. TanStack Query owns server cache state. ROS-053 coordinates pending writes, retry, replay, and status; it does not replace the Canvas domain API.
18. **No silent last-write-wins.** Stale or incompatible writes retain the local draft and surface a conflict. Recovery offers reload/compare or duplicate-as-new-Canvas; it never silently replaces the server scene.
19. **Soft deletion and recovery.** Removing a Canvas is reversible and follows the existing archive/restore policy. An embed to an archived Canvas renders as unavailable and remains intact. Permanent deletion and retention policy are not defined here.
20. **Authorization is server-side.** The server rechecks account state, World membership, role capability, resource permissions, and document permissions on every read, mutation, and offline replay. UI visibility is not authorization.
21. **No new technology.** Use tldraw, Svelte 5/SvelteKit, TypeScript, TanStack Query, IndexedDB/Dexie, Go, and PostgreSQL as prescribed by the existing stack. Do not add a new canvas library or service.

## Domain model

### Canvas

| Field | Type | Rules |
|---|---|---|
| id | UUID | Server-generated, immutable |
| worldId | UUID | Immutable owning World |
| name | string | Required, trimmed, 1–200 characters; unique among active Canvases in the World, case-insensitive |
| description | string/null | Plain text, maximum 10,000 characters |
| createdBy / updatedBy | UUID | Audit actor |
| createdAt / updatedAt | date-time | Server timestamps |
| deletedAt | date-time/null | Soft-delete timestamp |
| metadataVersion | integer | Monotonically increasing metadata version |
| sceneVersion | integer | Monotonically increasing scene version |

Canvas creation atomically creates an empty scene. The scene version starts at 1.

### CanvasScene

The canonical scene is a bounded JSONB snapshot owned by ROS-024. It contains:
- `elements`: stable element records in deterministic order.
- `groups`: group records with stable IDs and child element/group references.
- `viewport`: optional x/y/zoom presentation state.
- `schemaVersion`: positive integer for forward-compatible migrations.

The server stores the validated canonical snapshot. Clients must preserve unknown future element data when round-tripping a schema version they do not understand; unsupported elements are rendered as unavailable/read-only and cannot be rewritten by an older editor.

### Scene element common fields

- `id`: UUID, stable within the Canvas.
- `type`: one of the supported element types.
- `x`, `y`: finite world-space coordinates.
- `width`, `height`: positive bounded dimensions where applicable.
- `rotation`: optional finite degrees.
- `style`: validated type-specific style only.
- `locked`: optional boolean controlling ordinary editing, not authorization.

### Element payloads

| Type | Payload | Rules |
|---|---|---|
| `card` | `cardId`, optional `displayMode`, optional label override | Same-World canonical Card reference; no copied Card body/properties |
| `image` | `mediaId`, optional crop/focal-point settings, alt text | Same-World ROS-025 media reference; no image bytes in scene JSON |
| `text` | `text`, optional font/size/alignment/color | Plain text, 1–20,000 characters |
| `shape` | `shapeKind`, fill, stroke, strokeWidth | rectangle, ellipse, line only |
| `frame` | `title`, background, border | Section-like visual grouping, not a hierarchy parent |
| `draw` | ordered point list, color, width, opacity | 2–20,000 points per stroke; bounded payload |

The API schema defines exact bounds, enums, and required fields. All style values are validated; arbitrary CSS is not accepted.

### Groups

A group has `id`, `name`, ordered `childIds`, and optional group-level transform. A child ID must refer to an existing element or group in the same Canvas. Cycles, duplicate membership, dangling references, and nesting deeper than 8 are rejected. Group transforms must preserve child geometry when ungrouped.

### Embedded Canvas block

The ROS-010 provider block type is `tool.canvas`, schema version 1:
- `canvasId`: required UUID referencing a Canvas in the same World.
- `viewMode`: `interactive` or `preview`, default `interactive`.
- `showTitle`: boolean, default true.
- `initialViewport`: optional bounded viewport hint; it does not override the saved Canvas viewport.

The block owns only the reference and display configuration. It does not own Canvas scene data. Deleting the block removes only that embed, not the Canvas. Deleting/archiving the Canvas does not delete the block.

## API contract

The authoritative OpenAPI contract is [ROS-024-infinite-canvas.yaml](../contracts/openapi/ROS-024-infinite-canvas.yaml). Routes use `/api/v1`, bearer authentication, UUID identifiers, and the shared `{ code, message, fieldErrors? }` error envelope.

| Method | Path | Purpose |
|---|---|---|
| GET | `/worlds/{worldId}/canvases` | List active Canvases, or archived Canvases with `status=archived` |
| POST | `/worlds/{worldId}/canvases` | Create Canvas and empty scene |
| GET/PATCH/DELETE | `/worlds/{worldId}/canvases/{canvasId}` | Read, update metadata, soft-delete |
| GET/PUT | `/worlds/{worldId}/canvases/{canvasId}/scene` | Read or atomically replace scene |
| POST | `/worlds/{worldId}/canvases/{canvasId}/restore` | Restore an archived Canvas |

List operations use opaque cursors, limits 1–100, and stable ordering. The `status` filter defaults to `active`; listing archived Canvases requires restore permission. A metadata GET for an archived Canvas is available only to callers allowed to restore it, so the client can obtain its current ETag before restoration. Create accepts optional Idempotency-Key. Metadata and scene mutations require If-Match for their respective ETag. The scene PUT is a complete snapshot replacement: stable IDs are retained, new elements may omit IDs and receive server IDs, and omitted existing elements are removed. All references and bounds are validated before committing. The response returns the canonical snapshot and new ETag.

ROS-010 remains the owner of document content-block collection operations. Its generic opaque provider payload supports `tool.canvas`; the Canvas API remains the owner of scene data. A Canvas embed is created, updated, moved, and removed through the existing ROS-010 content-block API, not through a duplicate embed endpoint in ROS-024.

## Authorization

All operations require an authenticated active account. The server derives permissions from the existing World membership, role-capability, document permission, Card, and Media services.

| Operation | Required access |
|---|---|
| List/read active Canvas | Active World membership and `canvas.read` |
| List/read archived Canvas | Active World membership and `canvas.restore` |
| Create Canvas | `canvas.create` |
| Update metadata/scene | `canvas.update` |
| Archive/restore Canvas | `canvas.delete` / `canvas.restore` |
| Read Card element summary | Canvas read plus referenced Card visibility |
| Add/retarget Card element | Canvas update plus ROS-004 Card visibility and applicable write permission |
| Read image element | Canvas read plus ROS-025 asset visibility |
| Add/replace image element | Canvas update plus ROS-025 asset visibility |
| Render embedded Canvas | Effective read access to containing ROS-009 document and Canvas read |
| Edit embedded Canvas | Effective edit access to containing document and Canvas update |

Reuse ROS-002 World membership and role capabilities; ROS-004 Card authorization; ROS-009 effective document permissions; ROS-010 provider-block authorization; and ROS-025 media authorization. A Canvas capability cannot override a more restrictive document permission. Cross-World references are rejected. Missing or inaccessible resources follow the existing non-disclosing 404 behavior; authorization dependency failures fail closed with 503.

## Frontend design

### Entry points and lifecycle

- Add Infinite Canvas to the active World tool environment.
- Provide Canvas list, create, open, rename, description edit, archive, and restore flows.
- The active World remains explicit in navigation and route context.
- Use tldraw as the scene editor and renderer; wrap it in Rossete-owned adapters for persistence, references, permission-aware pickers, and sync.
- Support pointer, touch, and stylus input. Keep tool controls reachable on narrow screens and tablet layouts.

### Editor capabilities

- Add Card through a same-World ROS-004 Card picker. Display canonical Card information and offer navigation only when authorized.
- Add image through the ROS-025 Media Gallery picker; store media ID and crop metadata only.
- Add and edit plain-text elements.
- Add supported shapes and frames.
- Draw freehand using pointer, touch, or stylus.
- Move, resize, rotate, reorder, lock, group, and ungroup elements.
- Support selection, multi-selection, pan, zoom, fit-to-content, undo, and redo.
- Expose an accessible element outline/list for keyboard navigation and selection.
- Use a contextual properties panel for the selected element; validate before local persistence.
- Inaccessible/deleted Cards and media render as unavailable placeholders without leaking protected metadata.

### Embedding

- In a supported ROS-009 document, insert a `tool.canvas` content block using ROS-010.
- Choose an existing Canvas or create a new one in the active World.
- Provide interactive and preview modes.
- Opening an embed navigates to the canonical Canvas editor when the user has access.
- Changes in the canonical Canvas appear in all embeds after query refresh/revalidation.
- Removing an embed removes only the block; it does not archive the Canvas.
- If the Canvas is archived or inaccessible, show an unavailable state with no private metadata.

### Persistence and resilience

- Apply edits optimistically in memory and commit a recoverable scene draft to IndexedDB/Dexie before network submission.
- Debounce scene snapshot writes; flush on explicit save boundaries, editor blur, controlled navigation, and visibility change. Browser unload is best effort only.
- Use scene ETag and If-Match for each server write. The client must not treat request dispatch as server persistence.
- Integrate with ROS-053 resource adapter and status model: clean, local_pending, syncing, saved, offline, conflict, blocked, and error.
- On network/503 failure, retain the local draft and allow retry.
- On 412, retain both local and latest server versions and offer compare/reload or duplicate-as-new-Canvas recovery.
- On validation failure, identify invalid element IDs/fields and retain all unaffected and invalid local content for correction.
- Never silently truncate an oversized scene; block the save and explain the limit.
- Switching Worlds isolates drafts and never replays one World's mutations under another World.

### States and feedback

- Loading: show a non-destructive loading state while metadata and scene are fetched.
- Empty: show a first-element prompt and available insertion actions.
- Read-only: show the Canvas with editing controls disabled when the user has read but not write permission.
- Offline: allow local editing and clearly show that changes are not yet server-saved.
- Conflict: preserve the local draft and explain that a newer server version exists.
- Unavailable: show when the Canvas or a referenced resource cannot be accessed.
- Error: provide a retry path where safe; never clear local content because a request failed.

## Backend design

### Components

- HTTP handlers and strict request/response validation.
- Application services for Canvas metadata CRUD, scene read/write, archive, and restore.
- Domain validation for element schemas, group membership, references, geometry, and scene limits.
- PostgreSQL repositories and migrations following the current server's actual conventions.
- Adapters to ROS-002 authorization, ROS-004 Card resolution, ROS-009 document permission checks, ROS-010 block provider integration, and ROS-025 media authorization.
- Existing audit/change-feed and request-correlation mechanisms.

### Persistence

Use a relational table for Canvas identity/lifecycle and a bounded JSONB scene snapshot, consistent with the existing PostgreSQL/JSONB architecture:

- `canvases`: id, world_id, name, description, creator/updater IDs, timestamps, deleted_at, metadata_version, scene_version.
- `canvas_scenes` (or an equivalent one-to-one JSONB column): canvas_id, schema_version, scene_json, updated_at.

Enforce same-World references in application validation and, where practical, composite foreign-key constraints. Add a partial unique index for active case-insensitive Canvas names per World. Scene writes use a transaction that locks or conditionally updates the Canvas row against the expected scene version, writes the snapshot, increments scene_version, and records the existing audit/change event.

Do not store image bytes, copied Card payloads, or independent embed snapshots in scene JSON. Avoid a separate database or object store.

### Validation and errors

- 400: malformed IDs, query parameters, or request shape.
- 401: missing/invalid authentication or inactive account.
- 403: authenticated caller lacks the relevant World/resource/document capability.
- 404: missing, cross-World, archived where not requested, or inaccessible resource.
- 409: duplicate active name, invalid lifecycle transition, or conflicting group membership.
- 412: stale ETag.
- 422: structurally valid JSON with invalid element type, bounds, reference, geometry, group cycle, or size.
- 428: required If-Match missing.
- 503: database or authorization/media dependency unavailable.

The standard error envelope is `{ code, message, fieldErrors? }`. Never include protected Card/media/document names in errors returned to unauthorized callers.

## Concurrency, limits, and performance

- Metadata and scene have independent ETags.
- Scene replacement is atomic; partial scene persistence is forbidden.
- Initial release uses optimistic concurrency, not collaborative merge. ROS-042 may later add Yjs/Hocuspocus collaboration without changing Canvas identity, reference IDs, or embedding semantics.
- Initial limits: 2,000 elements, 500 groups, 20,000 points per stroke, 8 group nesting levels, and 10 MiB serialized scene. Reject rather than truncate.
- Use lazy scene loading and viewport-based rendering provided by tldraw. Avoid fetching full Card/media bodies for every element; resolve only authorized display summaries.
- Keep API pagination bounded and cache invalidation scoped to the affected Canvas and embed references.

## Acceptance criteria

1. An authorized World member with create permission can create a Canvas in the active World.
2. An authorized user can list, open, rename, describe, archive, and restore Canvases.
3. A user can add, move, resize, edit, group, ungroup, and remove supported elements.
4. A Canvas supports Card references, ROS-025 images, plain text, shapes, frames, and freehand drawings.
5. Card and media references remain canonical; Canvas edits never mutate their source resources.
6. A Canvas can be embedded in a supported ROS-009 document by reference, and all embeds show the same canonical scene.
7. Removing an embed does not remove the Canvas; archiving a Canvas does not silently delete its embeds.
8. Canvas changes are persisted, reopened, and reflected after synchronization.
9. Local edits survive transient network failures and are never silently discarded on validation, conflict, or unavailable states.
10. All operations enforce World membership, role capabilities, and applicable document/resource permissions.
11. Empty, invalid, unavailable, offline, conflict, and error states provide clear feedback.
12. Scene limits and invalid references are rejected without partial persistence or data loss.

## Implementation handoff

### Backend agent

- Add Canvas domain model, migration, repository, service, handlers, and tests.
- Implement the ROS-024 OpenAPI contract exactly.
- Integrate existing World, Card, document permission, content-block provider, and Media Gallery services.
- Implement atomic ETag-guarded scene snapshots, idempotent create, soft archive, and restore.
- Test cross-World/inaccessible references, authorization failures, stale ETags, malformed/oversized scenes, group cycles, and transaction rollback.

### Frontend agent

- Add the World-scoped Canvas list and editor entry points.
- Integrate tldraw through a Rossete adapter; do not build a second canvas engine.
- Implement canonical Card and media pickers, text/shapes/frames/freehand, groups, and accessible selection.
- Implement ROS-010 `tool.canvas` embed rendering and insertion by reference.
- Integrate IndexedDB/Dexie drafts, TanStack Query, ROS-053 save states, ETag conflict recovery, and responsive touch/stylus interaction.
- Test empty, read-only, offline, conflict, unavailable reference, embed, and error states.

## Open implementation notes

- Confirm the exact ROS-010 provider registration convention when implementing the `tool.canvas` block. Its opaque payload model already permits provider-owned blocks; this feature must not create a parallel document-block API.
- Confirm current server runtime and migration conventions from the implementation before coding; the design does not authorize a technology migration.
- Reconcile ClickUp task details and relationships once the connector daily limit resets. The user-supplied dependencies remain the design baseline until then.
