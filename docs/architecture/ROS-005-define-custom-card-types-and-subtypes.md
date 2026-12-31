# ROS-005: Define custom Card types and subtypes

## Status

Proposed — implementation-ready design, pending approved backlog reconciliation

## Source

- Backlog ID: ROS-005
- User story and acceptance criteria: supplied in the feature request
- SRS: [§4.2 Cards, §4.3 Custom Types and Templates, FR-004](../../Rossete_Software_Requirements_Specification.md)
- Dependencies: [ROS-002 — Create and manage Worlds](./ROS-002-create-and-manage-worlds.md) and [ROS-004 — Create, view, edit, and delete Cards](./ROS-004-create-view-edit-delete-cards.md)
- API contract: [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml), extended by this design

**Backlog discovery limitation:** The ClickUp MCP connection attempt was canceled, so the Rossete workspace, ROS-005 task, parent/subtasks, dependencies, and related discussions could not be inspected. This design uses the supplied acceptance criteria and repository SRS. Reconcile it with the approved ClickUp task before implementation.

## Problem

Each World needs its own vocabulary for classifying Cards. Creators must be able to define and maintain types and subtypes that fit the World, then use those definitions consistently when creating, viewing, and editing Cards. The definitions must remain canonical and World-scoped: renaming or retiring a classification must not break existing Card identity or silently discard its data.

## Scope

### In scope

- List, view, create, rename, update, and archive World-specific Card types.
- Add, list, rename, reactivate, and archive subtypes within a type.
- Configure a type's property definitions using the typed property model already specified by ROS-004.
- Use active types and subtypes in Card create/edit flows and filters.
- Keep archived definitions and their stable IDs available when rendering existing Cards.
- Enforce World membership, role, applicable document permissions, persistence, optimistic concurrency, and auditable mutations.
- Provide clear empty, loading, validation, unavailable, authorization, conflict, and error states without losing unsaved edits.

### Out of scope

- Card CRUD, property value entry, Card search, and Card content blocks (ROS-004).
- Reusable Card templates and AI-assisted Guided Templates (separate template capability; SRS §4.3 and FR-007).
- Multi-level subtype trees; a subtype belongs to exactly one type.
- Cross-World/global type libraries, type import/export, and type sharing.
- Publishing or mutating system definitions. The [shared catalog design](./ROS-005-006-card-type-template-catalog.md) defines the immutable system types and subtypes shown next to World-owned definitions.
- Bulk reassignment or transformation of existing Cards after a type-definition change.
- Permanent deletion or reuse of archived identifiers.

## Relationship to ROS-004

ROS-004 already defines the World-scoped `/card-types` resource, Card type/subtype data, property definitions, authorization, ETags, and audit conventions in `ROS-004-cards.yaml`. ROS-005 owns the product capability and clarifies the lifecycle and UI behavior for those definitions; it does not introduce a parallel resource or duplicate endpoints.

The existing `GET`, `POST`, `PATCH`, and `DELETE` Card-type operations are the API surface for ROS-005. Type creation may include initial subtypes and property definitions. A type `PATCH` may update its name and property definitions and may include the complete active subtype set. When `subtypes` is omitted, subtype state is unchanged. When present, listed subtype IDs are retained/renamed or reactivated, entries without IDs create subtypes, and previously active IDs omitted from the complete set are archived. Existing archived subtypes remain archived unless explicitly reintroduced by ID. The response lists active and archived subtypes with their status.

Every mutation of a type or its subtypes uses the type's ETag and increments its version. `DELETE /card-types/{typeId}` archives the type. The contract remains in the ROS-004 OpenAPI file because the type is an aggregate used by that feature's Card operations.

## Product and architecture decisions

