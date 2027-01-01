# ROS-013: Automatically link existing Card mentions

## Status

Implemented for ROS-010 document text blocks: read-only detection, automatic unique linking, explicit review and ambiguity resolution, removal/replacement, and existing content-block persistence. The original ClickUp reconciliation limitation below still applies.

## Source and traceability

- Backlog: ROS-013 — Automatically link existing Card mentions; Epic D — Connections and Recognition; priority P1.
- User story: Recognize names and aliases of existing Cards in written content and offer or apply links.
- SRS: §6.1 Card References and Automatic Linking; §6.3 Auto-Linking Versus Entity Detection; §7.2 Entity Detection; FR-010.
- Dependencies: ROS-004 Cards; ROS-008 Card aliases; ROS-010 document content blocks; ROS-003 World Preferences.
- Related feature: ROS-012 manual Card mentions.
- Contracts:
  - [ROS-004 Cards API](../contracts/openapi/ROS-004-cards.yaml)
  - [ROS-008 Card enrichment](../contracts/openapi/ROS-008-card-enrichment.yaml)
  - [ROS-010 Content Blocks API](../contracts/openapi/ROS-010-content-blocks.yaml)
  - [ROS-012 Card mention schema](../contracts/openapi/ROS-012-card-mentions.yaml)
  - [ROS-013 automatic mention detection](../contracts/openapi/ROS-013-auto-linking.yaml)

## Discovery and reconciliation

The repository's technical stack and the relevant ROS-003, ROS-004, ROS-008, ROS-010, and ROS-012 documents/contracts were inspected. The ClickUp connector reached its daily rate limit before the Rossete workspace hierarchy and ROS-013 task could be inspected. Therefore task comments, parent/subtasks, dependency relationships, and any additional ClickUp decisions remain unverified. Do not treat this design as ClickUp-reconciled.

The approved product backlog supplies the feature-specific requirements:
- Match existing Card names and aliases.
- Link a detected mention to the correct Card.
- Present ambiguous matches for user selection.
- Allow auto-linking to be enabled or disabled through World Preferences.
- Avoid duplicate references for the same text range.

The generic acceptance criteria supplied with the request additionally require create/view/update/removal flows where applicable, persistence, World/document permissions, and recoverable empty, invalid, unavailable, and error states.

## Problem

Writers often refer to Cards by their ordinary names or aliases without invoking the ROS-012 `@` picker. Rossete should recognize those existing entities in supported text blocks and reduce the work required to connect the document to the World knowledge base.

This feature must not confuse:
- an existing Card mention (ROS-013);
- an explicit user-selected Card mention (ROS-012);
- a potential entity that has no Card yet (ROS-014);
- a Card property reference or a general external hyperlink.

## Goals

- Detect exact existing Card names and aliases in supported ROS-010 text blocks.
- Return stable text ranges and candidate Card IDs.
- Automatically link a uniquely resolved candidate when World auto-linking is enabled.
- Present ambiguous candidates without guessing or silently selecting one.
- Allow users to accept, reject, replace, or remove generated links.
- Reuse the ROS-012 `cardMention` node and ROS-010 persistence/concurrency.
- Respect World membership, effective document permissions, Card-read permissions, and World Preferences.
- Preserve user text and drafts through errors, conflicts, and offline operation.
- Prevent duplicate or overlapping references from being created for the same text range.
- Use the existing stack; introduce no new service, database, search technology, or AI dependency.

## Scope

### In scope

- Automatic detection in supported Tiptap text blocks in World documents.
- Exact name and alias matching against active Cards in the document's World.
- A preview/detection API returning candidate ranges and candidate Cards.
- Automatic conversion of unambiguous matches when enabled.
- Review UI for ambiguous matches and user-initiated linking when automatic mode is disabled.
- Reconciliation of new detections against existing ROS-012 mention nodes.
- Save-time validation through ROS-010.
- User removal/replacement of a generated mention using ordinary editor operations.
- World preference integration, permission enforcement, accessibility, and recoverable states.

