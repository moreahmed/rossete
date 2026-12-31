# ROS-012: Reference Cards in document content using mentions

## Status

Proposed — implementation-ready design, subject to backlog reconciliation.

## Source and traceability

- Backlog: ROS-012 — Card mentions / reference Cards in document content.
- SRS: §5 Document Sections and Content Blocks; §6.1 Card References and Automatic Linking; §6.2 Entity Recognition; §6.3 Auto-linking and Entity Detection; FR-008, FR-010, FR-050.
- Dependencies:
  - [ROS-004 — Create, view, edit, and delete Cards](./ROS-004-create-view-edit-delete-cards.md)
  - [ROS-009 — Create and organize documents and folders](./ROS-009-create-and-organize-documents-and-folders.md)
  - [ROS-010 — Build documents using content blocks](./ROS-010-build-documents-using-content-blocks.md)
- API contracts:
  - [ROS-004 Cards API](../contracts/openapi/ROS-004-cards.yaml)
  - [ROS-010 Content Blocks API](../contracts/openapi/ROS-010-content-blocks.yaml)
  - [ROS-012 Card Mention Content Schema](../contracts/openapi/ROS-012-card-mentions.yaml)

**Backlog reconciliation note:** The ClickUp connector was rate-limited during this design pass, so the ROS-012 task description, parent/subtasks, dependencies, and discussions could not be re-read. The repository SRS and the current ROS-004/009/010 architecture and OpenAPI contracts were inspected. Confirm the exact ClickUp acceptance criteria before implementation; this design deliberately does not create or modify ClickUp tasks.

## Problem

Creators need to reference existing Cards naturally while writing document content. A writer should be able to type an at-sign, find a Card in the current World, select it, and insert a reference that remains connected to that canonical Card. Readers should be able to recognize the mention and navigate to the Card without relying on copied text or a manually maintained URL.

A mention is a structured reference embedded in a text block. It is not a new Card, a Card property relationship, a generic hyperlink, or an automatic entity-recognition result.

## Goals

- Insert a reference to an existing, accessible Card from within a ROS-010 text block.
- Offer a keyboard-accessible Card picker triggered by `@` and support searching by Card name and aliases.
- Persist a stable Card ID in structured Tiptap/ProseMirror JSON.
- Render mentions as recognizable, navigable references to the canonical Card.
- Preserve references when a Card is renamed or soft-deleted.
- Enforce World and document permissions on search, insertion, persistence, and navigation.
- Keep manual mentions separate from automatic linking and entity detection (ROS-013/014).
- Reuse the current stack and existing Card/document APIs; do not introduce a new service or storage technology.

## Scope

### In scope

- Manual `@` mention trigger in supported text blocks.
- Search and selection of existing Cards in the active World.
- Structured inline mention node in Tiptap/ProseMirror JSON.
- Display, navigation, fallback, and deleted/unavailable states.
- Validation of newly inserted references and preservation of existing references.
- Keyboard, accessibility, loading, empty, error, offline, and conflict behavior.

### Out of scope

- Automatically converting typed Card names or aliases into references (ROS-013).
- Detecting potential new entities or suggesting Card creation (ROS-014).
- Creating a Card from the mention picker.
- Card-to-Card relationship properties or relation graphs.
- Mentions in media blocks, unsupported block payloads, or arbitrary HTML.
- Cross-World mentions. A mention can target only a Card in the document's owning World.
- Notifications, subscriptions, activity feeds, or user mentions.
- AI-generated references or automatic content rewriting.

## Product and architecture decisions

