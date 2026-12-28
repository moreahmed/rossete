# ROS-007: Manage Card properties

## Status

Proposed - implementation-ready design, subject to backlog reconciliation

## Source

- Backlog ID: ROS-007
- ClickUp task: ROS-007 — Manage Card properties
- SRS: [§4.4 Properties System; FR-006; FR-008](../../Rossete_Software_Requirements_Specification.md)
- Dependencies:
  - [ROS-004 - Create, view, edit, and delete Cards](./ROS-004-create-view-edit-delete-cards.md)
  - [ROS-005 - Define custom Card types and subtypes](./ROS-005-define-custom-card-types-and-subtypes.md)
  - ROS-006 — Create reusable Card templates depends on ROS-007
- API contract: [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml)

## Problem

Cards need structured, type-aware values that remain canonical when displayed, searched, edited, exported, or referenced by other Cards. Property keys and value kinds must come from the selected Card type, values must be validated at the server, and Card-reference values must stay within the active World and point to accessible Cards.

ROS-007 covers the value lifecycle on a Card. Card type property definitions are configured by ROS-005. General relationship editing and relationship visualization belong to ROS-015 and separate visual tools.

## Scope

### In scope

- Display the property definitions and current values for a selected Card type.
- Enter, view, update, and remove optional property values in Card create/edit flows.
- Validate required properties and typed values against the canonical Card type definition.
- Support text, number, RFC3339 date-time, boolean, option, and same-World Card-reference values.
- Replace or clear an optional property while preserving other Card fields.
- Validate property values on Card creation and update, including type changes.
- Resolve and render Card-reference targets without exposing inaccessible Cards.
- Preserve property drafts through validation, network, authorization, and concurrency failures.

### Out of scope

- Creating, renaming, reordering, or archiving property definitions (ROS-005).
- Reusable Card templates (ROS-006).
- Alias, cover-image, and content-block management (ROS-008 and ROS-004).
- A general-purpose relationship graph, relation-tree editor, automatic relationship synchronization, or relationship-only API (ROS-015).
- Cross-World Card references, external URLs as first-class references, or arbitrary JSON property values.
- Property search and property-based faceted search; this feature supplies canonical values for later search work.
- Bulk property migration or coercion after a type-definition change.

## Product and architecture decisions

1. **Property definitions and values are separate concerns.**
   - ROS-005 owns `CardPropertyDefinition`: key, label, kind, required status, and option list.
   - ROS-007 owns values stored in `Card.properties`, keyed by the stable definition key.
   - Property values are not copied onto the Card with display labels or type metadata.

2. **The selected Card type is authoritative.**
   - Every property value must match an active or historically retained property definition for the Card's canonical type.
   - Unknown keys are rejected.
   - Required definitions must have a value on create and on a type switch.
   - Editing unrelated fields on a Card whose definition is unchanged remains allowed.

3. **Property updates are explicit.**
   - A top-level `properties` object supplied on create or update is treated as the complete desired property map.
   - Omitted keys on a property update remove optional values only; server validation still applies required definitions.
   - `null` is not an accepted property value. Use omission or an empty properties object to clear optional values.
   - An update that omits `properties` leaves property values unchanged.

4. **Type changes require a complete valid property state.**
   - Switching a Card to another active type validates the resulting properties against the destination type.
   - If omitted, the properties map is not silently migrated.
   - A switch may be rejected unless the caller supplies a complete valid property map or the destination definition is compatible with retained values.
   - Switching to an archived type or subtype is rejected.

5. **Card references are IDs, not embedded Card snapshots.**
   - Card-reference values use `{ "cardId": UUID }`.
   - The target must belong to the same World and be visible to the caller.
   - References do not establish new relationship records or synchronize visual-tool edges.
   - A deleted, unavailable, or cross-World target cannot be selected for a new value.

6. **Schema changes are non-destructive.**
   - Removing or changing a property definition through ROS-005 must not silently discard or coerce existing values.
   - A property-definition update that would invalidate existing Card values is rejected with `409`.
   - Existing unrecognized values may be returned without rewriting Card data only as an archival compatibility record; they must not be accepted as new input.

7. **Server state is authoritative.**
   - Cached Card types and local drafts never establish access or property validity.
   - Re-read canonical definitions before mutations and revalidate all values at commit.
   - Authorization, referenced-Card visibility, and type lifecycle are checked by the server.

## Authorization model

All operations require an authenticated active account.

| Operation | Required authorization |
|---|---|
| View Card property definitions and values | Active World access and `cards.read`; applicable parent-document read permission |
| Enter or change properties on create/update | Active World access and `cards.create` or `cards.update`; applicable document write permission |
| Reference another Card | Target Card must be visible to the caller and in the same World |
| Configure property definitions | World-level Card-type management, owned by ROS-005 |