### Out of scope

- Detecting new entities or proposing Card creation (ROS-014).
- AI/LLM-based semantic inference, fuzzy matching, transliteration, or speculative entity resolution.
- Creating Cards, changing Card properties, or creating Card-to-Card relationships.
- Linking arbitrary non-text blocks, code, code marks, URLs, or unsupported editor payloads.
- Cross-World links.
- Replacing or changing the ROS-012 mention-node representation.
- A separate backlink/mention database, graph index, event bus, or background worker.
- Automatically rewriting historical documents on Card rename or alias changes.
- Auto-linking in published Wiki or Story content unless those surfaces explicitly adopt ROS-010 text-block integration in a separate design.

## Product and architecture decisions

1. **Reuse the canonical mention node.** Every accepted or automatically applied link is stored as the ROS-012 `cardMention` inline atom with `attrs.cardId` and bounded `attrs.label`. ROS-013 does not define a second node type.
2. **No identity from text.** Card UUID is the only canonical target identity. Name and alias strings are match keys, never persistent identity.
3. **World is inherited.** The detector derives World ID from the canonical parent ROS-009 document. It must not trust a World ID embedded in client content.
4. **Use deterministic exact matching.** Match normalized Card names and aliases with Unicode-aware case-insensitive comparison and token boundaries. Do not use fuzzy/semantic matching. Preserve original text when a match is not accepted.
5. **Longest match wins only when it does not create ambiguity.** For overlapping spans, prefer the longest exact phrase. If multiple distinct Cards share the same normalized phrase, return an ambiguous candidate set; never pick by creation date, rank, or list order.
6. **Ambiguity is explicit.** A range with more than one eligible Card candidate is never automatically linked. The user must select a Card or dismiss the suggestion.
7. **World Preferences gate automatic conversion.** When `ai.autoLinkingEnabled` is true, unique matches may be automatically applied. When false, no automatic conversion occurs; a user may still explicitly request a review/link pass, which presents suggestions and requires confirmation. The setting does not disable ROS-012 manual `@` mentions.
8. **Detection is preview-only.** The detection endpoint does not mutate or persist document content. The client applies selected/automatic conversions to its local editor draft and saves through ROS-010. This keeps text changes within the existing document-content ETag and audit boundary.
9. **ROS-012 mentions are authoritative and excluded from scanning.** Existing `cardMention` nodes are not re-detected, retargeted, or duplicated. Their target is not replaced merely because a different Card now shares the text label.
10. **No overlapping references.** A new match may not overlap an existing mention node or another accepted match. Within a text block, each accepted source range maps to at most one mention node.
11. **Text ranges are block-local.** Offsets are measured against the text block's canonical plain-text projection, in Unicode code points, with an explicit range convention in the API. The frontend maps those offsets back to the exact editor text nodes before applying transformations. Never use offsets against serialized JSON bytes.
12. **Save validation remains authoritative.** The existing ROS-010 block mutation validates each newly introduced or retargeted mention using the ROS-012 rules: active Card, same World, and caller can read the Card. Detection results are advisory and may become stale.
13. **No separate persistence model.** Accepted references live only in the ROS-010 Tiptap JSON content as `cardMention` nodes. No mention table or duplicated Card data is introduced.
14. **Use the current stack.** Detection and matching live in the Go modular monolith and use PostgreSQL/pgx/sqlc and existing Card/domain services. The frontend uses Svelte 5, Tiptap, TanStack Query, and the existing IndexedDB/Dexie draft strategy.
15. **No retroactive background rewrite.** Existing documents are scanned when opened/edited or when the user explicitly requests a review. No bulk migration or background mutation is implied.

## Matching behavior

### Eligible text

Scan text nodes in supported ROS-010 text blocks only. Exclude:
- existing `cardMention` nodes;
- code blocks and inline code marks;
- link-mark text and URL-like text;
- non-text nodes;
- unsupported or malformed text payloads.

The text provider must retain the original structured document and its node/mark boundaries.