1. **A mention is a typed inline node.** Store a `cardMention` node in the text block's Tiptap/ProseMirror JSON. Do not store it as a plain text token, HTML anchor, or URL.
2. **The Card ID is canonical.** The node stores the immutable Card UUID. It must never use the Card name, alias, array position, or route as identity.
3. **The World is inherited from the parent document.** Do not duplicate `worldId` in each mention node. The server resolves the parent document's World and verifies that the target Card belongs to it.
4. **Keep a display snapshot.** Store a bounded `label` snapshot in the node for offline rendering and for safe fallback when the Card is unavailable. The canonical Card name takes precedence when the target is currently readable; renames do not require rewriting every document.
5. **Use the existing Card search API.** The picker calls `GET /api/v1/worlds/{worldId}/cards?query=...` from ROS-004. Do not create a separate mention-search endpoint or duplicate Card search logic.
6. **Reuse ROS-010 persistence and concurrency.** Mentions are part of a text block's structured content. Block IDs, document content collection ETags, mutation routes, and save semantics remain owned by ROS-010.
7. **Extend the text schema through a registered node definition.** ROS-012 adds `cardMention` to the supported Tiptap text-node schema. The text provider must preserve unknown nodes and must not drop a mention when processing unrelated content.
8. **Validate at the trust boundary.** Newly added or changed mention targets must be active, readable, and in the same World at save time. Existing references to Cards that were subsequently soft-deleted remain valid historical references and are preserved.
9. **No automatic linking.** The mention picker inserts only the Card explicitly selected by the user. Typing a matching name or alias alone does not create a reference.
10. **Navigation is permission-aware.** Clicking a mention opens the canonical Card route using the Card ID. The Card detail route performs its own authorization; a client-side cached result is not authorization.
11. **No mention index/table initially.** The structured document JSON is the source of truth. Search for candidate Cards reuses ROS-004; reverse lookup, backlinks, and graph indexing are not part of ROS-012.
12. **No new technology.** Use Svelte 5, TypeScript, Tiptap, TanStack Query, IndexedDB/Dexie, Go/Chi, and PostgreSQL/JSONB as documented in `docs/tech-stack.md`.

## Mention data model

### Tiptap/ProseMirror node

The supported node is an inline, atomic, non-editable node with no child content.

```json
{
  "type": "cardMention",
  "attrs": {
    "cardId": "00000000-0000-4000-8000-000000000001",
    "label": "Queen Alys"
  }
}
```

| Attribute | Type | Rules |
|---|---|---|
| `cardId` | UUID | Required, immutable identity of the target Card |
| `label` | string | Required fallback snapshot; trimmed, 1–200 characters |

Node behavior:

- Inline, atomic, selectable, and not directly editable as text.
- Display text is rendered as a visible mention chip/link using the current canonical Card name when available; otherwise use the stored label snapshot.
- The node does not embed Card properties, type, image, permissions, or other mutable Card data.
- The node is not a general-purpose link node. External links continue to use the supported link mark.
- A user edits a mention by removing it and inserting a different Card, rather than mutating its target ID in-place.

### Text block example

```json
{
  "type": "doc",
  "content": [
    {
      "type": "paragraph",
      "content": [
        { "type": "text", "text": "The queen met " },
        {
          "type": "cardMention",
          "attrs": {
            "cardId": "00000000-0000-4000-8000-000000000001",
            "label": "Queen Alys"
          }
        },
        { "type": "text", "text": " at the eastern gate." }
      ]
    }
  ]
}
```

The text provider accepts the node only when it matches the ROS-012 schema. A malformed node, invalid UUID, or invalid label is rejected with a field-path validation error. A valid existing reference is not rejected merely because the Card is now deleted or no longer visible to the current reader; it is rendered as unavailable according to the rules below.

## Mention picker and interaction

### Trigger and query behavior

- Typing `@` in an editable text block opens the Card mention picker at the editor selection.
- The trigger is recognized only in an editable text context, not inside code blocks, code marks, URLs, or an active composition/IME sequence.
- Text following the trigger becomes the search query. The picker requests candidates after a short debounce and only while the editor selection remains associated with the active trigger.
- Search uses the active World ID and the ROS-004 Card list endpoint. Search matches Card names and aliases as defined by ROS-004.
- The picker displays a bounded page of active, accessible Cards. It may request the next cursor page while the user scrolls; it must not fetch the entire Card collection.
- The UI should display the Card name and useful disambiguating metadata already returned by the Card API. Do not require a Card type; untyped Cards are valid mention targets.
- Empty query may show a small recent/relevant candidate set only if that set can be obtained without adding a new endpoint. Otherwise show a prompt to type a name.

### Selection

- Arrow keys move through results; Enter or Tab selects the highlighted result; Escape closes the picker and leaves the user's text intact.
- Pointer/touch selection is supported.
- On selection, replace the trigger and query text with exactly one `cardMention` node and a trailing space where appropriate.
- The inserted node stores the selected Card ID and current name snapshot from the authoritative search result.
- If the result becomes stale before save, server validation applies. The editor must preserve the user's draft and show a recoverable error rather than silently converting the mention to text.
- The picker must not create Cards or silently choose the first result.

### Rendering and navigation

- Render a consistent visual distinction between a Card mention and ordinary text, with a visible affordance that it opens a Card.
- Clicking or keyboard-activating a mention opens the Card detail surface using its canonical ID within the same World.
- Use the latest canonical name from already available authorized Card data where possible. Do not issue an individual request for every mention during document render; avoid N+1 resolution. If the target is not in cache, navigation may resolve it when activated.
- Do not expose hidden Card metadata in the mention chip or tooltip.
- On a denied or missing Card route, show the normal safe Card unavailable/not-found state rather than leaking whether the target exists.

