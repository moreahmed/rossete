# ROS-003: Configure World preferences and appearance

## Status

Proposed - implementation-ready design

## Source

- Backlog ID: ROS-003
- SRS: [§4.1 Worlds](../../Rossete_Software_Requirements_Specification.md), [§7.4 AI Policies](../../Rossete_Software_Requirements_Specification.md), [§14.3 World Info Panel](../../Rossete_Software_Requirements_Specification.md), [§14.5 Visual Customization](../../Rossete_Software_Requirements_Specification.md), FR-048
- Dependency: [ROS-002 - Create and manage Worlds](./ROS-002-create-and-manage-worlds.md)
- API contract: [docs/contracts/openapi/ROS-003-world-preferences.yaml](../contracts/openapi/ROS-003-world-preferences.yaml)

**Discovery limitation:** The supplied backlog description and acceptance criteria are the approved source available for this design. The ClickUp MCP integration was unavailable, so comments, parent/subtasks, and any additional task acceptance criteria could not be reconciled. No conflicting requirement has been found in the repository.

## Problem

Members need to configure options that affect how a specific World behaves and appears. These settings must have predictable defaults, persist with the World, apply consistently across the workspace, and remain separate from the member's personal account settings.

The capability has two responsibilities:

1. Control World-level AI and recognition behavior.
2. Control the workspace appearance for the selected World.

## Scope

### In scope

- View the effective preferences and appearance for an active World.
- Update AI assistance, entity-detection, and auto-linking preferences.
- Update the workspace color mode and accent color.
- Preview appearance changes locally before saving.
- Reset preference overrides to documented defaults.
- Preserve unsaved drafts across validation and recoverable service errors.
- Apply authorization, optimistic concurrency, audit, and error conventions used by ROS-002.

### Out of scope

- Personal account-theme preferences.
- Custom Wiki appearance and Quill-specific fonts/backgrounds beyond the minimum workspace theme fields.
- Card and document recognition behavior implementation.
- AI provider selection, model selection, prompt management, and external AI privacy policy configuration.
- Media gallery, custom Card types, publishing settings, import/export, and archived-document controls.
- World creation, metadata, soft deletion, and restoration; those remain in ROS-002.
- Editing preference values when the World is deleted.

Custom Wiki appearance and Quill styling may extend this resource in a later feature, but they are not silently added to the first implementation.

## Product decisions

1. **Preferences belong to the World, not the account.** Every active member of the World receives the same effective World preference and appearance settings. Personal account presentation is a separate capability.
2. **Defaults are server-owned.** The API creates effective defaults with each World and returns the complete effective representation. The client must not infer missing values.
3. **AI controls are gates, not authorization.** The server stores and exposes preference values, but AI feature handlers must also enforce authentication, membership, document permissions, and user approval of AI-generated changes.
4. **Preferences do not modify lore.** Changing AI, detection, or linking preferences must not alter Cards, documents, detection suggestions, or established content.
5. **Appearance is consistent but document tools may remain scoped.** Workspace appearance must update the shell and supported World surfaces. A later Wiki or Quill appearance system must explicitly own its own CSS/tokens and must not be confused with this setting.
6. **Reset is reversible at the settings layer.** Reset removes preference overrides and restores defaults; it does not delete the World or any user content.
7. **The World version is the concurrency version.** Preference mutations increment the World `version` and use the same `If-Match`/`ETag` conventions as ROS-002 metadata mutations.

## Effective defaults

| Setting | Default | Purpose |
|---|---|---|
| `ai.assistantEnabled` | `true` | Enables the contextual AI assistant entry point. |
| `ai.entityDetectionEnabled` | `true` | Enables recognition of possible entities. |
| `ai.autoLinkingEnabled` | `true` | Enables linking of recognized existing Cards. |
| `appearance.colorMode` | `system` | Uses light, dark, or system appearance. |
| `appearance.accentColor` | `null` | Uses the product default accent. |

The AI defaults preserve the SRS statement that AI assistance is optional while keeping existing behavior available. A future privacy or provider feature may change defaults only through an approved design decision.

## Authorization model

All operations require an authenticated active account.

| Actor | View preferences | Update/reset preferences | Use preference-controlled feature |
|---|---|---|---|
| World viewer/editor/admin | Active member with World view access | Owner or World admin only | Member must also satisfy the feature's document permissions |
| World owner | Yes | Yes | Yes, subject to document permissions |
| `platform_admin` | Ordinary membership required | Ordinary World admin/owner role required | Same ordinary feature permissions |
| `super_admin` | Global World scope | Global administrative access, audited | Authenticated and feature-authorized global access only |

The server resolves membership and role relationships; the client does not submit an authorization or role field. A non-member receives `404`, and a member lacking mutation permission receives `403`.