1. **Custom definitions belong to a World.** Each custom type has one immutable owning World. Published system types appear alongside the local definitions and are read-only. Legacy World definitions retain their IDs and World ownership.
2. **One canonical definition is reused.** Cards store stable `typeId` and optional `subtypeId`; they do not copy type/subtype names. Reads resolve current names and status from the canonical definition.
3. **Only active definitions are selectable for new assignments.** Active members can view active type/subtype choices. Archived definitions are omitted from normal selection lists but remain available in detail/administrative reads for rendering historical Cards.
4. **Archiving preserves existing Cards.** A type can be archived even when Cards reference it. Those Cards remain readable and may be edited without changing the archived type/subtype assignment. New Cards cannot select an archived type or subtype, and an existing Card cannot be switched to an archived assignment. This resolves ROS-004's ambiguity between archival preserving existing Cards and archiving only unused types.
5. **Removal is reversible archival, not physical deletion.** Type and subtype IDs are retained, references are not cascaded, and definitions can be reactivated by an authorized manager. Names become available for reuse only among active definitions; an archived ID remains reserved.
6. **Subtypes are a single level.** A subtype is owned by one type. It cannot be moved to another type; create a new subtype under the destination type instead. Existing Card references to an archived subtype remain intact.
7. **Property schema changes are non-destructive.** A change that would invalidate existing Card values is rejected with `409`; no values are coerced, dropped, or silently migrated. A dedicated migration workflow would require a separate design.
8. **Templates remain separate.** A type may define structured properties, but it does not own reusable content-block templates in ROS-005. Template selection and AI restructuring remain separate capabilities.
9. **Server state and authorization are authoritative.** Cached definitions may support offline display, but cannot grant access, make an archived definition selectable, or determine mutation rights.

## Authorization model

All operations require an authenticated active account. The server resolves World membership, role, and capabilities from persisted relationships; request bodies and cached client roles are never authoritative.

| Operation | Required authorization |
|---|---|
| List active types/subtypes | Active World access and `cards.read` |
| View a type, including archived definitions | Active World access and `cards.read` |
| Create or update a type/subtype/property definition | Active World access and the World-level Card-type management capability, normally owner/admin |
| Archive/reactivate a type or subtype | Same Card-type management capability |

- `platform_admin` does not bypass World membership. `super_admin` follows the explicit global World scope in ROS-002 and access is audited.
- Card-type management is a World-level operation. It does not grant write access to documents or existing Cards.
- Card mutation endpoints independently enforce the relevant Card and document permissions. Archiving a definition does not bypass those checks.
- A non-member or caller without visibility receives the established non-disclosing `404`. A visible member lacking management capability receives `403`.
- An authorization-service failure fails closed; it is not treated as an empty permission set or successful mutation.

## Data model

### Card type

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable stable identifier |
| `scope` | enum | `system`, `world` |
| `worldId` | UUID/null | Immutable owning World UUID for a World type. Null for a system type. |
| `name` | string | Required, trimmed, 1–120 characters. World names are unique case-insensitively among active World-owned types in the same World. |
| `subtypes` | object[] | Stable subtype identities and names; each belongs to this type |
| `propertyDefinitions` | object[] | Typed property keys, labels, required status, and allowed options, using ROS-004 validation rules |
| `status` | enum | `active`, `archived` |
| `createdAt` / `updatedAt` | timestamp | RFC3339 timestamps |
| `version` | integer | Monotonically increasing aggregate version used for ETags |

### Subtype

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable stable identifier |
| `typeId` | UUID | Immutable owning type |
| `name` | string | Required, trimmed, 1–120 characters; unique case-insensitively among active subtypes within the type |
| `status` | enum | `active`, `archived` |

Card type and subtype status are independent. Archiving a type makes all its subtypes unavailable for new assignments, without changing their persisted subtype status. When a type is reactivated, its still-active subtypes become selectable again; archived subtypes remain unavailable until reactivated.

The backing store remains the ROS-004 PostgreSQL Card-type aggregate. Subtype IDs must be persisted rather than regenerated on reads or renames. Foreign-key or application-level constraints ensure subtype ownership and Card references stay within the same World. A type or subtype cannot be physically removed while any Card or retained audit/reference data uses its ID.

## API contract

ROS-005 uses [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml), which already defines these World-scoped endpoints:

| Method | Path | ROS-005 behavior |
|---|---|---|
| `GET` | `/worlds/{worldId}/card-types` | List active types and active subtypes available for selection |
| `POST` | `/worlds/{worldId}/card-types` | Create an active type, optionally with initial subtypes and property definitions |
| `GET` | `/worlds/{worldId}/card-types/{typeId}` | Retrieve type and subtype definitions, including archived states |
| `PATCH` | `/worlds/{worldId}/card-types/{typeId}` | Update the type, property definitions, and optionally the complete active subtype set using `If-Match` |
| `DELETE` | `/worlds/{worldId}/card-types/{typeId}` | Archive the type using `If-Match`, even when existing Cards reference it |