The canonical plain-text projection traverses nodes in document order. Text
contributes its original Unicode code points, including ineligible code and
link-mark text. A `cardMention` contributes one U+FFFC object replacement
character. A `hardBreak` or `horizontalRule` contributes one newline. Each
`paragraph`, `heading`, and `codeBlock` appends one newline after its children;
other containers add no characters of their own. Ordinary formatting boundaries
do not interrupt an eligible match; excluded content and newlines do. Both the
server detector and the editor position mapper use this rule.

### Name and alias matching

- Match active, readable Cards in the owning World only.
- Match canonical Card names and ROS-008 aliases.
- Normalize using Unicode normalization and locale-independent case folding for comparison, without changing displayed text.
- Require whole-token boundaries; do not match a short name inside a larger word.
- Preserve punctuation and whitespace around the matched phrase.
- Deduplicate multiple aliases belonging to the same Card before determining ambiguity.
- A Card with multiple matching aliases in the same text range appears only once as a candidate.
- A Card name and alias that normalize to the same string are one candidate, not an ambiguity.
- Do not match soft-deleted Cards as new candidates.

### Overlapping matches

- Candidate spans are generated against a stable text-block snapshot.
- Prefer a longer phrase over a contained shorter phrase only when the longer phrase resolves to one Card.
- If two different Card IDs match the same normalized phrase, return one ambiguous range with all eligible candidates.
- If two accepted candidate ranges overlap, the client must require the user to choose a non-overlapping result or dismiss one. It must not create nested or intersecting `cardMention` nodes.
- A range already represented by a `cardMention` is not returned.

### Match confidence

ROS-013 uses deterministic exact matching, not probabilistic confidence. The API returns `matchKind` (`name` or `alias`) and a resolution state (`unique` or `ambiguous`). No numeric confidence score is exposed.

## User experience

### Automatic mode enabled

1. User opens or edits a supported text block.
2. The client sends the current text-block snapshot to the detection endpoint, debounced and bound to the active block revision.
3. The server returns unique and ambiguous exact matches.
4. The client automatically converts only unique matches to `cardMention` nodes.
5. Ambiguous matches appear as review suggestions anchored to their original text ranges.
6. The client saves the changed structured content through the existing ROS-010 block PATCH using the current collection ETag.
7. The editor shows the Card mention rendering after the canonical save response is accepted.

Automatic linking must not interrupt typing, change caret position unexpectedly, or silently overwrite a newer local edit. If the text snapshot changes before the response arrives, discard that response and re-run detection against the new snapshot.

### Automatic mode disabled

- Do not automatically convert text to mention nodes.
- The user can explicitly invoke “Review Card mentions” from the text block.
- The same detector returns unique and ambiguous suggestions, but none are applied until the user accepts them.
- The user can dismiss a suggestion without changing text.
- The preference does not disable explicit ROS-012 `@` insertion.

### Ambiguous match review

For each ambiguous range:
- Show the original matched text and a list of eligible Cards.
- Show only metadata already authorized and returned by the Card service.
- Require explicit selection; no default selection.
- Allow dismissal.
- If the user selects a candidate, replace exactly the matched range with one ROS-012 `cardMention` node.
- If the editor text changed and the range no longer maps exactly to the original snapshot, mark the suggestion stale and do not apply it.

### Removal and replacement

- Removing a generated mention converts it to its stored display label as ordinary text (unless the user explicitly deletes the text).
- Replacing a mention requires explicit user action and creates a new ROS-012 node for the selected Card.
- A later scan must not recreate a link that the user explicitly removed within the same unchanged text revision. The frontend should track dismissed ranges for the current editor session/revision; persistence of long-lived “never link this phrase” exclusions is not part of ROS-013.
- Editing the surrounding text invalidates only affected suggestion ranges and triggers a new scan.

## API contract

The authoritative contract is [ROS-013-auto-linking.yaml](../contracts/openapi/ROS-013-auto-linking.yaml).

ROS-013 adds one read-only detection/preview operation. It does not persist document changes itself.

