# ROS-025: Manage the World Media Gallery

## Status

Proposed. Decisions marked **(confirm)** need product approval.

## Source

- ClickUp: [ROS-025 — Manage the World Media Gallery](https://app.clickup.com/t/124ebdj9kxy) (Story, high priority, in progress; no comments or subtasks)
- SRS: §4.1, §4.2, §15, §16, FR-043, NFR-005, NFR-008, NFR-009, NFR-014
- Depends on: ROS-002 (complete)
- Blocks: ROS-008 (cover images), ROS-020 (Maps), ROS-024 (Canvas), ROS-029 (Stories), ROS-033 (Story audio)
- Contract: [ROS-025-media.yaml](../contracts/openapi/ROS-025-media.yaml)

## Current state

- ROS-004 leaves upload, browsing and media authorization to this subsystem, and stores only `{ mediaId, crop?, rotation? }` on a Card.
- `server/internal/features/cards` has a `MediaResolver` hook. By default any well-formed UUID is accepted.
- The Card form asks the user to type a media UUID, which contradicts the ROS-004 picker decision.
- There is no media table, endpoint or file storage.

## Scope

**In:** upload, browse, search, tag filter, view, rename, tag, remove and restore images; list where an image is used; a reusable media picker; wiring the Card media resolver.

**Out:** audio (ROS-033), 3D models (ROS-028), editing image bytes, publishing access, folders, bulk operations, import/export, permanent purge, storage quotas.

**Boundary with ROS-008 (confirm):** ROS-025 delivers the picker and the resolver. ROS-008 puts the picker in the Card editor, with crop and rotate preview, replacing the UUID field.

## Decisions

1. **One asset, many references.** An asset belongs to one World and has a stable ID. Consumers store the ID, never a copy or a URL.
2. **Originals are immutable.** Crop and rotation belong to each use, not to the asset. Replacing an image means uploading a new asset.
3. **Images only:** JPEG, PNG, WebP, GIF. The type is detected from the bytes, not the filename or client header. SVG is rejected because it can carry script. `kind` is `image` so other kinds can be added later.
4. **Limits (confirm):** 20 MiB and 40 megapixels per file.
5. **Local filesystem storage** behind a `BlobStore` interface, as `docs/tech-stack.md` prescribes. S3-compatible storage can be added without API changes.
6. **Authenticated delivery.** Bytes are served by the API with the bearer token. The client fetches a blob and creates an object URL. No public or signed URLs.
7. **Thumbnails are made at upload**, longest edge 512 px, never upscaled: PNG if the image has transparency, otherwise JPEG. GIF thumbnails use the first frame.
8. **Orientation.** `width`, `height`, thumbnails and crop coordinates all refer to the EXIF-oriented image. Apply crop first, then rotation.
9. **Removal is a soft delete.** Bytes and references are kept, consumers show "image unavailable", and the asset can be restored.
10. **Usages are derived, not stored.** They are queried from Cards and Card templates, so there is no second index to drift.
11. **Uploads need a connection.** There is no offline upload queue in this version **(confirm)**.

**Dependency note:** WebP decoding and resizing need `golang.org/x/image`. It is a Go library, not a new stack component.

## Authorization

| Operation | Owner, Admin, Editor | Viewer |
|---|---|---|
| List, view, download, list usages | Yes | Yes |
| Upload, rename, tag, remove, restore | Yes | No |
| List or view removed assets | Yes | No |

- `super_admin` has global access, as in ROS-002. `platform_admin` needs World membership.
- Non-members, deleted Worlds and cross-World IDs return `404`. A member without the capability gets `403`.
- Successful responses carry `X-Rossete-Can-Manage-Media: true|false`.

**Known gap (confirm):** ROS-025 asks for document permissions to apply. Media here is visible World-wide, so a Viewer can see an image used only in a restricted document. Usage results are filtered by document read access, but the asset itself is not. Per-asset restrictions should be designed with ROS-041/ROS-043.

## Data model

### `media_assets`

| Column | Type | Notes |
|---|---|---|
| `id` | UUID PK | Server-generated |
| `world_id` | UUID FK | Immutable |
| `name` | text | 1–200, trimmed; defaults to the filename; duplicates allowed |
| `tags` | text[] | At most 20, each 1–50, trimmed, lowercased, unique |
| `kind` | text | `image` |
| `mime_type` | text | Detected |
| `byte_size` | bigint | |
| `width`, `height` | integer | Oriented |
| `sha256` | text | Integrity and idempotency; no deduplication |
| `original_filename` | text | Display only, never used in a path |
| `storage_key`, `thumbnail_key` | text | Built from World and asset IDs; never returned |
| `status` | text | `active` or `deleted` |
| `created_by`, `updated_by` | UUID FK | |
| `created_at`, `updated_at`, `deleted_at` | timestamptz | |
| `version` | integer | ETag source |

Indexes: `(world_id, status, created_at DESC, id)` and GIN on `tags`.

### `media_upload_idempotency`

Primary key `(world_id, actor_id, idempotency_key)`, plus `asset_id`, `sha256`, `created_at`.

### Migration

Use the next free number (currently `0010`) and the existing embedded migration runner. Extend the `audit_events` action check with `media.uploaded`, `media.updated`, `media.deleted` and `media.restored`, keeping every existing action.

## Flows

### Upload

1. Authorize before reading the body; cap the body size.
2. Stream to a temporary file while hashing.
3. Detect the type and read dimensions from the header before full decode, to stop decompression bombs.
4. Decode, make the thumbnail, and move both files to their final keys.
5. Insert the asset, idempotency record and audit entry in one transaction. If it fails, delete the files.

Replaying a key with the same bytes returns the original asset in its current state. The same key with different bytes returns `409`.

### Remove

1. Require `If-Match`.
2. If the asset is used anywhere, including usages hidden from the caller, return `409 media_in_use`.
3. The client shows the visible usages and asks for confirmation, then retries with `confirmInUse=true`.

A reference added between the check and the delete is safe: it renders as unavailable and the asset can be restored.

### Usages

Sources: Card `cover_image`, Card `content_blocks`, and active Card template `content_blocks`. Deleted Cards are excluded. Match `mediaId` at any depth, case-insensitively. Later features (documents, maps, canvas, stories) register their own `UsageProvider`; without that, their references are invisible to this check.

## Changes to Cards

- Implement `cards.MediaResolver`: the asset must be `active` and in the same World.
- **Validate only a newly introduced `mediaId`.** Today `UpdateCard` checks the cover whenever `coverImage` is in the patch. Once removal exists, a client resending an unchanged, removed cover would get `422` and could not save the Card. An unchanged `mediaId` must pass, including with a new crop or rotation.
- Apply the same resolver wherever Card templates accept media references.
- Existing Cards may hold UUIDs that match no asset. Keep them and render them as unavailable.

## Frontend

- **Route:** `/worlds/{worldId}/media`, reached from the World Info panel.
- **Gallery:** thumbnail grid with name search, tag filter, used/unused filter, pagination, and a removed view for managers.
- **Upload:** file chooser and drag and drop, per-file progress and result. A failed file stays in the list for retry with the same idempotency key.
- **Detail:** preview, editable name and tags, size and dimensions, "used in" links, remove or restore.
- **`MediaPicker` component:** search, filter, upload and select; returns the asset to its caller. Viewers cannot upload.
- **Image loading:** one shared component fetches with authentication, caches by asset ID, variant and ETag, and revokes object URLs.
- **States:** loading, empty gallery, no matches, unsupported type, too large, forbidden, unavailable asset, offline (cached images only), and stale edit (keep the input, offer reload).
- Controls work by keyboard and touch; images use the asset name as alt text.

## Backend

- New `server/internal/features/media/`: handler, service, repository (memory and PostgreSQL), `BlobStore`, image processing, usage providers.
- Configuration: `ROSSETE_MEDIA_DIR` (required), `ROSSETE_MEDIA_MAX_UPLOAD_BYTES` (default 20971520).
- Deployment: the media directory needs a persistent volume and must be backed up together with PostgreSQL.
- Check that server timeouts and any Caddy body limit allow a 20 MiB upload.
- CORS must allow `If-Match` and `Idempotency-Key`, and expose `ETag`, `Location` and the capability header.
- Delivery sets `X-Content-Type-Options: nosniff`, `Cache-Control: private, no-cache` and an `ETag`, so every reuse is re-authorized.

**Privacy (confirm):** originals keep their metadata, which can include GPS position, and every World member can download them. Stripping it at upload is the alternative.

## Implementation tasks

The contract lets both sides work in parallel.

### Backend

1. Migration, repository and `BlobStore`.
2. Upload validation, thumbnails and idempotency.
3. List, get, content, update, delete, restore and tag endpoints with authorization, ETags and audit.
4. Usage providers and the `media_in_use` guard.
5. Card and template resolver wiring, including the unchanged-reference rule.
6. README, configuration and tests.

### Frontend

1. Typed API client and authenticated image component.
2. Gallery, upload, detail, removal and restore.
3. `MediaPicker` with a documented interface for ROS-008.
4. States, permissions and tests against a mocked contract.

## Acceptance criteria and verification

| ClickUp criterion | Covered by |
|---|---|
| Used within World context | All routes are under `/worlds/{worldId}` |
| Create, view, update, remove | Upload, list/get/content, patch, delete/restore |
| Persisted and reflected where reused | References by ID; derived usages |
| Membership, document permissions, role | Authorization table; document permissions only partly (see known gap) |
| Clear errors without losing content | Retryable uploads, soft delete, preserved edits |

Tests must show that:

- A Viewer can browse and download but gets `403` on every mutation.
- Another World's asset ID returns `404` and cannot be attached to a Card.
- Spoofed types, SVG, oversized files and decompression bombs are rejected and leave no files.
- A retried upload creates one asset.
- Removing a used image needs confirmation, changes no Card, and restore brings the image back.
- A Card with a removed cover can still be saved.
- Stale or missing `If-Match` returns `412` or `428`.