### Contract and consistency rules

- Create validates and persists the type and initial subtypes atomically. The creator receives the canonical resource and `ETag`.
- World type names are unique case-insensitively among active World-owned types in the same World. Subtype names are unique case-insensitively among active subtypes in the same type. Duplicate active names in the same scope return `409` for World writes. Archived names may be reused.
- System definitions can be read through the World API. The API rejects system type updates and archival with `403 system_card_type_read_only`.
- `PATCH` is merge-patch: omitted top-level fields are unchanged. If `subtypes` is included, it describes the complete desired active set. Existing IDs are retained and may be renamed or reactivated; a new entry omits `id`; an active subtype omitted from the set is archived. IDs owned by a different type are rejected.
- A subtype rename or archive is a type-aggregate mutation and requires the current `If-Match`. A stale ETag returns `412` without applying any portion of the change. A missing precondition returns `428`.
- The type's `version` increments once per successful mutation, including subtype changes. Type data, version, and audit entry commit atomically.
- `DELETE` archives a type whether or not Cards currently reference it. Repeated archive is idempotent after authorization and does not create duplicate audit entries or increment the version again.
- Type and subtype names are not identifiers. Existing Cards resolve labels through stable IDs; rename updates the label everywhere on the next canonical read without rewriting Cards.
- Card create/type-change validation accepts only active type/subtype definitions. A Card retaining an archived type or subtype may be read and edited in unrelated fields. A request changing its classification must choose an active assignment.
- Property-definition updates that invalidate values on existing Cards fail with `409` and do not modify the definition. Responses must not reveal inaccessible Card content or identifiers.
- Successful reads and writes return canonical persisted values. All mutations emit audit events containing actor, World ID, type ID, action, changed field names, timestamp, and correlation ID, but not Card content or credentials.
- Unknown fields, immutable IDs/World ownership, blank names, invalid property schemas, and cross-World or wrong-parent subtype references are rejected. Input is validated, never silently truncated.

## Frontend design

Add a **Types** panel to the selected World's settings area, consistent with the World settings shell in ROS-002 and the World-context Card flows in ROS-004.

### Main flows

1. **Browse:** list active types and subtypes, with an empty state and a separate access path to archived definitions for authorized managers.
2. **Create type:** enter a name, define optional subtypes and supported property definitions, review validation, and save as one type aggregate.
3. **Edit type:** rename it, edit supported property definitions, and maintain the subtype set. Clearly distinguish active and archived subtypes.
4. **Archive subtype:** confirm the action and explain that existing Cards keep their subtype while new assignments cannot use it.
5. **Archive type:** confirm the action and explain that existing Cards remain intact and editable, but new Cards cannot use the type.
6. **Reactivate:** restore a type or subtype by ID; reactivation restores future availability without rewriting Cards.
7. **Use in Card flows:** ROS-004's type/subtype selector displays only active choices and renders retained historical labels for existing Card details.

### UI states and draft behavior

- **Loading:** show a non-blocking state and keep current World navigation usable.
- **Empty:** distinguish a World with no active types from an empty subtype list; offer type creation only when authorized.
- **Validation:** show field-level messages and retain every entered field and subtype row.
- **Unavailable/network:** preserve the draft and offer retry; do not report a successful save.
- **Forbidden/not found/deleted World:** show a safe message and return path without exposing inaccessible definitions.
- **Conflict:** keep the draft and offer reload/latest-version comparison or copy-draft recovery. Never silently overwrite.
- **Archive confirmation:** explain effects on new assignments and existing Card references before confirming.
- **Offline:** cached definitions may be viewed as potentially stale. Type/subtype mutations are queued only if the client already has an established safe offline mutation mechanism; on retry, the server rechecks current authorization and ETag. Otherwise, disable mutation while offline and preserve the draft for retry.