| Method | Path | Owner | Purpose |
|---|---|---|---|
| POST | `/worlds/{worldId}/documents/{documentId}/card-mention-detections` | ROS-013 | Detect exact existing Card mentions in a text-block draft |

The request includes the text block ID and structured Tiptap JSON snapshot. The `If-Match` header carries the current ROS-010 content collection ETag to bind detection to the editor's known server version. The endpoint does not mutate the collection and does not return a new ETag.

The response returns:
- the scanned block ID;
- a stable snapshot hash for stale-result detection;
- the effective `autoLinkingEnabled` preference;
- a bounded list of match ranges;
- resolution state and match kind;
- eligible Card candidates with canonical Card ID and safe display label.

The frontend applies accepted matches to its local structured JSON and saves with the existing ROS-010 PATCH route. ROS-010 remains the only write path.

### Detection API behavior

- If automatic mode is requested while the World preference is disabled, return `409 auto_linking_disabled`; the user can retry in explicit review mode.
- The request is bounded by maximum content size, block size, and number of returned matches/candidates.
- The server rejects a block that is not an active text block belonging to the supplied document.
- The server validates the text document structure against the registered ROS-012 text schema before scanning.
- A stale collection ETag returns `412`; the client retains its draft and reloads/reconciles before retrying.
- The server returns no hidden Card metadata and does not reveal candidates outside the caller's World/Card-read scope.
- Detection results are ephemeral and are not stored or audited as document mutations.

## Data and persistence

No new table or migration is required.

Canonical persisted form is the ROS-012 node inside the ROS-010 text block JSONB:
```json
{
  "type": "cardMention",
  "attrs": {
    "cardId": "00000000-0000-4000-8000-000000000001",
    "label": "Queen Alys"
  }
}
```

The detection response is transient. Do not persist offsets because editor offsets become invalid as text changes. Do not store duplicate Card names, aliases, or permissions in document content beyond the existing bounded ROS-012 label snapshot.

## Authorization and privacy

- All requests require an authenticated active account.
- The caller must be an active member of the World.
- Detection requires effective document read and write capability because the result is intended to modify the document draft; server enforcement is mandatory.
- Candidate Cards must be active, belong to the document's World, and be readable by the caller.
- The World ID is derived from the canonical document record and must match the route.
- The detector must not expose hidden Card names, IDs, aliases, counts, or match locations.
- Saving converted nodes is independently authorized by ROS-010 and revalidated by the ROS-012 save-time rules.
- A client-side preference value or detection response is never authorization.
- No full document text or Card alias payload is written to application logs. Log only bounded metadata such as World ID, document ID, block ID, result count, outcome code, and correlation ID.

## Error and unavailable states

Use the shared Rossete error envelope `{ code, message, fieldErrors? }`.

| Status | Condition | Required behavior |
|---|---|---|
| 400 | Malformed JSON, invalid UUID, unsupported mode, or malformed request | Show recoverable validation feedback; preserve draft |
| 401 | Missing/invalid authentication | Preserve draft; request re-authentication |
| 403 | Member lacks required document write/read capability | Do not return candidates; preserve text |
| 404 | World/document/block not visible or not found | Safe unavailable state; do not disclose hidden resources |
| 409 | Automatic mode disabled by World Preferences | Offer explicit review mode; do not convert text |
| 412 | Stale ROS-010 collection ETag | Preserve draft; reload/reconcile before retry |
| 413 | Text snapshot exceeds configured request limit | Explain limit; keep content unchanged |
| 422 | Invalid text-block schema or invalid node attributes | Preserve original editor JSON and identify validation location |
| 428 | Missing If-Match | Retry only after loading current content collection |
| 503 | Card lookup, database, or authorization dependency unavailable | Preserve draft; retry detection later |

Empty content and no-match results are successful responses with an empty `matches` array, not errors.

## Frontend design

### Components