- A World member who can read a Card may view its property values only if document permissions allow the Card context.
- Platform administrators do not bypass World membership or document permissions.
- Super-admin access outside normal membership follows the explicit ROS-002 scope and is audited.
- A caller who cannot see a target Card receives a non-disclosing `404` or `422` field error, consistent with the existing Card API.
- If authorization or referenced-Card lookup is unavailable, mutations fail closed with `503`.

## Data model

### Property definition

Defined by [ROS-005](./ROS-005-define-custom-card-types-and-subtypes.md):

| Field | Type | Notes |
|---|---|---|
| `key` | string | 1-100 characters, stable case-insensitive unique key |
| `label` | string | 1-120 characters |
| `kind` | enum | `text`, `number`, `dateTime`, `boolean`, `option`, `cardReference` |
| `required` | boolean | Value required for valid Cards of this type |
| `options` | string[] | Required only for `option`; unique case-insensitively |

### Property value

Property values are stored in `Card.properties` as a JSON object:

| Kind | Stored shape | Validation |
|---|---|---|
| `text` | string | JSON string |
| `number` | number | Finite JSON number |
| `dateTime` | string | Valid RFC3339 date-time |
| `boolean` | boolean | JSON boolean |
| `option` | string | Exactly matches an active option |
| `cardReference` | object | `{ "cardId": UUID }`; same-World and visible target |

Limits:

- A Card may contain at most 200 property entries.
- Property definition counts and key/label lengths follow ROS-005 limits.
- Text values use no silent truncation; values beyond an applicable future text limit require a documented limit before acceptance.
- Number values must be finite and must not use non-JSON numeric forms.

Card properties, together with the selected type/subtype, are stored with the Card in PostgreSQL JSONB and are updated atomically with the Card version and audit record.

## API contract

ROS-007 uses the existing World-scoped Card endpoints in [ROS-004-cards.yaml](../contracts/openapi/ROS-004-cards.yaml); no separate property-management resource is introduced.

| Method | Path | Property behavior |
|---|---|---|
| `POST` | `/worlds/{worldId}/cards` | Validate `properties` against `typeId` and optional `subtypeId` |
| `GET` | `/worlds/{worldId}/cards/{cardId}` | Return canonical `properties` and canonical Card type data |
| `PATCH` | `/worlds/{worldId}/cards/{cardId}` | Replace `properties` when supplied, or leave unchanged when omitted |
| `GET` | `/worlds/{worldId}/card-types` | Supply definitions used to render and validate properties |

### Contract rules

- `properties` is an object keyed by definition `key`.
- Unknown keys return `422` with a field error at `properties.<key>`.
- Missing required keys return `422` at `properties.<key>`.
- Type mismatches return field-specific `422` errors.
- Option values must match a configured option exactly.
- Date-time values must parse as RFC3339.
- Card-reference values must use `{ "cardId": UUID }`, resolve to an active or visible Card in the same World, and pass Card/view authorization.
- `null` property values are rejected; omit optional properties instead.
- A Card update that supplies `properties` replaces the complete property map. No omitted property is preserved under that operation.
- A Card update that changes `typeId` or `subtypeId` validates the submitted property map against the destination type.
- Reads return the persisted canonical value shape. Numbers may use JSON number serialization; text and date-time values are not transformed.
- Every successful Card mutation increments the Card `version`, updates `ETag`, and commits one audit row in the same transaction.
- Stale writes require `If-Match` and return `412`; missing preconditions return `428`.

## Frontend design

Typed properties appear in Card create/edit/detail surfaces and are generated from the active Card type's `propertyDefinitions`.

### Core flows

1. **Create:** load definitions for the selected type, render one field per property, mark required fields, and submit the property map.
2. **View:** render definitions in their configured order, then append unknown persisted keys safely when historical definitions no longer exist.
3. **Edit:** initialize controls from canonical values, preserve all other draft fields, and update or clear optional values.
4. **Clear:** omit an optional property's key from the submitted property object after the user clears it.
5. **Change type:** reload property definitions and validate the draft against the destination type. Do not silently drop existing values.
6. **Choose Card reference:** present visible same-World Cards, store only the target Card ID, and render its canonical name without copying it.

### Field rendering

- `text`: text input.
- `number`: numeric input with finite-number validation.
- `dateTime`: text or date-time control; submit RFC3339.
- `boolean`: true/false/not-set control.
- `option`: select from type-defined options.
- `cardReference`: same-World Card picker or Card-reference control.

The UI may add a lightweight typeahead for references, but the server remains authoritative for visible targets and final validation.

### UI states and draft behavior