The frontend may use server-provided capabilities to hide actions, but every API mutation independently enforces authorization. Changes to type data update/invalidate the World-scoped type and Card queries after a confirmed server response.

## Backend design

### Components

- Reuse the ROS-004 Card-type HTTP handlers, application service, repository, and schema; do not create a second type-management module or table.
- Extend type/subtype validation and serialization to expose lifecycle status and preserve stable subtype IDs.
- Reuse ROS-002 World access and role resolution, ROS-004 Card/document permission checks, ETag/versioning, error envelope, and audit conventions.
- On type-definition mutations, validate property compatibility against existing Cards before commit.

### Persistence and transaction boundaries

- Persist each successful type/subtype change with one parent type version increment and one audit record in the same transaction.
- Preserve archived types/subtypes and foreign-key references. Do not cascade archival into Cards, documents, properties, or Card references.
- Type creation and initial subtypes/property definitions commit atomically; failures leave no partial type.
- After commit, invalidate or publish the existing Card-type changed event if the ROS-004 service already provides one. PostgreSQL remains the source of truth; events are notifications, not an alternate state store.

## Error states

| Case | HTTP response |
|---|---|
| Malformed JSON or invalid UUID | `400` |
| Blank/overlong name, invalid subtype, or malformed property definition | `422` with field errors |
| No authentication or inactive account | `401` |
| Visible member lacks Card-type management capability | `403` |
| World/type missing or not visible to caller | `404` |
| Duplicate active name, property-schema incompatibility, or invalid lifecycle change | `409` |
| Stale `If-Match` | `412` |
| Missing `If-Match` | `428` |
| Database or required authorization dependency unavailable | `503` |

All errors use the shared `{ code, message, fieldErrors? }` envelope. Failed validation, unavailable-service, and conflict responses do not discard the user's local draft or present a success-shaped result.

## Acceptance-criteria mapping

- **World/workspace context:** the active `worldId` controls which World definitions are available and mutable. System definitions are shared across Worlds and read through the same API.
- **Create, view, update, removal:** World-scoped type operations create/read/update/archive types; type updates manage subtype creation, rename, reactivation, and archival.
- **Persistent and consistent reuse:** stable IDs and canonical names are stored once; Cards and all consumers resolve the same definition, and archival preserves existing references.
- **Membership, document permissions, role:** type management checks active account, World membership and management role; Card and document APIs continue to enforce their own document permissions.
- **Empty, invalid, unavailable, error:** the settings panel distinguishes empty states, validates without truncating, retains drafts on failures, and provides conflict/archive feedback.

## Implementation work items

### Frontend

1. Add a World-scoped type settings panel using the existing Card-type API.
2. Implement type create/view/update/archive/reactivation and subtype create/rename/archive/reactivation.
3. Integrate active-only selectors and archived-label rendering with ROS-004 Card flows.
4. Preserve drafts through validation, network, authorization, and stale-version failures.
5. Add focused tests for lifecycle actions, role gating, validation, conflicts, and existing Card references after archival.

### Backend

1. Extend the existing ROS-004 type contract/model with subtype lifecycle status and complete-set subtype update semantics.
2. Enforce stable subtype IDs, active-name uniqueness, same-World ownership, and active-only assignment rules.
3. Allow type archival when Cards reference it; preserve old assignments while blocking new ones.
4. Keep schema compatibility checks, aggregate ETags, audit writes, and mutations transactional.
5. Add focused tests for CRUD/archive/reactivation, duplicate names, stale writes, property-definition compatibility, and Card-reference preservation.

## Verification

- An authorized World manager can create, view, rename, archive, and reactivate a type and its subtypes.
- Members can view and select active definitions but cannot mutate them without the World-level management capability.
- A type or subtype from another World or parent type cannot be assigned or modified.
- Archiving a type/subtype referenced by Cards retains those Cards and their stable IDs/labels while preventing new assignments.
- Editing an existing Card without changing its archived classification succeeds; changing it to an archived classification is rejected.
- Renaming or reactivating a definition updates canonical reads consistently without rewriting Card records.
- Invalid property-schema changes and stale ETags do not partially mutate data.
- Failed or unavailable mutations preserve user drafts and do not appear successful.
- Focused backend/frontend tests and OpenAPI validation pass.
