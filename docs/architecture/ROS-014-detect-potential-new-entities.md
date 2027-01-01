# ROS-014: Detect potential new entities in content

## Status

API and editor workflow implemented, with a configurable LLM integration using
Groq initially. Deployment requires a server-side API key.

## Source and traceability

- Backlog: [ROS-014 — Detect potential new entities in content](https://app.clickup.com/t/124ebdj9kxk), Epic D — Connections and Recognition; priority high; status In progress.
- SRS: §6.2 Entity Recognition; §6.3 Auto-Linking Versus Entity Detection; §7.2 Entity Detection; §7.4 AI Policies and Controls; FR-011.
- Required dependencies recorded in ClickUp: ROS-003 World Preferences, ROS-004 Cards, ROS-005 Card types/subtypes, ROS-010 document content blocks.
- Related capabilities: ROS-012 manual Card mentions and ROS-013 automatic linking of existing Card names/aliases.
- Contracts: ROS-003 World Preferences, ROS-004 Cards, ROS-010 Content Blocks, ROS-012 Card Mentions, and this feature's `ROS-014-entity-detection.yaml`.
- Repository stack: `docs/tech-stack.md` — Svelte 5/SvelteKit, TypeScript, Tiptap, TanStack Query, IndexedDB/Dexie, Go/Chi, pgx/sqlc, PostgreSQL/JSONB.

## Discovery and reconciliation

The Rossete repository and ClickUp workspace were inspected. The ClickUp task is in Wisteria → Rossete → Development. Its description references the generic feature acceptance criteria and SRS sections above; it has no subtasks or comments. Its recorded blockers are ROS-003, ROS-004, ROS-005, and ROS-010. ROS-012 and ROS-013 are related capabilities, not recorded prerequisites.

The repository root `README.md` could not be retrieved from the configured repository path. The SRS, `docs/tech-stack.md`, ROS-012/013 architecture documents, and the ROS-003/004/010/012/013 contracts were inspected. No existing ROS-014 architecture document or contract was found. The SRS and existing contracts are the authoritative design context; no implementation details are assumed.

## AI integration decision

The implementation checkout had World AI preferences but no backend AI provider
integration. During implementation, the user explicitly approved API-key-based
LLM integration, initially using Groq, with a replaceable provider boundary.
This supersedes the original assumption that an AI integration already existed.

Keep reusable LLM transport in the backend platform layer and the extraction
prompt, source anchoring, and entity validation in the content-block feature.
Provider, API key, model, and base URL are server configuration; credentials are
never sent to the browser. Groq is the initial provider, while an explicitly
configured OpenAI-compatible endpoint can use the same HTTP implementation.
Providers using different protocols can implement the LLM interface without
changing the entity API or editor. No vendor SDK or additional service is needed.

Missing credentials leave nonempty eligible snapshots in the existing `503`
unavailable state; ordinary editing and saving remain available. Empty eligible
snapshots still succeed without invoking an extractor. Model output remains
untrusted even when the provider enforces JSON output.

Groq's [compatibility documentation](https://console.groq.com/docs/openai),
[structured output documentation](https://console.groq.com/docs/structured-outputs),
and [model catalog](https://console.groq.com/docs/models) were consulted for the
HTTP adapter. The default model is configurable and does not form part of the
public feature contract.

## Problem

While writing, creators introduce people, places, organizations, events, creatures, objects, and other concepts that may deserve Cards in the active World. Creating each Card manually interrupts writing and makes it easy to leave important entities unstructured.

ROS-014 detects candidate entities in supported document text, checks them against the active World's Cards, and presents reviewable suggestions. The feature assists organization; it does not decide canon, create Cards, or rewrite content without explicit user approval.

## Goals

- Identify plausible entity mentions in supported ROS-010 text blocks.
- Group repeated mentions of the same likely entity within a detection snapshot.
- Check candidate entities against active Cards in the owning World.
- Distinguish likely new entities from possible matches to existing Cards.
- Let users review, dismiss, create, or link suggestions without leaving the writing workflow.
- Let the user choose a Card type/subtype and complete Card details when creating a Card.
- Preserve the source text and use existing Card/mention/content-block persistence paths.
- Respect World membership, document permissions, World AI preferences, and Card visibility.
- Keep detection advisory, bounded, privacy-conscious, and safe under stale/offline/error conditions.

## Non-goals

- Automatically creating, editing, deleting, or enriching Cards.
- Automatically inserting mentions or changing document text without user approval.
- Replacing ROS-013 exact name/alias matching or its automatic-link preference.
- Defining Card-to-Card relationships (ROS-015), relation trees, or graph edges.
- Detecting entities in media, arbitrary HTML, unsupported block types, code, or published Wiki/Story content that does not use the ROS-010 text provider.
- Persistent entity suggestion records, a separate entity database, mention index, graph index, event bus, background worker, or new microservice.
- General-purpose fact extraction, lore contradiction analysis, or free-form Card property generation.

## Product and architecture decisions

1. **Detection is an advisory read operation.** ROS-014 returns ephemeral suggestions. It does not mutate document blocks, Cards, preferences, or a suggestion table.
2. **Use a replaceable AI integration.** Entity extraction is semantic and AI-assisted, unlike ROS-013's deterministic exact matching. Invoke the backend LLM abstraction, initially configured for Groq as explicitly approved by the user. Keep provider credentials and transport outside the feature and preserve the public API when switching providers. Do not add a vendor SDK, service, queue, or vector database.
3. **World context is server-derived.** Resolve the canonical ROS-009 document and its World from the route/document record. Never trust a World ID embedded in submitted content or prompt context.
4. **World preference is authoritative.** Run detection only when `ai.entityDetectionEnabled` is true and AI assistance is not disabled by the applicable World policy. Do not infer defaults in the client. ROS-003 remains the sole owner of preference storage and updates.
5. **Do not conflate detection with auto-linking.** ROS-013 matches existing Card names/aliases exactly and may convert unique matches according to `ai.autoLinkingEnabled`. ROS-014 identifies entity mentions semantically, then reports whether they appear new, match an existing Card, or have ambiguous existing matches. ROS-014 never auto-links.
6. **Existing Cards are candidates, not hidden facts.** Only active Cards in the same World that the caller is authorized to read may be returned as possible matches. Do not reveal inaccessible Cards, aliases, metadata, or their existence.
7. **No silent creation or modification.** A suggestion must be explicitly accepted. Creating a Card uses ROS-004; choosing a type/subtype uses ROS-005's existing catalog and World definitions. Editing or deleting the resulting Card remains ROS-004. No new Card write route is added here.
8. **Reuse the canonical mention representation.** Linking a detected mention to an existing Card uses the ROS-012 `cardMention` node and ROS-010 block PATCH. Do not create a second reference node or store an independent link record.
9. **No new persistence model.** Suggestions, offsets, candidate matches, and model explanations are transient. Persist only user-approved Card creation through ROS-004 and user-approved mentions through ROS-010/ROS-012.
10. **Stable snapshot coordinates.** Ranges are half-open block-local offsets in Unicode code points over the same canonical plain-text projection used by ROS-013. Return a snapshot hash and require the client to reject stale results.
11. **No ungrounded properties.** Entity type/category is a suggestion only. Do not fabricate Card properties, aliases, relationships, dates, or descriptions. Any prefill shown in a creation flow must be traceable to source text and remain editable and explicitly approved.
12. **Bound all model input/output.** Apply limits to text size, node count, nesting, candidate count, mention length, and response size. Treat model output as untrusted structured data and validate it before returning.
13. **No new technology.** Keep implementation in the Go modular monolith with PostgreSQL and existing AI integration. Frontend uses Svelte 5, Tiptap, TanStack Query, and IndexedDB/Dexie.
14. **No background scanning.** Detect when a supported text block is opened/edited or when the user explicitly requests a review. Do not scan every World document or rewrite historical content.

## Detection and resolution behavior

### Eligible content

- Supported ROS-010 text blocks only.
- Scan ordinary text nodes in document order.
- Exclude code blocks, inline code, link-mark text, URL-like text, existing `cardMention` nodes, non-text nodes, and malformed/unsupported payloads.
- The server and frontend use the ROS-013 canonical plain-text projection and Unicode code-point range convention.
- Detection operates on the submitted text snapshot; it must not read unrelated documents or the entire World as AI context.

### Candidate classification

Each suggestion includes:
- source range and exact source text;
- a normalized display label;
- a coarse entity kind: `person`, `place`, `organization`, `event`, `creature`, `object`, or `other`;
- a bounded confidence band: `high`, `medium`, or `low`;
- a resolution: `new`, `existing_match`, or `ambiguous_existing_match`;
- zero or more authorized existing Card candidates when relevant.

Confidence is a prioritization aid, not a probability or guarantee. The UI must not imply certainty. Low-confidence candidates may be hidden behind an optional “show lower-confidence suggestions” control; the server response remains explicit about the confidence band.

- `new`: no eligible active Card was identified as a plausible match.
- `existing_match`: one eligible Card appears to represent the entity. Offer the user a link action; do not automatically create a Card or mention.
- `ambiguous_existing_match`: multiple eligible Cards may represent it. Require the user to select one, or dismiss the suggestion.
- If matching cannot be resolved safely, return no existing Card candidates rather than exposing hidden resources.

Deduplicate repeated mentions of the same entity in the submitted block into one suggestion with bounded occurrence ranges. Do not merge entities solely because their surface strings are equal when the context indicates different entities. Overlapping suggestions must be marked for review and cannot be applied simultaneously.

### User flow

1. The editor opens or changes a supported text block.
2. If entity detection is enabled, the client debounces a request against the current block snapshot. The user can also invoke “Find entities” explicitly.
3. The server validates World/document access and the ROS-010 text schema, checks the canonical preference, performs AI-assisted extraction, and checks candidates against authorized Cards in the same World.
4. The UI displays suggestions anchored to their original text ranges. The source text remains unchanged.
5. The user may dismiss a suggestion, link it to an existing Card, or create a new Card.
6. For a new Card, open the existing Card creation flow. The user chooses an appropriate type/subtype (or leaves it untyped where permitted), reviews all values, and explicitly submits through ROS-004.
7. For an existing Card, explicitly select the Card and insert a ROS-012 mention at the selected source range. Persist it through ROS-010.
8. A successful action removes or marks the suggestion as handled for the current snapshot. A later scan must reconcile against the new snapshot and existing mention nodes.

### Applying suggestions safely

- Never apply a suggestion if its block ID, snapshot hash, or source text no longer matches.
- If the user edited the range, mark the suggestion stale and require a fresh detection.
- Use one editor transaction per accepted operation and preserve selection, undo history, and surrounding text.
- Do not create overlapping mention nodes. If a suggestion overlaps another accepted mention or a manual mention, require the user to resolve the overlap.
- A dismissed suggestion remains dismissed for the current unchanged editor snapshot/session; no persistent “ignore this phrase forever” model is introduced.
- Card creation and mention insertion are separate operations. If Card creation succeeds but mention persistence fails, keep the Card and offer a retry to insert the mention; never delete the Card as rollback.
- Detection failure must not block ordinary writing or saving.

## API contract

The authoritative contract is [ROS-014-entity-detection.yaml](../contracts/openapi/ROS-014-entity-detection.yaml).

| Method | Path | Purpose |
|---|---|---|
| POST | `/worlds/{worldId}/documents/{documentId}/entity-detections` | Detect potential entities in one text-block snapshot |

The endpoint is read-only and requires the ROS-010 collection ETag via `If-Match`. The request contains a block ID and Tiptap JSON snapshot. The response contains the block ID, snapshot hash, effective detection preference, and bounded suggestions. It does not return a new ETag.

The client performs writes using existing contracts:
- Create/update/delete Card: ROS-004 Cards API.
- Read Card types/subtypes and choose a type: ROS-004/ROS-005 contracts.
- Insert or replace a Card mention: ROS-010 block PATCH with the ROS-012 `cardMention` schema.
- Read/update `entityDetectionEnabled`: ROS-003 World Preferences API.

## Data and persistence

No database migration or new table is required.

Transient response shape (illustrative):
```json
{
  "blockId": "00000000-0000-4000-8000-000000000010",
  "snapshotHash": "opaque-snapshot-hash",
  "entityDetectionEnabled": true,
  "suggestions": [
    {
      "id": "opaque-suggestion-id",
      "label": "Queen Alys",
      "kind": "person",
      "confidence": "high",
      "resolution": "new",
      "occurrences": [
        { "start": 24, "end": 34, "unit": "unicodeCodePoint" }
      ],
      "existingCards": []
    }
  ]
}
```

The suggestion ID is scoped to the response and is not a durable identifier. Offsets and confidence are not persisted. The Card's canonical ID is stored only by ROS-004 and, when linked in text, by the ROS-012 mention node.

## Authorization and privacy

- Require an authenticated active account and active World membership.
- Require effective document read and write permission for detection because the suggestions are intended for an editable document. The backend must enforce permissions regardless of UI state.
- Require the caller to be allowed to read every Card returned as an existing candidate.
- Derive World ID from the canonical document and verify the route World matches.
- Respect `ai.assistantEnabled` and `ai.entityDetectionEnabled`; a client preference cache is not authorization.
- Send only the selected block's eligible text and the minimum necessary World-scoped candidate metadata to the configured AI provider. Do not send the full World or unrelated documents.
- Do not log raw document text, model prompts, Card aliases, or generated content. Log bounded metadata: World/document/block IDs, request/correlation ID, counts, provider outcome, and error code.
- Clearly identify suggestions as AI-generated and require user review before applying.
- Do not include hidden Card identifiers, labels, aliases, or match counts in responses or error messages.

## Error and unavailable states

Use the shared Rossete error envelope `{ code, message, fieldErrors? }`.

| Status | Condition | Required behavior |
|---|---|---|
| 400 | Malformed request, invalid UUID, unsupported mode | Show recoverable validation feedback; preserve draft |
| 401 | Missing/invalid authentication or inactive account | Preserve draft; request re-authentication |
| 403 | No World membership, effective document permission, or AI capability | Do not return suggestions; preserve content |
| 404 | World/document/block missing, deleted, or not visible | Show safe unavailable state; do not disclose hidden resources |
| 409 | Entity detection disabled by World Preferences or AI policy | Explain that detection is disabled; ordinary editing remains available |
| 412 | Stale ROS-010 content collection ETag | Preserve draft; reload/reconcile before retry |
| 413 | Snapshot or result exceeds configured limits | Explain the limit; do not truncate source text or silently omit candidates |
| 422 | Invalid Tiptap schema or malformed model output after bounded validation | Preserve editor JSON; return safe validation/service error |
| 428 | Missing `If-Match` | Reload the content collection before retry |
| 429 | Configured AI provider rate limit | Preserve draft; show retry guidance/Retry-After |
| 503 | AI provider, Card lookup, database, or authorization dependency unavailable | Preserve draft; allow retry; never block editing/saving |

Empty content and no detected entities are successful responses with an empty `suggestions` array.

## Frontend design

### Components

- **Entity detection coordinator:** debounces requests, binds them to block revision/snapshot hash, cancels superseded requests, and discards stale responses.
- **Detection API adapter:** uses the existing typed API client and TanStack Query conventions.
- **Suggestion overlay/panel:** lists candidates, confidence bands, entity kinds, source excerpts, and occurrence navigation.
- **Suggestion actions:** dismiss, choose an existing Card, or open the existing Card creation flow.
- **Card creation handoff:** preselects a suggested type only as a recommendation; user reviews and submits through ROS-004.
- **Mention insertion adapter:** reuses ROS-012 node schema/renderer and ROS-010 persistence.
- **Preference consumer:** reads the canonical ROS-003 response and explains disabled/unavailable state.

### UX and state rules

- Keep the editor and source text fully usable while detection is pending.
- Show a non-blocking loading indicator and a clear no-suggestions state.
- Clearly label AI-generated suggestions; never present them as established World facts.
- Keyboard navigation and screen-reader announcements must cover suggestion discovery, selection, dismissal, and stale results.
- Preserve the current editor draft, selection, and undo history on errors.
- Do not trigger scans during IME composition; debounce after composition ends.
- When offline, skip detection and retain local editing/saving behavior from ROS-010/ROS-053.
- Do not repeatedly scan unchanged snapshots after a successful empty result or dismissal.
- A failed detection does not mark the document dirty and does not create a revision.

## Backend design

- Add a ROS-014 handler and application service inside the existing Go modular monolith.
- Resolve the canonical document and owning World; verify active lifecycle and World membership.
- Enforce effective document read/write permission and AI feature policy before provider invocation.
- Validate the submitted block belongs to the document, is active, is a supported text block, and conforms to the registered text/mention schema.
- Build the canonical eligible text projection using the same range convention as ROS-013.
- Invoke the configured AI abstraction with a constrained extraction instruction and a bounded response schema. Model output is untrusted.
- Validate every occurrence against the submitted snapshot, normalize/deduplicate candidates, reject invalid/overlapping ranges, and cap result counts.
- Resolve candidate matches against active Cards in the same World using existing Card repository/search services and caller-specific read authorization.
- Return only safe Card candidate fields already exposed by ROS-004.
- Do not persist suggestions or mutate Cards/documents/preferences. Do not introduce a queue, worker, or independent service.
- Keep Card creation and mention persistence in their existing ROS-004 and ROS-010/ROS-012 owners.

## Acceptance criteria

1. A user with access to an editable World document can request detection in supported text blocks.
2. The detector identifies plausible people, places, organizations, events, creatures, objects, and other entities in the submitted text.
3. Each suggestion is anchored to valid source text ranges and is bound to the exact submitted snapshot.
4. Repeated mentions of one entity are grouped without losing their individual occurrence ranges.
5. The detector checks for existing Cards in the same World and distinguishes new, unique existing, and ambiguous existing matches.
6. Existing Card candidates are limited to active Cards the caller may read.
7. Suggestions are explicitly identified as AI-generated and never alter text or create/update Cards without user approval.
8. Users can dismiss suggestions, create Cards through ROS-004, and link existing Cards through ROS-012/ROS-010.
9. New Card creation supports user selection of an appropriate type/subtype using existing ROS-005 definitions; no type is forced by detection.
10. Accepted Card and mention changes persist through their existing APIs and appear consistently in subsequent document/Card reads.
11. Stale results, overlapping ranges, duplicate suggestions, and deleted/unavailable Cards cannot silently change content.
12. World membership, effective document permissions, Card-read permissions, and AI preferences are enforced server-side.
13. Empty, disabled, offline, invalid, rate-limited, unavailable, and error states preserve the user's source text and local draft.
14. No new database table, migration, service, queue, or technology is introduced.

## Implementation workstreams

### Frontend agent

- Integrate a debounced, snapshot-bound detection request into supported ROS-010 text blocks.
- Build accessible suggestion UI with loading, empty, disabled, error, stale, and offline states.
- Implement dismiss, existing-Card selection, and Card creation handoff.
- Reuse ROS-012 mention insertion and ROS-010 save flow.
- Preserve selection, undo history, local draft, and non-blocking editing.

### Backend agent

- Implement the ROS-014 read-only detection endpoint and application service.
- Enforce document/World/AI policy authorization and request limits.
- Integrate the existing AI provider abstraction with structured output validation.
- Resolve existing Card candidates using World-scoped Card and permission services.
- Add contract, unit, integration, authorization, and failure-mode tests.

### Cross-agent contract

The OpenAPI contract is the shared source of truth. Frontend and backend must not independently invent suggestion fields, range units, resolution states, or persistence semantics. All mutations remain owned by ROS-004 and ROS-010/ROS-012.