- Loading: keep the Card form usable and show property fields after the type definitions resolve.
- Empty: show "No custom properties" when the selected type defines none.
- Invalid: map field errors to exact property controls and retain the entire draft.
- Unavailable: retain typed values locally and provide retry; never report a successful save.
- Forbidden/not found: show a safe Card or World state and do not expose inaccessible target Cards.
- Conflict: retain the property draft and offer reload/compare/copy-draft recovery after an `If-Match` conflict.
- Archived or renamed type definition: display the canonical archived label/definition and prevent selection of unavailable assignments.
- Offline: cached property values may be viewed with a stale indicator; queued mutations must re-read server state and revalidate authorization and values.

## Backend design

### Components

- Card handlers for create/update request parsing and shared error envelopes.
- Card application service for property normalization and validation.
- Card-type lookup service for canonical property definitions.
- World and document authorization checks reused from ROS-002 and ROS-004.
- Same-World, visible-Card lookup for `cardReference` values.
- PostgreSQL Card repository for JSONB property storage and versioned updates.
- Audit writer for Card property changes.

### Validation flow

1. Resolve the World and active account.
2. Resolve and authorize the destination Card type.
3. Validate the property object shape and bounds.
4. Build a key map from canonical property definitions.
5. Reject unknown keys.
6. Validate required fields and each value against its definition kind.
7. Resolve Card-reference targets and confirm World and visibility.
8. Validate the complete resulting Card state, including type/subtype compatibility.
9. Commit Card data and audit atomically.

Property validation must not mutate or coerce persisted values for the caller. It may normalize JSON number representations and trim only type-definition names/options owned by ROS-005.

### Persistence and consistency

- Store property values as JSONB inside the Card record.
- Do not store duplicate property labels or definition metadata inside each value.
- Store stable definition keys; Card reads resolve labels and kinds through the canonical type.
- Update a Card and its properties under one transaction and one version increment.
- Use `If-Match` for property-bearing updates.
- Revalidate all property values after a type/property-definition change. No background migration is allowed.
- Use idempotency for retried Card creation, as specified by ROS-004.

## Error states

| Case | HTTP response |
|---|---|
| Malformed JSON or invalid UUID | `400` |
| Unknown property, missing required property, wrong value kind, invalid option/date, or invalid reference shape | `422` with field errors |
| No authentication or inactive account | `401` |
| Card/World/reference not visible or caller lacks Card capability | `403` or non-disclosing `404` |
| Property schema compatibility conflict or invalid type switch | `409` |
| Stale `If-Match` | `412` |
| Missing `If-Match` | `428` |
| Authorization, World, Card lookup, or database unavailable | `503` |

All errors use the shared `{ code, message, fieldErrors? }` envelope. Property-field errors must point to `properties` or `properties.<key>` so the frontend can preserve and recover the draft.

## Acceptance-criteria mapping

- **World/workspace context:** Property values are read and written through the selected World and active Card type.
- **Create, view, update, removal:** Cards expose typed properties on create/view/update; optional values are removed explicitly through an updated property map.
- **Persistent consistency:** Values are stored once on the Card and reuse canonical definition keys and stable reference IDs.
- **Typed properties and references:** The server validates all supported kinds and same-World Card references.
- **Membership and permissions:** World and document permissions are checked independently for viewing and mutation.
- **Empty, invalid, unavailable, error:** The UI distinguishes no properties, field validation, inaccessible targets, network failures, stale writes, and conflicts without losing drafts.

## Implementation work items

### Frontend

1. Render typed property controls from `CardType.propertyDefinitions`.
2. Initialize and preserve property drafts on create/edit/detail flows.
3. Implement kind-specific controls and field-error mapping.
4. Add same-World Card-reference selection and canonical target rendering.
5. Clear optional property values explicitly and preserve the draft on failures.
6. Retain property state across type changes, stale writes, offline states, and retry.

### Backend

1. Validate supported property kinds and complete property maps.
2. Enforce definition limits and required properties.
3. Enforce same-World visible Card-reference targets.
4. Revalidate properties on Card type changes.
5. Preserve canonical values and reject unknown keys/null values.
6. Integrate Card property changes with versioning and audit transactions.

## Verification

- A Card can be created with valid values for text, number, date-time, boolean, option, and Card-reference properties.
- Required properties block create/update where the resulting value is missing.
- Invalid kinds, unknown keys, invalid options, malformed dates, and null values return field-level `422` responses.
- Optional property omission removes the value without changing unrelated properties or fields.
- A property update with a stale ETag is rejected without partial mutation.
- Card-reference values cannot target a Card in another World or an inaccessible Card.
- A Card can be edited when a historical property definition is missing or archived without rewriting the stored property object.
- A type switch validates the complete destination property state and rejects invalid switches.
- Property changes commit atomically with Card version and audit updates.
- Invalid, unavailable, forbidden, and stale-write UI states retain the user's property draft.
- Focused frontend/backend tests and OpenAPI validation pass.