AI features must additionally check document-level permissions. Updating a World preference is not a grant of document access.

## Data model

Preferences are stored with the World, but are isolated from World metadata fields.

| Field | Type | Notes |
|---|---|---|
| `worldId` | UUID | Immutable World reference |
| `ai.assistantEnabled` | boolean | Effective World setting |
| `ai.entityDetectionEnabled` | boolean | Effective World setting |
| `ai.autoLinkingEnabled` | boolean | Effective World setting |
| `appearance.colorMode` | enum | `light`, `dark`, or `system` |
| `appearance.accentColor` | string/null | Six-digit hex color or `null` |
| `updatedAt` | RFC3339 timestamp | Successful preference mutation time |
| `version` | integer | Shared World resource version |

The first migration adds a typed `preferences` JSONB column to `worlds`, initialized with server defaults, plus database object/enum constraints and application validation. Unknown JSON keys are rejected at the API and database-constraint boundaries where practical.

A preference mutation and the World version increment commit atomically with one audit record. Audit entries include actor, World ID, action, changed preference paths, timestamp, and correlation ID. Audit entries must not include AI prompts or content.

Suggested audit actions:

- `world.preferences.updated`
- `world.preferences.reset`

## API contract

The contract is [ROS-003-world-preferences.yaml](../contracts/openapi/ROS-003-world-preferences.yaml).

All routes use `/api/v1`, require bearer authentication, and use the shared Rossete error envelope.

| Method | Path | Behavior |
|---|---|---|
| `GET` | `/worlds/{worldId}/preferences` | Get effective preferences and appearance |
| `PATCH` | `/worlds/{worldId}/preferences` | Merge-patch supported preferences with `If-Match` |
| `DELETE` | `/worlds/{worldId}/preferences` | Reset preferences to server defaults with `If-Match` |

### `WorldPreferences`

```json
{
  "worldId": "uuid",
  "ai": {
    "assistantEnabled": true,
    "entityDetectionEnabled": true,
    "autoLinkingEnabled": true
  },
  "appearance": {
    "colorMode": "system",
    "accentColor": null
  },
  "updatedAt": "2026-12-22T18:42:28Z",
  "version": 3
}
```

### Merge-patch behavior

Example:

```json
{
  "ai": {
    "assistantEnabled": false,
    "entityDetectionEnabled": false
  },
  "appearance": {
    "colorMode": "dark",
    "accentColor": "#4A88A0"
  }
}
```

- Nested objects are merge-patched; omitted fields remain unchanged.
- Explicit `null` removes the accent color and restores the product default.
- `colorMode` must be `light`, `dark`, or `system`.
- `accentColor` must be a six-digit hex color or `null`.
- All other JSON fields are rejected.
- An empty object or a patch with no effective change is rejected.
- A successful mutation returns the canonical preference resource and a new `ETag`.

Because appearance and preference values share the World aggregate, updating this endpoint increments the same World version used by ROS-002 metadata and theme mutations.

### Reset behavior

`DELETE` restores the effective defaults in the table above.

- It requires an authenticated World owner, World admin, or authorized super-admin.
- It is idempotent for an already-default configuration and must not increment the version or create a second audit entry.
- If the reset changes values, it updates `world.preferences`, increments `world.version`, and commits `world.preferences.reset`.
- Deleted or inaccessible Worlds are rejected through the normal World access rules.

## Consistency and propagation

1. The preference endpoint is the source of effective World preference values.
2. The World settings UI reads this endpoint after the selected active World loads.
3. A successful mutation updates the same canonical values used by the selected World shell.
4. `PATCH` and reset responses update the server state and `ETag` atomically.
5. Appearance changes apply after the save succeeds, not optimistically.
6. If an appearance token is unsupported or not yet implemented by a shell component, the component must retain a neutral fallback and must not persist an invalid value.
7. AI handlers re-read or otherwise receive server-authoritative values. Local UI state cannot enable AI features or recognition behavior by itself.
8. Document, revision, and Card content is never copied or rewritten as a side effect of preference changes.

## Frontend design

Add a `Preferences` section to the existing authenticated `/worlds/[worldId]/settings` page.

### Layout

- Theme preview with light, dark, and system options.
- Six-digit accent color input plus live preview swatch.
- AI controls:
  - Contextual AI assistant
  - Entity Detection
  - Auto-linking
- Reset defaults action with explicit confirmation.
- Save and reset controls available only to owner/admin capabilities; hide from unauthorized members but keep server enforcement.

### Interaction

- Read preferences and preserve a separate form draft.
- Apply local preview only while the form is dirty.
- Cancel preview and restore the saved server value.
- Save through `PATCH` with the current `If-Match`.
- Reset through `DELETE` after confirmation.
- Update the active shell appearance only after server success.
- Never optimistically disable or enable AI behavior.