## Card lifecycle behavior

| Target state | Editor behavior | Reader behavior |
|---|---|---|
| Active and readable | Render canonical name; allow navigation | Render canonical name; navigation allowed |
| Renamed | Keep same `cardId`; show current name when available; do not rewrite document | Show current name when available |
| Soft-deleted | Preserve node and label; do not silently remove it | Show stored label with a deleted/unavailable indicator; navigation opens safe unavailable state |
| Inaccessible to current reader | Preserve node and label; do not expose metadata | Show generic unavailable mention; do not reveal Card name or other protected details |
| Temporarily offline | Use cached authorized name if available, otherwise label snapshot | Render fallback snapshot and mark state only when useful |
| Permanently missing/unknown ID | Preserve stored node when it is already persisted; reject attempts to newly insert or retarget it | Render generic unavailable mention |

The server must distinguish a newly introduced or retargeted mention from an unchanged historical mention when validating a text-block update. For existing content, compare submitted mention IDs with the persisted version under the ROS-010 concurrency boundary. An unchanged ID is retained even if its target is now soft-deleted. A new ID or changed ID must resolve to an active, same-World Card that the caller is allowed to read. If the current persistence model cannot reliably distinguish unchanged from newly introduced references, implementation must add a transaction-safe comparison against the prior persisted text payload; it must not weaken same-World validation.

## API and persistence contract

### Existing endpoints reused

| Purpose | Method and path | Owner |
|---|---|---|
| Search candidate Cards | `GET /api/v1/worlds/{worldId}/cards?query={query}&limit={limit}&cursor={cursor}` | ROS-004 |
| Read canonical Card when needed | `GET /api/v1/worlds/{worldId}/cards/{cardId}` | ROS-004 |
| Read text block/document content | `GET /api/v1/worlds/{worldId}/documents/{documentId}/content-blocks` | ROS-010 |
| Save text block content | `PATCH /api/v1/worlds/{worldId}/documents/{documentId}/content-blocks/{blockId}` | ROS-010 |

ROS-012 adds no HTTP routes and no independent persistence table. The authoritative extension schema is [ROS-012-card-mentions.yaml](../contracts/openapi/ROS-012-card-mentions.yaml).

### Save-time validation

When a text block is created or updated:

1. Resolve the active ROS-009 document and its World.
2. Validate the text document structure and registered node schema.
3. Compare mention targets with the persisted pre-update content under the ROS-010 ETag/transaction boundary.
4. For each newly introduced or retargeted `cardMention`, verify the Card is active, belongs to the document World, and is readable by the caller.
5. Preserve unchanged references to soft-deleted Cards as historical references.
6. Reject cross-World, inaccessible, malformed, or unknown new targets with `422` (or safe `404` where existence disclosure rules require it).
7. Persist the complete valid text payload through the ROS-010 block mutation and increment the document content collection version atomically.

No Card content is copied into the text payload other than the bounded display label snapshot. No separate mention row is written.

### Error behavior

- `400`: malformed request or invalid path UUID.
- `401`: missing/invalid authentication or inactive account.
- `403`: caller lacks effective document write or required Card-read capability for a visible resource.
- `404`: document, block, or resource is missing or not visible under safe-disclosure rules.
- `412`: stale ROS-010 collection ETag; preserve the local editor draft.
- `422`: malformed mention node, invalid label, invalid new target, or cross-World target.
- `428`: missing required ROS-010 If-Match.
- `503`: Card lookup or authorization dependency unavailable; retain the draft and retry.

Use the shared Rossete error envelope `{ code, message, fieldErrors? }`. Do not return protected Card names in validation errors.

## Authorization

- Reading document content requires the effective ROS-009 document-read permission.
- Searching Cards requires active World membership and the ROS-004 `cards.read` capability.
- Inserting or changing a mention requires effective document write permission and permission to read the target Card.
- Saving a text block continues to require ROS-010 document content update capability.
- Card target validation must be performed server-side. Client query results, cached permissions, and local drafts are never authoritative.
- A Card from another World cannot be referenced, even if the caller can access both Worlds.
- A document's World is derived from its canonical ROS-009 document record, not trusted from arbitrary node attributes.
- Permission failures must not disclose hidden Card names, IDs beyond the already persisted node, or search-result counts.

## Frontend design

### Components and responsibilities