- **Auto-link coordinator:** owns debounce, block snapshot identity, cancellation, and stale-response checks.
- **Detection adapter:** calls the ROS-013 preview endpoint through the existing API client/TanStack Query conventions.
- **Match applier:** maps block-local Unicode code-point ranges to Tiptap positions and replaces accepted spans with the ROS-012 node.
- **Ambiguous match review:** accessible popover/panel showing original text and eligible Cards.
- **Mention renderer:** reuse ROS-012 renderer and navigation; no separate display component.
- **Preference consumer:** reads the canonical World Preferences response; never assumes the default locally.

### State and editing rules

- Never mutate the editor in response to a stale snapshot.
- Never apply a result if the text block ID, content hash, editor revision, or selection context no longer matches the request.
- Apply unique matches as one editor transaction so selection and history remain coherent.
- Preserve local text and mention nodes when detection or save fails.
- Do not apply results while the user is in an active IME composition.
- Avoid repeated detection loops caused by the node transformation itself; accepted `cardMention` nodes are excluded from subsequent scans.
- Use a bounded debounce and cancel superseded requests.
- When offline, skip detection and keep editing; do not remove existing references.
- Use the ROS-010 ETag for persistence; detection itself never advances the ETag.

## Backend design

- Add a ROS-013 handler/service in the existing Go modular monolith.
- Resolve the canonical ROS-009 document and active text block before scanning.
- Reuse existing World membership, document permission, Card repository, and Card-read authorization services.
- Reuse ROS-008 canonical names and aliases; do not implement a separate alias store.
- Implement deterministic normalization and exact phrase matching in the domain/application layer.
- Use bounded database queries and bounded result sizes; never load every Card into a browser.
- Keep candidate selection stable and independent of database row order.
- Validate returned match ranges against the submitted text snapshot.
- Do not write content, mention rows, audit mutations, or update document versions in this handler.
- Keep save-time validation in ROS-010/ROS-012 as the authoritative trust boundary.

## Acceptance criteria

1. The detector identifies active, readable Cards by canonical name and aliases in supported text blocks.
2. Matching is World-scoped and does not return Cards from another World.
3. Unique exact matches are automatically linked only when `autoLinkingEnabled` is true.
4. When automatic linking is disabled, no automatic conversion occurs; explicit review remains available.
5. Multiple Card candidates for the same phrase are shown for user selection and are never auto-selected.
6. Matching is case-insensitive and Unicode-aware, respects token boundaries, and does not create substring false positives.
7. Longer overlapping phrases are resolved deterministically; ambiguous or intersecting ranges are not silently applied.
8. Existing ROS-012 mention nodes are preserved and never duplicated or retargeted by detection.
9. Accepted links are persisted as the ROS-012 `cardMention` node through the ROS-010 block PATCH.
10. Repeated scans of unchanged content do not create duplicate nodes or mutate content again.
11. Users can explicitly remove, replace, accept, or dismiss detected links without losing surrounding text.
12. Card rename does not break stored references; rendering uses the canonical name when authorized and the snapshot fallback otherwise.
13. Soft-deleted Cards are not new match candidates; existing references remain subject to ROS-012 historical-reference behavior.
14. Unauthorized, cross-World, malformed, stale, or unavailable candidates are rejected safely.
15. Empty/no-match content is a successful empty result.
16. Failed detection, save conflicts, offline states, and unsupported payloads preserve the user's draft.
17. No new database table, external service, queue, AI model, or technology is introduced.

## Verification strategy

### Backend tests

- Exact canonical-name match.
- Exact alias match.
- Case-insensitive and Unicode normalization behavior.
- Whole-token boundary and substring false-positive prevention.
- Multiple aliases for one Card deduplicated.
- Same phrase shared by multiple Cards returns ambiguous candidates.
- Longer phrase versus contained shorter phrase.
- Overlapping candidate spans.
- Cross-World and inaccessible Cards excluded.
- Soft-deleted Cards excluded from new detection.
- Existing mention nodes ignored.
- Code, link, URL, and unsupported nodes excluded.
- Automatic mode disabled returns 409 without conversion.
- Explicit review mode still returns suggestions.
- Invalid block/document relationship and stale ETag handling.
- Empty/no-match response and request/result limits.
- No document content/version mutation on detection.