### UI states

- **Loading:** keep navigation and existing appearance stable; show a non-blocking settings loading state.
- **Empty:** display documented defaults rather than a blank or zero-value form.
- **Invalid:** retain drafts and show field-level messages.
- **Unauthorized:** show a safe permission state; do not expose controls or unavailable preference values.
- **Not found/deleted:** explain that the World is unavailable and link back to active Worlds.
- **Network/unavailable:** preserve drafts and offer retry.
- **Conflict:** keep the draft, offer reload latest or copy draft, and never silently overwrite the server version.
- **Reset confirmation:** explain that World preference overrides are removed and default behavior restored.
- **Reset failure:** preserve the current form and retry/reset state.

## Backend design

### Components

- World-preferences HTTP handlers.
- Preference application service.
- Typed preference/appearance model and strict merge-patch parser.
- PostgreSQL migration and repository operations.
- World authorization integration from ROS-002/ROS-040.
- Audit writer and World domain events.

### Persistence

- Store effective preferences as typed JSONB on the World aggregate or in a one-to-one table owned by the World aggregate.
- Use the existing World row version for optimistic concurrency.
- Create default preferences in the same transaction as World creation.
- Update preferences and World version and write the audit entry in one transaction.
- Reset defaults and audit only when effective values differ.
- Ensure preference reads reject deleted/inaccessible Worlds under active-World rules.
- Add a database constraint or application guard for known keys and enum values.

### Validation

- Reject unknown top-level and nested keys.
- Reject non-boolean AI values.
- Reject invalid color mode values.
- Reject malformed hex values.
- Reject an empty patch.
- Trim no free-text values; preferences contain no free-text fields.
- Return `422` with field paths for validation failures.

## Error states

| Case | HTTP response |
|---|---|
| Invalid UUID or malformed JSON | `400` |
| Unknown field or invalid value | `422` with field errors |
| No authentication or inactive account | `401` |
| Authenticated member lacks owner/admin capability | `403` |
| World missing, deleted, or inaccessible | `404` |
| Reset/update conflict with current state | `409` |
| `If-Match` missing | `428` |
| `If-Match` stale | `412` |
| Preference store or authorization dependency unavailable | `503` |

Every response uses the shared `{ code, message, fieldErrors? }` error envelope. Network errors must not be represented as successful saves.

## Acceptance-criteria mapping

- **World/workspace context:** preferences are loaded under the active World ID and rejected for deleted or inaccessible Worlds.
- **Create/view/update/removal:** World creation initializes defaults; GET displays effective values; PATCH updates values; DELETE resets them.
- **Persistent reuse:** updates remain in one canonical World preference representation and are reused by shell, AI, detection, and linking consumers.
- **Membership/document permissions/role:** view requires World access; mutation requires owner/admin or super-admin scope; feature use adds feature/document authorization.
- **Empty/invalid/unavailable/error:** defaults avoid blank state, strict validation preserves drafts, and retry/conflict/dependency states have explicit feedback.

## Implementation work items

### Frontend

1. Add preference loading and typed API support.
2. Add appearance preview and AI preference controls to World settings.
3. Apply saved appearance at the active World shell level.
4. Implement reset confirmation and conflict/draft preservation.
5. Gate preference-controlled UI from server capabilities and feature responses.
6. Add focused tests for defaults, save/reset, authorization, validation, stale versions, and unavailable states.

### Backend

1. Add the preferences JSONB migration and constraints.
2. Initialize defaults during World creation.
3. Implement strict preference parsing and validation.
4. Implement GET/PATCH/DELETE preference endpoints.
5. Use the World version for optimistic concurrency.
6. Add transactional preference audit and domain events.
7. Add tests for defaults, active/deleted World access, role authorization, merge semantics, reset, stale writes, and invalid fields.

## Verification

- Creating a World produces documented preferences and a stable preference representation.
- Members of an active World can retrieve effective preferences.
- Only owners/admins or authorized super-admins can patch or reset preferences.
- A stale preference write returns `412` and does not overwrite the latest values or draft.
- Invalid keys and values return `422` with a field path.
- Reset restores every default and is idempotent when already reset.
- Appearance changes are applied consistently after save and discarded by the UI on failed/conflicting saves.
- Disabling the AI assistant prevents the AI assistant entry point or request path from operating.
- Disabling entity detection prevents new entity recognition suggestions.
- Disabling auto-linking prevents automatic links for existing Cards.
- Disabling a preference never removes existing Cards, documents, links, or lore; it changes future behavior only.
- Deleted Worlds cannot be patched or reset, and their preferences remain unchanged until restoration.
- Backend and frontend tests pass without leaking inaccessible World preferences or document content.
