# ROS-009: Create and organize documents and folders

## Status

Proposed — implementation-ready design; aligned with the current product backlog and SRS

## Source

- Backlog ID: ROS-009
- ClickUp task: [ROS-009 — Create and organize documents and folders](https://app.clickup.com/t/124ebdj9kxe)
- Backlog: ROS-009, Epic C — Documents, Sections, and Content Blocks; priority P0.
- SRS: [§3 Main System Structure, §5 Document Sections and Content Blocks, §5.2 Organization and Sections, §14.1 Global Navigation, §16.3 Archive, FR-009](../../Rossete_Software_Requirements_Specification.md)
- Dependency: [ROS-002 — Create and manage Worlds](./ROS-002-create-and-manage-worlds.md), completed in the Rossete workspace.
- Downstream consumers include ROS-010 (content blocks), ROS-017 (contextual AI), ROS-024 (Canvas), ROS-026 (Tables), ROS-027 (built-in tools), ROS-029/030 (Quill), ROS-035 (Wiki), ROS-042/043 (collaboration and document sharing), ROS-050/051 (workspace and search), and ROS-053–056 (sync, revisions, archive, import/export).
- API contract: [ROS-009-documents.yaml](../contracts/openapi/ROS-009-documents.yaml).

The current ClickUp task description contains generic capability-level acceptance criteria. The more specific behavior below is reconciled against the approved product-backlog entry and SRS. Task comments and discussion threads could not be fully inspected because the ClickUp daily MCP limit was reached; no unobserved discussion is treated as an architectural decision.

## Problem

Creators need one authoritative World-scoped hierarchy for documents and organizational folders. The World sidebar must let users create, rename, nest, reorder, view, archive, and restore nodes without losing content or breaking references from Cards, tools, Wiki publishing, and other documents.

## Scope

### In scope

- Create documents and folders in the active World.
- View an accessible hierarchy and an individual document or folder.
- Rename a node.
- Move documents and folders within the World.
- Reorder siblings.
- Soft-archive and restore documents and folders.
- Preserve canonical IDs and nested content references.
- Enforce World membership, role, inherited/effective document permissions, optimistic concurrency, and audit records.
- Provide clear empty, loading, validation, unavailable, conflict, authorization, and error states.

### Out of scope

- Editing document content blocks or rich-text content. That is owned by the document/content-block editor.
- Reusable templates and AI-assisted document creation.
- World creation, membership, role management, invitation, or role assignment (ROS-002, ROS-040, ROS-041).
- Cross-World imports/exports.
- Permanent deletion and retention-policy purges.
- Publishing and Wiki section construction.
- Drag-and-drop implementation details for a specific UI library.

## Product and architecture decisions

1. **The hierarchy is World-scoped.** Every node has one immutable `worldId`. Nodes cannot move across Worlds and parent IDs must identify nodes in the same World.
2. **Documents and folders share one canonical tree model.** A `DocumentNode` with `kind=document|folder` avoids parallel ID spaces and duplicate move/navigation behavior. Documents may contain child nodes; folders are organizational containers.
3. **IDs are stable and names are not identifiers.** A rename or move does not rewrite links or references. URLs and cross-content links use the node ID.
4. **Folders and documents are archived, not erased.** Removal changes the node to `archived` and retains IDs, names, parent, children, and content references. Archiving a folder archives its descendant subtree. New writes cannot use archived nodes.
5. **Restore is explicit and safe.** Restoring a document restores that node. Restoring a folder restores the folder and only descendants archived by that same operation. If the original parent is no longer active, restoration fails with `409` unless the caller explicitly sets `restoreAsRoot=true`; that choice restores the selected node at the World root and does not silently relocate descendants. A separately archived ancestor remains a boundary until restored.
6. **One parent and an ordered sibling position are authoritative.** PostgreSQL stores `parentId` and a bounded integer `position`. Each node has at most one parent. Positions are not gaps or externally supplied free-form values; the server normalizes sibling ordering.
7. **Hierarchy depth is bounded.** The initial implementation allows at most 20 levels including the root. The server rejects deeper moves and reports a field-level hierarchy error.
8. **The server owns hierarchy integrity.** The client may maintain a local tree optimistically, but it cannot bypass cycle checks, depth limits, permissions, or stale versions.
9. **Permissions are evaluated for the operation, not inferred from UI state.** The hierarchy is read by effective document/folder permissions. Creating or moving a child requires permission on the destination parent. Editing a node requires its effective write permission.
10. **Server state is authoritative.** IndexedDB/TanStack Query may cache nodes and drafts, but an offline cache never establishes access or a successful mutation.

## Scope and relationship to other features

ROS-009 owns the sidebar hierarchy and node lifecycle. It does not own:

- Document block editing or collaborative Yjs content, which belong to the document editor/block subsystem.
- Cards and their optional `parentDocumentId`, which consume document IDs but do not define hierarchy ownership.
- Card references and mentions, which link to canonical node or Card IDs.
- Wiki navigation, which reads a published representation rather than mutating this hierarchy.
- Membership and role assignment, which use ROS-040/ROS-041 services.

The document hierarchy may contain a document that is the parent of another document or folder. A specialized tool can create or own a document in this tree, but this feature does not alter or validate tool-specific content.

## Authorization model

All operations require an authenticated active account.

The server resolves World membership and effective document permissions from persisted membership and permission services. Account roles and permission claims from the client are never authoritative.

| Operation | Required authorization |
|---|---|
| List/view a node or subtree | Active World membership and effective read permission on the node |
| Create a root node | Active World membership and World-level `documents.create` capability |
| Create a child node | Effective create permission on the destination parent plus `documents.create` |
| Rename/update/reorder | Effective write permission on the node |
| Move a node | Effective move/write permission on the node and effective write permission on the destination parent |
| Archive a node | Effective delete/archive permission on the node and its parent |
| Restore a node | Effective delete/archive permission on the node and effective read/write permission on its destination parent |
| View archived nodes | Effective read permission retained for the node, and authorization to use the archived-node view |

- World owner, admin, and editor roles may create or modify permitted content according to the role-to-capability mapping from the membership system.
- Viewer role has read-only access.
- `platform_admin` does not bypass World membership or document permissions.
- `super_admin` follows the explicit global World scope established by ROS-002 and is audited.
- A parent permission does not override a more restrictive document permission. The effective permission is the intersection of ancestor policy and explicit node policy for deny/read/write/admin operations.
- The server fails closed if World membership or document permission cannot be resolved.
- Missing, inaccessible, or cross-World nodes return `404` to avoid revealing their existence. An authenticated caller who lacks a mutation capability on an visible node receives `403`.

Folder permissions:

- ROS-009 does not introduce a new ACL model. It consumes the existing World membership, role-capability, and document-sharing/permission services (ROS-041 and ROS-043).
- A folder's effective permissions are resolved using the existing permission service. Any inheritance or explicit document override must follow that service's canonical rules; this feature must not invent a parallel policy store.
- Listing a folder never leaks child names or IDs to a caller who lacks effective read permission on those children.
- Archiving or moving a folder requires authorization on the folder, destination, and every affected descendant. The operation is rejected atomically if any protected descendant cannot be moved or archived by the caller.

## Data model

### DocumentNode

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable server-generated identifier |
| `worldId` | UUID | Immutable owning World |
| `kind` | enum | `document` or `folder` |
| `name` | string | Required, trimmed, 1–200 characters |
| `parentId` | UUID/null | Null for a root; stable same-World parent |
| `position` | integer | Stable sibling ordering hint; normalized by the server |
| `status` | enum | `active` or `archived` |
| `archiveOperationId` | UUID/null | Identifies descendants archived by the same folder operation |
| `createdBy` / `updatedBy` | UUID | Account references |
| `createdAt` / `updatedAt` | timestamp | RFC3339 timestamps |
| `archivedAt` | timestamp/null | Set on archive |
| `version` | integer | Monotonic resource version |

The node name is unique only within a sibling set when duplicate names are disallowed. The initial design should reject duplicate names case-insensitively among active siblings. Names across different parent folders and across documents/folders may be reused. If a sibling name is archived, its name may be reused by an active sibling; the archive remains distinct.

For a folder, `parentId` may reference another folder or document. For a document, `parentId` may reference a folder or document, allowing nested documents. No node may have itself or a descendant as its parent.

### Stored relationships

- `world_id` has a foreign key to the World.
- `parent_id` has a same-table foreign key and is nullable.
- Application logic and a hierarchical-depth check prevent cycles and excessive depth.
- Content blocks, Cards, tools, and Wiki/publishing systems refer to `DocumentNode.id`; they do not copy the hierarchy path or node name.
- `archiveOperationId` is retained to restore descendants archived as one folder operation.
- PostgreSQL remains the source of truth for the hierarchy.

No path or name column is stored as canonical location. Ancestor paths are resolved from parent IDs for APIs and navigation.

## API contract

The contract is [ROS-009-documents.yaml](../contracts/openapi/ROS-009-documents.yaml). All routes use `/api/v1`, bearer authentication, `/worlds/{worldId}` scope, and the shared `{ code, message, fieldErrors? }` error envelope. The OpenAPI contract is authoritative for request/response schemas and status codes; this document records the domain behavior and implementation constraints.

List semantics are explicit: omitting `parentId` lists all accessible nodes, `rootOnly=true` lists only root nodes, and a UUID `parentId` lists direct children. `parentId` and `rootOnly=true` cannot be combined. This avoids relying on a nullable query parameter to represent a root selection, which is not reliably expressible by HTTP query strings.

| Method | Path | Behavior |
|---|---|---|
| `GET` | `/worlds/{worldId}/documents/tree` | Retrieve the accessible active hierarchy with bounded depth and cursor/page controls |
| `GET` | `/worlds/{worldId}/documents` | List accessible active nodes with optional parent, kind, query, and pagination |
| `POST` | `/worlds/{worldId}/documents` | Create a document or folder |
| `GET` | `/worlds/{worldId}/documents/{documentId}` | Retrieve a visible active or archived node |
| `PATCH` | `/worlds/{worldId}/documents/{documentId}` | Rename or reorder a node with `If-Match` |
| `POST` | `/worlds/{worldId}/documents/{documentId}/move` | Move a node and optionally set sibling position |
| `DELETE` | `/worlds/{worldId}/documents/{documentId}` | Archive a node or folder subtree with `If-Match` |
| `POST` | `/worlds/{worldId}/documents/{documentId}/restore` | Restore a node or a folder subtree with `If-Match` |

### Response shape

The canonical node includes:

```json
{
  "id": "uuid",
  "worldId": "uuid",
  "kind": "document",
  "name": "Characters",
  "parentId": "uuid|null",
  "position": 0,
  "status": "active",
  "createdBy": "uuid",
  "updatedBy": "uuid",
  "createdAt": "RFC3339 timestamp",
  "updatedAt": "RFC3339 timestamp",
  "archivedAt": "RFC3339 timestamp|null",
  "version": 1
}
```

Folders and documents use the same fields. Folder content is represented by children rather than a block array.

### Contract and consistency rules

- Create validates `kind`, name, parent, and initial position. The operation creates the node and audit record atomically and returns `201`, `Location`, and `ETag`. Optional `Idempotency-Key` values are scoped to account, World, and operation; replaying the same key and same normalized request returns the original result, while reusing it with a different request returns `409`.
- Name validation is `1–200` characters after trimming. Blank names and names that duplicate an active sibling case-insensitively return `422` or `409` as appropriate.
- List responses are stable and do not leak inaccessible nodes. Ordering is `parentId`, `position`, `id`; pagination cursors are opaque and bound to the World, filters, and ordering snapshot. Omitting `parentId` lists all accessible nodes; `rootOnly=true` selects roots; a UUID `parentId` selects direct children.
- Tree reads include only active nodes and preserve each node's canonical ID, not a name-derived path. Archived nodes are retrieved through the list endpoint with `includeArchived=true` or by ID when the caller has archive-view permission. The tree response reports the effective `maxDepth` and whether descendants were truncated. Authorization filtering must not expose inaccessible child names, IDs, counts, or the existence of hidden branches.
- `PATCH` is merge-patch for `name` and `position` only. `position` is a zero-based insertion index in the active sibling set; the server normalizes sibling positions atomically. `id`, `worldId`, `kind`, `status`, timestamps, and `version` are immutable.
- `POST .../move` atomically updates parent, position, and the node version. It returns the canonical node and `ETag`.
- Moving or archiving a folder requires a transaction that validates every affected descendant because protected descendants block the operation. A folder archive assigns one `archiveOperationId` to the folder and active descendants archived by that operation; already archived descendants retain their original archive provenance.
- A stale or missing `If-Match` returns `412` or `428`. Sibling-set mutations must be serialized or protected by a sibling-set revision/lock so concurrent create, move, and reorder operations cannot produce duplicate positions or overwrite a concurrent reorder. A conflict returns `409` or `412` without partial changes.
- Archive and restore are versioned lifecycle operations. A repeated authorized archive of an already-archived node returns `204` without incrementing the version.
- Archive of a document only archives that document. Archive of a folder archives the folder and all active descendants in one operation and stores the same archive-operation ID on those nodes.
- Restore of a document restores it only if its original parent is active, unless the request explicitly sets `restoreAsRoot=true`. Restoring a folder restores the folder and descendants archived by that same operation; independently archived descendants remain archived. If the original parent is archived or missing and root restoration was not explicitly requested, return `409` with no partial changes. When `restoreAsRoot=true`, only the selected node is detached to the World root; descendants are not silently reparented.
- Parent content and audit mutations commit atomically. The API never reports partial hierarchy changes.
- Audit entries include actor, World ID, node ID, action, old/new parent, changed fields, operation ID for subtree actions, timestamp, and correlation ID. They do not include document content or credentials.

## Frontend design

Add a hierarchical Document sidebar to the selected World workspace. The sidebar is available only inside the active World and is filtered by server capability.

### Core flows

1. **Browse:** load the World tree, expand/collapse folders and documents, search locally or through the server, and navigate to a node.
2. **Create folder/document:** choose a parent or root, enter a name, and save. A folder appears immediately after server success; a document opens in the document editor.
3. **Rename:** edit inline or in a form, preserve draft text on validation/conflict/network failure, and save against the node ETag.
4. **Move:** drag or use a move dialog to choose a folder/document parent and sibling position. The UI disables invalid targets and provides a confirmation if protected descendants are affected.
5. **Reorder:** reorder siblings with bounded keyboard and pointer controls. The server normalizes the final positions.
6. **Archive:** confirm the action. A folder confirmation explains that its descendants will be archived in one operation.
7. **Restore:** provide an archived-items view and restore a node or folder. The UI explains if an original parent is no longer active.

### UI states and draft behavior

- **Loading:** show a non-blocking tree skeleton and keep World navigation usable.
- **Empty:** distinguish no nodes from no nodes matching search. Offer create only when authorized.
- **Validation:** show field-level errors and retain names, selected parent, and position.
- **Unavailable/network:** preserve the draft and hierarchical operation intent for retry. Do not remove or move a node until server success.
- **Forbidden/not found:** show a safe message and return to the accessible World tree.
- **Conflict:** retain the draft and show reload/compare/copy-draft recovery. Never silently overwrite a stale move or rename.
- **Archived:** render archived nodes in a separate view and never display them as active sidebar targets.
- **Offline:** cached nodes remain viewable subject to their last known access state. Mutations are disabled unless an established safe offline queue mechanism exists. If queued, a move or rename revalidates World, permissions, parent, depth, and ETag on replay.

The UI may optimistically reorder a sibling only when the operation has a rollback plan and is clearly pending. It must not show a server-confirmed result before a successful response.

## Backend design

### Components

- World-scoped node HTTP handlers and strict request/response validation.
- Document/folder application service for tree/list/create/rename/move/archive/restore.
- PostgreSQL node repository and adjacency-list schema.
- World membership and document-permission integration.
- Audit writer and subtree transaction support.
- Optional cache/event notification after committed hierarchy changes.

### Persistence and transaction boundaries

- Store all nodes in a World-scoped table with `kind`, `parentId`, `position`, status, archive operation, and version.
- Create the node and audit entry in one transaction.
- Rename/reorder updates and audit entries commit atomically.
- Move validates the destination, depth, same-World constraint, cycle safety, position, and permissions before update. Node and affected sibling positions commit in one transaction.
- Folder archive validates descendants, then archives the folder and descendants atomically with one operation ID and a separate audit entry per node.
- Folder restore restores the operation set atomically and requires the original parent chain to be active or the operation to be explicitly resolved to a root.
- ETags derive from node versions. Moving a folder does not require each descendant version to change; the descendant content remains under the same canonical subtree and effective child paths are recomputed.
- Publish a hierarchy-changed event only after commit. Consumers use stable node IDs and must handle archived tombstones.

### Hierarchy validation

- Reject `parentId` not found or not visible to the caller.
- Reject cross-World parent references.
- Reject document/folder cycles.
- Reject depth greater than 20.
- Reject unknown fields and immutable-field changes.
- Normalize sibling positions into a contiguous zero-based range after create, move, and reorder. Serialize mutations per affected sibling set (or use an equivalent optimistic sibling-set revision) to prevent races.
- Reject moves that would change protected descendants without the required authorization.
- Reject duplicate active names case-insensitively within a sibling set; archived names do not reserve the active name. Enforce this check after normalization on create, rename, and move.

## Error states

| Case | HTTP response |
|---|---|
| Malformed JSON or invalid UUID | `400` |
| Blank/overlong name, invalid kind/position, invalid depth, cycle, or invalid archive state | `422` |
| No authentication or inactive account | `401` |
| Caller lacks World, parent, node, or descendant capability | `403` or non-disclosing `404` |
| World/node/parent missing or not visible | `404` |
| Duplicate active sibling name or invalid lifecycle transition | `409` |
| Stale `If-Match` | `412` |
| Missing `If-Match` | `428` |
| Database, hierarchy service, or permission dependency unavailable | `503` |

All failures use the shared error envelope and preserve UI drafts. A partial move or subtree archive must never be surfaced as success.

## Acceptance-criteria mapping

- **World/workspace context:** every route is scoped by `worldId`, and the sidebar operates on the currently selected World.
- **Create, view, update, removal:** create/list/get/rename/move/reorder/archive/restore flows are defined for documents and folders. Document body and block editing remain with ROS-010; this feature owns hierarchy metadata only.
- **Persistence and reuse:** canonical node IDs are retained across rename and move; Cards, tools, and published content refer to stable IDs, not hierarchy paths.
- **Membership, document permission, role:** active account, World membership, effective node/parent permissions, and role capabilities are enforced on every operation.
- **Empty, invalid, unavailable, error:** all UI states preserve drafts and distinguish successful server state from pending or failed operations.

## Implementation work items

### Frontend

1. Add a World-scoped documents/folders sidebar and server-backed tree/list loading.
2. Implement create, rename, move, reorder, archive, restore, search, and archived-items flows.
3. Preserve drafts and hierarchy state across validation, network, conflict, and authorization errors.
4. Integrate document navigation with Card and tool surfaces using canonical document IDs.
5. Add focused tests for nested nodes, cycle/depth prevention, permissions, stale writes, archive/restore, empty states, and keyboard/pointer reordering.

### Backend

1. Add the document-node migration, repository, and same-World/parent constraints.
2. Implement tree/list/create/get/patch/move/archive/restore endpoints.
3. Integrate World membership, role capabilities, inherited/effective document permissions, and safe disclosure behavior.
4. Implement cycle/depth/sibling validation and transactional subtree archive/restore.
5. Implement ETags, audit writes, stable ordering, and hierarchy changed events.
6. Add focused tests for hierarchy CRUD, root/nested moves, cycles, depth limits, permissions, stale writes, folder subtree actions, and cross-World references.

## Verification

- An authorized user can create a document or folder in the selected World and see it in canonical sidebar results.
- A node cannot be moved to itself or a descendant, cross a World boundary, or exceed the depth limit.
- Sibling positions remain stable and normalize after create, move, rename, and reorder.
- Renaming or moving a node does not change canonical IDs or invalidate existing references.
- Archiving a folder archives its descendants with one operation and restores the same operation set safely.
- Archiving a document retains its content references and removes it from active navigation.
- A viewer can navigate permitted nodes but cannot create, rename, move, reorder, or archive.
- A restricted descendant is not exposed in a folder listing or allowed through a caller-unauthorized subtree operation.
- Stale writes and missing preconditions do not alter the hierarchy.
- Failed and unavailable operations preserve all unsaved names and move targets.
- OpenAPI validation and focused backend/frontend tests pass.
