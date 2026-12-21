# ROS-002: Create and manage Worlds

## Status

Proposed — implementation-ready design, subject to backlog confirmation

## Source

- ClickUp task: [ROS-002 — Create and manage Worlds](https://app.clickup.com/t/124ebdj9kx7)
- Backlog ID: ROS-002
- SRS: [§3 Main System Structure, §4.1 Worlds, FR-002, FR-003](../../Rossete_Software_Requirements_Specification.md)
- Dependency: [ROS-001 — Create and manage user accounts](./ROS-001-user-account-management.md). ROS-002 is blocked by ROS-001 as specified in the request.
- API contract: [docs/contracts/openapi/ROS-002-worlds.yaml](../contracts/openapi/ROS-002-worlds.yaml)

**Backlog discovery limitation:** The ClickUp MCP integration was not available in this session. The linked task page did not expose its description, comments, parent/subtasks, or dependency links. This design therefore uses the acceptance criteria supplied in the request and repository SRS. Confirm the full approved task details before implementation and reconcile any additional requirements.

## Problem

Creators need to establish and manage separate creative universes from the Rossete workspace. A World is the shared source container for its documents, Cards, settings, collaborators, and other content; it must be manageable without creating copies or breaking references to that content.

## Scope

### In scope

- Authenticated users can list accessible Worlds and create one.
- World owners and appropriately privileged members can view and update World metadata and supported settings.
- World owners can soft-delete and restore a World.
- World content remains associated with the same World record; removal does not cascade-delete documents, Cards, or authorship.
- World access is checked against active account status, World membership, World role, and applicable document permissions.
- Workspace navigation for listing Worlds, selecting the active World, and opening its settings.
- Persistent updates, optimistic concurrency, audit records, and explicit empty, validation, unavailable, authorization, and error states.

### Out of scope

- Invitations, membership lifecycle, role creation, and role assignment (ROS-040/ROS-041).
- Document and Card CRUD, document-specific sharing, and document permission administration.
- Eras, Projects, publishing, import/export, media galleries, and custom Card types.
- Permanent World/content erasure or retention schedules.
- A new persisted `Workspace` entity. The SRS models a World beneath an account; “workspace context” here means the application shell and currently selected World.

## Product and architecture decisions

1. **World is the canonical shared container.** The World row is authoritative for its identity and metadata. Documents, Cards, and other resources continue to refer to its stable ID; name or theme changes are not copied into those resources.
2. **Removal is reversible soft deletion.** `DELETE` marks a World deleted and hides it from normal active-World lists and workspace navigation. It does not erase the World or its content. An authorized owner can restore it. No automatic purge is defined by this feature.
3. **Creation establishes ownership.** Any authenticated, active account may create a World. The creating account is its initial owner. Membership invitation and subsequent role changes remain owned by ROS-040/ROS-041.
4. **Settings are explicit, not an arbitrary blob.** This capability supports the World name, description, genre, and theme. Other operational settings are added by the feature that owns them; clients cannot write unknown setting keys.
5. **Account roles do not replace World authorization.** `platform_admin` is not a World bypass. The `super_admin` global scope follows the existing ROS-001 design and is still authenticated and audited.
6. **World access does not imply document access.** A World member may open only documents allowed by the member's role and any document-level permission. World CRUD endpoints do not grant, alter, or bypass document permissions.

## Authorization model

All operations require an authenticated active account. The server resolves membership and role from persisted relationships; client-supplied role or account identifiers are never authoritative.

| Actor | List/view active World | Create World | Update World metadata/theme | Delete/restore |
|---|---|---|---|---|
| Authenticated active user | Only Worlds with active membership | Yes; becomes owner | Owner or World admin | Owner only |
| `platform_admin` | Same membership requirement | Yes; becomes owner | Owner or World admin | Owner only |
| `super_admin` | Any existing World, including deleted for administration | Yes; becomes owner | Global administrative access | Global administrative access |
| Editor or viewer member | World details visible to members | Yes, for own new World | No | No |

- World owner and admin roles are the only roles that may change World-level settings. Owner is required for soft deletion, restoration, and ownership-sensitive actions.
- The role names above match the SRS. Their persisted identifiers and role-management flows are defined by ROS-040/ROS-041; this feature must use that service rather than introducing a parallel role model.
- Document APIs must independently evaluate both World membership/role and document-specific permissions. A user who can view the World may still receive `403` for a restricted document.
- For a non-member, a missing World and an inaccessible World both return `404` to avoid disclosing World existence. A known member lacking a mutation permission receives `403`.
- Deleted Worlds are unavailable to ordinary members until restored. Owners may view them in the deleted-World area and restore them; `super_admin` retains global administrative access.

## Data model

### World

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable server-generated identifier |
| `ownerAccountId` | UUID | Initial owner; later ownership transfer is a separate capability |
| `name` | string | Required, trimmed, 1–120 characters |
| `description` | string/null | Optional, up to 2,000 characters |
| `genre` | string/null | Optional, up to 100 characters |
| `theme` | object | Validated supported theme tokens; default theme when omitted |
| `status` | enum | `active`, `deleted` |
| `createdAt` | RFC3339 timestamp | |
| `updatedAt` | RFC3339 timestamp | Updated on every successful mutation |
| `deletedAt` | timestamp/null | Set on soft deletion; cleared on restore |
| `version` | integer | Monotonically increasing resource version for concurrency control |

`theme` is a typed, allow-listed object: optional `colorMode` (`light`, `dark`, `system`) and optional `accentColor` (validated CSS hex color). Theme changes are World metadata changes and do not mutate document content.

### Relationships

- Membership remains a separate World/account relationship with a role reference and active/invited/removed state, managed by ROS-040/ROS-041.
- Documents, Cards, and other World content retain their `worldId` foreign key. Deleting a World does not cascade-delete these records or media.
- There is no `workspaceId` in this first version. The UI's workspace shell selects a World by ID; adding organization/workspace tenancy requires a separate data-model decision.
- Database constraints enforce valid statuses, non-null owner/name, foreign-key integrity, and monotonic version updates.

## API contract

The OpenAPI contract is [docs/contracts/openapi/ROS-002-worlds.yaml](../contracts/openapi/ROS-002-worlds.yaml). All routes use `/api/v1`, require bearer authentication, and return the shared `{ code, message, fieldErrors? }` error shape used by ROS-001.

| Method | Path | Behavior |
|---|---|---|
| `GET` | `/worlds` | List active Worlds visible to the caller; cursor pagination and optional name search |
| `POST` | `/worlds` | Create a World; caller becomes owner (`201`, `ETag`) |
| `GET` | `/worlds/{worldId}` | Retrieve a visible World (`ETag`) |
| `PATCH` | `/worlds/{worldId}` | Update name, description, genre, and/or theme using `If-Match` |
| `DELETE` | `/worlds/{worldId}` | Soft-delete; idempotent for an already-deleted World |
| `GET` | `/worlds/deleted` | List deleted Worlds the caller may restore (owner; super-admin globally) |
| `POST` | `/worlds/{worldId}/restore` | Restore a soft-deleted World (`ETag`) |

### Contract and consistency rules

- A successful create returns the canonical World and an `ETag` derived from its version. The default status is `active`; the server creates initial ownership/membership in the same transaction.
- A successful patch requires `If-Match`. Missing precondition returns `428`; stale version returns `412` with the current resource version and does not apply the update.
- A repeated delete by an authorized caller returns `204` without changing the World version again; authorization is checked before returning the idempotent result.
- World mutation and its audit record commit atomically. Audit entries include actor, World ID, action, changed field names, timestamp, and request correlation ID; they exclude full document content and credentials.
- A successful patch returns the updated canonical representation. Every subsequent World read and World-context response uses that same persisted record.
- Soft deletion and restore update status/version atomically. Existing content keeps its World ID and becomes available again on restore, subject to current membership and document permissions.
- List ordering is stable (`updatedAt` descending, then `id` ascending). Page sizes are bounded (default 25, maximum 100). Deleted Worlds are excluded from `/worlds`.
- Unknown or immutable fields (`id`, `ownerAccountId`, `status`, timestamps, `version`) are rejected. Empty patches are rejected.
- Duplicate World names are allowed; uniqueness is not required by the SRS and names are not identifiers.

## Frontend design

Add a Worlds landing/list view in the authenticated workspace shell and a World context switcher. Selecting a World opens its workspace and all World-scoped routes carry the selected World ID. Do not treat a cached World name or role as an authorization decision.

The World list provides:

1. A create-World action and a form for name, description, genre, and theme.
2. Search and stable paginated results for accessible active Worlds.
3. A deleted-World view for owners, with restore action.
4. World settings for members whose server-authorized capabilities permit updates.
5. Delete confirmation for owners, explaining that the World is removed from normal navigation but its content is retained.

UI states and behavior:

- **Empty:** explain that the user has no accessible Worlds and offer create action where permitted.
- **Loading:** show a non-blocking loading state and preserve the current selected context until a replacement is loaded.
- **Validation:** show field-level messages and retain entered values.
- **Unavailable/network error:** retain form drafts and offer retry; do not report a successful save.
- **Forbidden/not found/deleted:** explain access or availability without exposing inaccessible World details; provide a safe return to the World list.
- **Conflict:** prompt the user to reload the latest version or copy their draft before replacing it.
- **Destructive action:** require explicit confirmation; update navigation only after server success.

The frontend may hide actions using server-provided capabilities, but the API must enforce every permission independently.

## Backend design

### Components

- World HTTP handlers and request/response validation.
- World application service for create, list, get, update, delete, and restore.
- PostgreSQL World repository and schema migration.
- Authorization integration with ROS-001 authentication and ROS-040/ROS-041 membership/role services.
- Audit writer consistent with ROS-001 correlation and transaction conventions.

### Persistence and concurrency

- Store World metadata once in PostgreSQL. Content features reference `world_id`; do not duplicate World metadata into documents or Cards.
- Create World, initial owner membership, and audit record in one transaction so a World cannot be created without its owner.
- Update metadata and audit record in one transaction, incrementing `version`.
- Require an `If-Match` precondition for patch, delete, and restore operations to prevent stale destructive writes. Return a precondition error without overwriting newer content.
- Use a soft-delete marker; do not cascade to or rewrite related content. Database reads for active World content must exclude deleted Worlds unless the caller is restoring/administering them.
- Publish any future World lifecycle event only after commit; the database remains the read source of truth for this capability.

## Error states

| Case | HTTP response |
|---|---|
| Malformed request or invalid UUID | `400` |
| Field validation failure | `422` with field errors |
| No authentication or inactive account | `401` |
| Authenticated member lacks the required role/capability | `403` |
| World missing or not visible to caller | `404` |
| World has already been deleted/restored or transition conflicts | `409` |
| `If-Match` missing on update/delete/restore | `428` |
| `If-Match` stale | `412` |
| Database or dependent authorization service unavailable | `503` |

Every non-success response uses the shared error envelope and a safe, actionable message. The client must preserve drafts on validation, conflict, and unavailable errors.

## Acceptance-criteria mapping

- **World/workspace context:** authenticated workspace list and selected-World context; server validates the World ID and caller access on every request.
- **Create, view, update, removal:** create/list/get/patch/soft-delete operations are defined; restore preserves recoverability.
- **Persistence and reuse:** World metadata is canonical and shared resources reference the stable World ID; soft deletion preserves underlying content.
- **Membership, document permission, role:** every operation checks active account, membership, and World role; document endpoints continue to enforce document permissions independently.
- **Empty, invalid, unavailable, error:** list, forms, destructive flows, and API responses define recoverable states and preserve user drafts.

## Implementation work items

### Frontend

1. Add authenticated Worlds list, search/pagination, empty/loading/error states, and World context switching.
2. Add create and settings forms with metadata/theme validation and draft preservation.
3. Add role-aware update/delete controls, confirmation, deleted-World listing, and restore flow.
4. Handle `401`, `403`, `404`, `409`, `412`, `428`, and `503` without optimistic success or draft loss.
5. Add focused UI coverage for lifecycle flows, permissions, validation, conflict handling, and service errors.

### Backend

1. Add the World schema/migration and repository with versioned updates and soft deletion.
2. Implement the World collection/item endpoints and OpenAPI contract.
3. Implement authenticated World visibility and role checks using existing account/membership services; do not introduce a second role store.
4. Make creation, initial ownership, mutations, and audit records transactional.
5. Add tests for CRUD, ownership, member-role authorization, inaccessible World disclosure, stale writes, deletion/restore, and content-reference preservation.

## Verification

- An active account can create a World and immediately see it in the accessible World list with owner access.
- Users can only list or retrieve Worlds authorized by active membership or the ROS-001 super-admin global scope.
- Only an owner/admin can update World settings; only an owner or authorized super-admin can delete/restore.
- A member with World visibility but without document permission remains denied by the document API.
- Metadata updates persist and are consistent across World list, detail, and any World-context response.
- Stale writes do not overwrite newer changes; error responses preserve client drafts.
- Soft deletion hides the World from normal navigation without deleting its documents, Cards, or authorship; restoration makes retained content available again under current authorization.
- API schema validation and focused backend/frontend tests pass.