The implementation accepts at most 1 MiB per request and reuses the text
provider's limits of 20,000 nodes and 50 levels of nesting. Card candidates are
read in pages of 256 rows with authorization applied before matching; pagination
continues to exhaustion. A preview exceeding 500 matched ranges or 20 distinct
Card candidates for a range fails with `413 too_many_matches` rather than
returning an incomplete candidate set. Accepted source labels must satisfy the
ROS-012 limit of 200 code points; the editor preserves the original spelling
and does not convert a range that cannot be represented without truncation.

### Frontend tests

- Debounced request and cancellation of superseded requests.
- Stale response ignored after text/block/editor revision changes.
- Unique match applied only when automatic preference is enabled.
- Ambiguous match requires explicit selection.
- Review mode with auto-linking disabled.
- Range-to-Tiptap mapping across multiple text nodes and marks.
- No conversion inside code, links, or existing mention nodes.
- One transaction for batch unique matches; caret and undo history remain coherent.
- Repeated scans do not duplicate references.
- Remove, replace, accept, and dismiss flows.
- Offline, loading, empty, unavailable, 412, and validation states preserve text.

### Contract and integration tests

- Validate ROS-013 OpenAPI 3.1 contract.
- Verify the request If-Match requirement and no mutation/ETag change.
- Verify detection result is compatible with ROS-012 node schema.
- Verify accepted node saves through ROS-010 and is revalidated server-side.
- Verify World Preferences are read from the canonical ROS-003 resource.

Run `go test ./...` and `go vet ./...` from `server/`. From `client/`, run
`npm run check`, `npm run test:auto-mentions`, and
`npx playwright test --config playwright.document-regression.config.ts`.
The browser suite uses isolated authentication fixtures and mocked domain API
responses, covering ROS-010 conflict recovery, ROS-012 manual mentions, ROS-013
automatic/review linking and removal/replacement, and ROS-053 autosave.

## Implementation handoff

### Frontend agent

1. Extend the existing ROS-012 mention extension; do not create a new node.
2. Add a debounced detector coordinator for supported ROS-010 text blocks.
3. Consume the ROS-013 detection contract and discard stale results.
4. Automatically apply unique matches only when the canonical World preference enables it.
5. Build ambiguous match review and explicit review mode when auto-linking is disabled.
6. Persist all accepted changes through ROS-010 block PATCH with the current collection ETag.
7. Add the frontend tests listed above.

### Backend agent

1. Add the ROS-013 read-only detection endpoint and matching service.
2. Reuse ROS-004 Card lookup and ROS-008 alias data.
3. Enforce document, World, and Card-read authorization.
4. Implement deterministic exact matching, candidate ambiguity, range mapping, and result limits.
5. Read `autoLinkingEnabled` from canonical World Preferences; do not accept a client-supplied preference as authoritative.
6. Keep the endpoint side-effect free; use ROS-010/ROS-012 for all persistence validation.
7. Add backend and contract tests listed above.

### Shared completion gate

Frontend and backend must use the exact request/response and range semantics in [ROS-013-auto-linking.yaml](../contracts/openapi/ROS-013-auto-linking.yaml), and must persist only the ROS-012 `cardMention` node. Any change to matching, preference gating, range units, or ambiguity handling must update both documents before merge.

## Open questions for ClickUp reconciliation

1. Confirm whether auto-linking should run on every editor open, only on newly changed text, or also through an explicit whole-document scan. This design chooses changed/open text-block scans with bounded debounce and explicit review.
2. Confirm whether the product expects previously dismissed phrases to remain excluded across sessions. This design scopes dismissal to the current editor revision/session.
3. Confirm whether automatic linking is expected in Cards' own text blocks as well as ROS-009 documents. This design targets ROS-010 document text blocks first; Card content blocks require explicit inclusion in the ROS-008/ROS-010 provider scope.