- **Mention extension:** Tiptap inline atom node, parser/serializer, keyboard/pointer selection behavior, accessible label, and renderer.
- **Suggestion controller:** detects the `@` trigger, tracks editor selection, debounces query changes, cancels stale requests, and closes on selection/context change.
- **Card picker:** queries the ROS-004 API through TanStack Query, renders loading/results/empty/error states, supports cursor pagination and keyboard navigation.
- **Mention renderer:** displays a chip/link with canonical-name resolution from existing query cache and a label fallback.
- **Navigation adapter:** opens the existing Card detail route by World ID and Card ID.

### State handling

- Do not insert a provisional reference before the user selects a result.
- Do not overwrite editor content when a search request returns late; bind results to the current query and selection range.
- On network failure, leave the trigger/query in the editor and offer retry.
- On save failure or 412, retain the full local text document and mention IDs.
- On a stale/deleted target, show a useful inline state and let the user explicitly remove or replace the mention.
- Use the established IndexedDB/Dexie draft strategy. Local cached Card data may improve display but cannot authorize insertion.
- Ensure popup placement and keyboard behavior work on narrow screens and with screen readers.

## Backend design

- Extend the existing ROS-010 text block provider's supported Tiptap schema with the `cardMention` inline atom node defined by ROS-012.
- Reuse ROS-004 Card search and Card lookup application services. Do not implement a second search index or duplicate query semantics.
- During ROS-010 block create/update, validate new mention IDs against the parent document World and the caller's Card-read authorization.
- Compare incoming content with the persisted version within the same transaction/optimistic-concurrency boundary to preserve unchanged historical references while validating new references.
- Keep the document JSONB payload as the source of truth. Do not create a denormalized mention table for this feature.
- Ensure text block reads preserve the node unchanged, including when a Card has been soft-deleted.
- Emit audit metadata through existing ROS-010 document-content audit behavior; do not log full text or mention payloads.
- No new Go service, queue, database table, search technology, or external dependency is required.

## Acceptance criteria

1. A user with document write permission can type `@` in a supported text block and open a Card picker.
2. The picker searches active, readable Cards in the current document's World by name and aliases using ROS-004.
3. Untyped Cards are eligible mention targets.
4. The user can select a result with keyboard or pointer and insert a structured inline `cardMention` node.
5. The saved Tiptap JSON contains the stable Card UUID and a bounded display label snapshot; it is not flattened to plain text or an HTML URL.
6. Reloading the document preserves the mention and renders it as a navigable Card reference.
7. Renaming a Card does not break the mention; the current name is displayed when available without rewriting every document.
8. Soft-deleting a Card does not cascade-delete or corrupt mentions; the stored label remains available as a deleted/unavailable fallback.
9. A newly inserted mention cannot target an inaccessible or cross-World Card.
10. Existing persisted references remain readable and preservable after target deletion or later access changes, without exposing protected Card metadata.
11. A client that does not understand the mention node preserves the node as opaque structured content and does not destructively rewrite the text block.
12. Stale content writes return 412 and preserve the local draft.
13. Search, insertion, rendering, and navigation work with loading, empty, unavailable, offline, and permission-denied states.
14. No automatic linking or entity-detection behavior is performed by ROS-012.

## Implementation handoff

### Frontend agent

1. Implement the Tiptap `cardMention` inline atom extension from the shared schema.
2. Implement `@` trigger detection, debounced ROS-004 Card search, accessible picker, keyboard/pointer selection, and insertion.
3. Implement canonical/fallback rendering and navigation to the existing Card detail route.
4. Preserve drafts and mention nodes across offline, validation, and 412 conflict states.
5. Add tests for trigger contexts, aliases, untyped Cards, stale query responses, keyboard navigation, selection replacement, rename/deletion fallback, and mobile/accessibility behavior.

### Backend agent

1. Extend ROS-010 text-provider validation and serialization to support the ROS-012 node.
2. Reuse ROS-004 Card search and lookup services; do not add a mention endpoint.
3. Validate newly added/retargeted Card IDs for active status, same-World ownership, and caller Card-read access.
4. Preserve unchanged historical mention IDs when a target is later deleted or becomes inaccessible.
5. Add transaction/concurrency tests for new, unchanged, retargeted, cross-World, deleted, inaccessible, and malformed references.
6. Keep document JSONB as the canonical storage; add no mention table.

### Shared completion gate

Frontend and backend must implement the exact node shape in [ROS-012-card-mentions.yaml](../contracts/openapi/ROS-012-card-mentions.yaml). Changes to the node attributes, trigger semantics, validation, or lifecycle behavior must be reflected in both the architecture document and schema contract before either agent merges.
