# ROS-051: Search World content

## Status

Workspace search implemented. Wiki search remains disabled pending the Wiki publication and access contracts. The original ClickUp backlog reconciliation limitation below still applies.

## Source

- Backlog ID: ROS-051 — Search World content.
- User story and acceptance criteria: supplied in the feature request.
- SRS: §14.1 Global Navigation, §10.2 Wiki Navigation, FR-050.
- Dependencies: [ROS-004 — Cards](./ROS-004-create-view-edit-delete-cards.md), [ROS-009 — Documents and folders](./ROS-009-create-and-organize-documents-and-folders.md).
- Related content provider: ROS-010 — Document content blocks; its contract is `../contracts/openapi/ROS-010-content-blocks.yaml`.
- API contract: [ROS-051-search.yaml](../contracts/openapi/ROS-051-search.yaml).

ClickUp discovery limitation: the ClickUp MCP daily limit was exhausted before the Rossete workspace hierarchy and ROS-051 task could be inspected. The supplied task description and acceptance criteria are used as the feature baseline. Related ClickUp discussions, parent tasks, and dependencies remain unverified; reconcile them before implementation if additional approved decisions are discovered.

## Problem

Creators need to find information across a World without remembering which Card, document, folder, or content block contains it. Search must work in the active World context, return links to canonical content, and respect the same access rules as opening that content. Wiki readers also need to search the published knowledge available to them.

Search is a read-only discovery capability. It must not create, edit, move, or duplicate Cards or documents.

## Scope

### In scope

- A global search entry point in the World workspace shell, available from the current World context.
- Search across accessible Cards and documents in the active World.
- Search Card names and aliases, supported textual properties, document/folder names, and supported text content blocks.
- Search results with content kind, canonical resource ID, title, relevant snippet, and navigable location/breadcrumb context.
- Filters by result kind and supported Card type.
- Relevance ordering, stable pagination, empty/loading/error states, and query validation.
- Wiki navigation search over content that is published and visible in the selected Wiki.
- Index maintenance as canonical content is created, edited, moved, archived, restored, or deleted.
- Authorization enforcement using World membership, role capabilities, and effective document permissions.
- Accessible keyboard interaction and responsive workspace behavior.

### Out of scope

- Creating or editing Cards/documents from search results.
- Searching across multiple Worlds in one query. The current World selector determines the search boundary.
- Searching private content from public Wiki search, unpublished content, archived content by default, or content the caller cannot read.
- Searching binary media, OCR, image metadata, or external websites.
- Semantic/vector search, AI-generated answers, recommendations, or natural-language question answering.
- Search analytics, saved searches, and query alerts.
- Replacing existing Card, document, or Wiki APIs.
- A separate search cluster or external search service.

## Product and architecture decisions

1. **World scope is explicit.** Workspace search is always scoped by the active `worldId`. Switching Worlds clears the active result set and reissues the query in the new World. No cross-World results or inferred World scope are allowed.
2. **Search is a projection, not a second content store.** Cards and document nodes remain canonical in ROS-004 and ROS-009. Search rows contain only the fields required for retrieval, ranking, snippets, filtering, and canonical navigation. They never become editable content.
3. **The same search service supports two audiences.** Authenticated workspace search returns content readable by the current World member. Wiki search returns only content included in the selected published Wiki revision and visible under its publication visibility rules. The two audiences use separate authorization predicates even if they share indexing and ranking infrastructure.
4. **Permissions are applied before results are observable.** The backend restricts candidate documents and Cards before ranking, counts, snippets, facets, or pagination are calculated. Inaccessible content must not influence result counts, suggestions, snippets, or timing in a way that discloses its existence.
5. **Document permissions remain canonical.** The search module consumes the World membership/role capability service and the effective document permission service. It must not create a parallel ACL table or assume that World membership grants access to every document.
6. **PostgreSQL is sufficient.** Use PostgreSQL full-text search (`tsvector`, `websearch_to_tsquery`, GIN indexes) and existing relational joins. No new technology is added to the approved stack.
7. **Index freshness is explicit and bounded.** Search projections are updated from committed content changes through a transactional outbox/consumer. The target is normal propagation within a few seconds. Search must never return uncommitted content. If indexing is delayed, the API may expose an index freshness indicator; it must not claim that an unindexed change is searchable.
8. **No silent content loss.** Search never mutates source content. Index rebuilds are repeatable from canonical source records. Index failures are retried and observable; they cannot roll back a successful Card/document save.
9. **Canonical IDs are the only navigation identifiers.** Result links are constructed from the result kind and canonical Card/document ID, not a title, breadcrumb, or copied path. A rename or move therefore does not invalidate a result identity.
10. **Archived/deleted content is excluded by default.** Workspace search returns active content only. Wiki search returns only the content snapshot/selection published by the Wiki. Restore or republish causes the corresponding projection to become searchable again after indexing.
11. **Search is not an authorization shortcut.** Opening a result performs the normal ROS-004/ROS-009/Wiki authorization check again. A stale result must not grant access.
12. **No implicit full-text exposure.** Searchable fields are explicitly allow-listed. Secrets, permission metadata, internal audit data, collaborator data, media binary content, and hidden/system-only properties are never indexed.

## Searchable content

### Workspace search

| Source | Indexed fields | Excluded |
|---|---|---|
| Card (ROS-004) | Name, aliases, active type/subtype labels, textual properties, supported textual Card content blocks | Deleted Cards; hidden/internal fields; media bytes; permission metadata |
| Document node (ROS-009) | Name and kind | Archived nodes; inaccessible nodes |
| Document content blocks (ROS-010) | Text block content and provider-declared searchable text fields | Unsupported/opaque blocks, binary media, comments or provider payload fields not explicitly declared searchable |
| Folder | Name | Child content is represented by its own result, not duplicated into the folder result |

Card references and mentions are indexed as ordinary text only where they are part of a supported text field. Search does not resolve or create references. A Card's document placement may be used to render breadcrumbs, but does not make the document name part of the Card's searchable body.

### Wiki search

Wiki search uses the Wiki publication model as its source of visibility. It may return only Cards/documents/sections that are included in the selected published Wiki and currently visible to that reader under the Wiki's public, unlisted, password-protected, or private access policy. It must not fall back to workspace visibility or expose draft content. The Wiki integration must resolve publication membership and canonical target IDs through the Wiki feature; ROS-051 does not invent a parallel publishing ACL.

If the Wiki publication model does not yet expose a stable searchable content selection/revision, the Wiki search surface must remain disabled until that contract exists. It must not approximate publication visibility by searching every World document.

## Query behavior

- Query is trimmed, Unicode-safe, and limited to 200 characters after trimming.
- An empty or whitespace-only query is rejected with a field-level validation error; the client should not issue a request for an empty query.
- Queries use PostgreSQL web-search syntax with safe parsing. User input is never interpolated into SQL.
- Matching is case-insensitive. Ordinary unquoted queries match full words, literal word fragments (including substrings within words), and close spellings across titles, aliases, and supported body text. Each query term must match somewhere in the resource. Short terms use literal matching; typo tolerance is reserved for terms of at least four characters to limit unrelated results.
- Quoted phrases and explicit web-search operators such as `OR` and negation retain PostgreSQL web-search semantics without fuzzy or substring broadening. Literal `%` and `_` in ordinary queries are not SQL wildcards.
- Ranking prioritizes exact title/name matches, followed by literal title and alias matches, full-text matches, and close-spelling matches, with a deterministic tie-break by resource kind and canonical ID. A ranking-version change invalidates old continuation cursors.
- Results include a short, sanitized text snippet with matching terms highlighted as structured ranges or escaped text. The client must render snippets as text, never as trusted HTML.
- Results are deduplicated by canonical resource kind and ID. A document with several matching blocks produces one document result with the best matching snippet and block locator metadata.
- Close-spelling matching uses PostgreSQL's bundled `pg_trgm` extension. Search does not provide semantic similarity, stemming across arbitrary languages, or query suggestions.
- Filters are optional: `kind` (card/document/folder) and `cardTypeId` (Cards only). Unknown or incompatible filters are validation errors.
- Default page size is 20; maximum is 50. Pagination uses an opaque cursor bound to World, query, filters, sort version, and caller identity. Reusing a cursor with a different query/context is rejected.

## User experience

### Workspace flow

1. The user invokes Search from the global workspace navigation or its keyboard shortcut.
2. The search surface displays the active World name/context.
3. The user enters a query. Debounce requests on the client; cancel or ignore stale responses when the query or World changes.
4. Results appear grouped or filterable by Cards, documents, and folders, ordered by relevance.
5. Each result shows its kind, title, snippet, and current breadcrumb/parent context where accessible.
6. Selecting a result navigates to its canonical Card or document route. The destination rechecks authorization and loads current content.
7. Changing the World resets filters, cursor, results, and pending requests.

### Wiki flow

1. A reader opens Search within a specific Wiki.
2. The search request is scoped to that Wiki and its current published revision.
3. Results are limited to content visible in that publication.
4. Selecting a result opens the published Wiki representation, not the private workspace editor.
5. A withdrawn/unpublished result disappears after the publication projection is refreshed.

### UI states

- **Idle:** explain that the user can search the current World; do not show stale results from another World.
- **Loading:** show progress and preserve the query; keep the workspace shell responsive.
- **Results:** display result title, type, snippet, and location. Avoid displaying unauthorized parent names in breadcrumbs.
- **No results:** distinguish a valid query with no matches from a failed search; offer query/filter refinement.
- **Invalid query:** show an accessible inline message; preserve the user's query.
- **Forbidden/not found:** show a safe message without revealing whether an inaccessible resource exists.
- **Unavailable:** show a retry action and preserve the query and filters.
- **Stale result:** if navigation returns 404/403 because access or lifecycle changed after search, show a safe notice and return to results.
- **Indexing delay:** where known, communicate that recently saved content may take a short time to appear. Do not show false “saved” or “indexed” confirmations.

## Authorization model

Every request requires an authenticated active account for workspace search. The server derives the current caller from authentication; caller IDs, roles, permissions, and World membership are never accepted from query parameters.

| Operation | Required authorization |
|---|---|
| Workspace search | Active account, active World membership, and World search/read capability |
| Card result candidate | Card visible under ROS-004 Card read rules |
| Document/folder candidate | Effective read permission under ROS-009 and the shared document permission service |
| Search a Card's content blocks | Card read permission and any applicable parent-document read restriction |
| Wiki search | Wiki visibility/access policy plus inclusion in the current published revision |

- If World membership or permission evaluation is unavailable, workspace search fails closed with `503`; it must not return unfiltered results.
- An inaccessible or unknown World returns the standard non-disclosing `404`.
- An authenticated World member lacking the search capability receives `403`.
- The query planner must not fetch a broad unfiltered result set and filter it in application memory after pagination.
- Counts, facets, cursor state, snippets, and highlights are computed only from authorized candidates.
- Breadcrumb construction omits ancestors the caller cannot read. A result remains navigable by its canonical ID if a readable breadcrumb cannot be constructed.
- Search result links are hints only; the destination endpoint repeats all authorization checks.
- Wiki password-protected access is validated by the Wiki subsystem. ROS-051 must not accept a client-supplied “password verified” flag.

## Data and indexing design

### SearchDocument projection

Introduce a search projection table in PostgreSQL. A logical row represents one searchable canonical target, not one row per source block.

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Search projection row ID |
| `world_id` | UUID | Owning World |
| `resource_kind` | enum | `card`, `document`, `folder` |
| `resource_id` | UUID | Canonical source ID |
| `title` | text | Current canonical display title |
| `aliases` | text | Search-only normalized aliases where applicable |
| `body_text` | text | Allow-listed plain text extracted from supported source fields |
| `search_vector` | tsvector | Weighted vector: title > aliases > body |
| `source_version` | bigint | Last canonical source version incorporated |
| `source_updated_at` | timestamptz | Canonical source timestamp |
| `indexed_at` | timestamptz | Projection update timestamp |
| `is_active` | boolean | False for archived/deleted/unpublished targets |
| `wiki_publication_id` | UUID/null | Set only for a Wiki publication projection, if needed by the Wiki adapter |

Constraints/indexes:
- Unique canonical workspace target on `(world_id, resource_kind, resource_id)` for workspace rows.
- A GIN index on `search_vector`.
- B-tree indexes for `(world_id, resource_kind, is_active)`, Card type filter metadata, and source-version reconciliation.
- Wiki publication rows must be isolated by publication ID/revision and must never be treated as workspace-visible rows.
- Projection rows must not contain permission grants or serve as the source of authorization.

A separate block locator table or JSON metadata may retain the best matching document block ID and Card block/property key for result navigation. It must not copy editable rich-text structures or store executable markup.

### Index update pipeline

1. ROS-004, ROS-009, and ROS-010 commit their canonical write and a search-index outbox event in the same PostgreSQL transaction (or publish through the repository's existing reliable post-commit event mechanism if already established).
2. A search projection consumer reads committed events and fetches the canonical current source by stable ID.
3. The consumer extracts only the allow-listed searchable fields, strips markup, computes `search_vector`, and upserts the projection with the canonical source version.
4. If a newer source version has already been indexed, an older event is ignored. Events are idempotent.
5. Archive/delete/unpublish events deactivate or remove the corresponding projection atomically from the search-visible set.
6. Restore/republish events re-index the current canonical version, not a stale event payload.
7. A periodic reconciliation job compares active canonical sources and projection versions, repairing missing/stale rows. It must be bounded and observable.
8. Rebuilds can discard and recreate projection rows without modifying canonical content.

The outbox event carries only resource kind, canonical ID, World ID, source version, lifecycle action, and correlation ID. It must not copy full content into an event payload. The consumer reloads canonical data using its trusted internal repository access. The search API itself still applies end-user authorization.

If the existing event/outbox infrastructure cannot provide reliable delivery, add the smallest PostgreSQL-backed outbox mechanism within the modular monolith. Do not add a broker or microservice solely for search.

### Consistency guarantees

- A successful source mutation remains successful even if search indexing is temporarily unavailable.
- Index propagation is eventual, with a target of 5 seconds under normal load and a monitored retry queue for failures.
- Search never returns uncommitted content.
- A delete/archive/unpublish must not remain visible indefinitely: deactivation events are prioritized and reconciliation repairs missed events.
- If a query runs while the index is known to be behind, the response may include `indexingPending=true`; the UI may show a brief freshness hint.
- A result's canonical version may be newer than the indexed version. Navigation always loads canonical content; search snippets are not a substitute for the current content.
- No write API is added to search. All edits continue through the source feature APIs and their version/ETag controls.

## API contract

The OpenAPI contract is [ROS-051-search.yaml](../contracts/openapi/ROS-051-search.yaml). It defines:
- `GET /worlds/{worldId}/search` for authenticated workspace search.
- `GET /wikis/{wikiId}/search` for publication-scoped Wiki search, enabled only when the Wiki publication integration exposes a stable published selection and visibility check.

Both operations are read-only and return canonical target IDs. The workspace endpoint does not accept arbitrary World IDs without membership validation. The Wiki endpoint does not inherit workspace search permissions.

## Frontend responsibilities

- Add a global search trigger to the workspace shell and mount the search panel/modal in the active World context.
- Keep the World ID and caller context in the query key; clear prior World results on World switch/sign-out.
- Debounce user input, cancel obsolete requests, and preserve the latest query on recoverable errors.
- Keep filters and cursor local to the current query. Reset cursor when query, filters, World, or Wiki publication changes.
- Render snippets as escaped text with safe highlight spans; never use raw HTML from the API.
- Build navigation using result kind and canonical ID. Do not parse IDs from titles or breadcrumb paths.
- Recheck destination access through the normal feature route/data loader.
- Provide keyboard focus management, accessible labels, loading announcements, and an explicit close/return behavior.
- Treat cache as a convenience only. On sign-out, World switch, permission refresh, or access revocation, clear or invalidate relevant search caches.

## Backend responsibilities

- Add a search feature module with HTTP handlers, query validation, application service, repository, projection/indexer, and permission adapters.
- Reuse World membership, role-capability, Card repository, document permission, and Wiki publication services.
- Implement safe query parsing, allow-listed field extraction, ranking, filters, stable cursors, snippets, and authorization-scoped candidate queries.
- Add PostgreSQL migrations for projection/outbox/indexes only after confirming an existing outbox/event abstraction is not already available.
- Ensure source modules emit versioned lifecycle/content events after committed changes.
- Add observability for indexing lag, retry count, stale projection count, query latency, zero-result ratio, and authorization failures without logging raw user queries or content by default.
- Avoid storing full query strings in logs; if diagnostic sampling is required, redact or hash them under an explicit privacy policy.

## Error behavior

| Condition | HTTP | Expected behavior |
|---|---:|---|
| Malformed World/Wiki ID or malformed query parameters | 400 | Standard error envelope |
| Missing/blank query or query over 200 characters | 422 | Field-level validation error |
| Missing authentication/inactive account | 401 | Standard error envelope |
| World/Wiki not found or not visible | 404 | Non-disclosing response |
| Member lacks search capability | 403 | Standard error envelope |
| Invalid kind/Card type filter | 422 | Field-level validation error |
| Invalid cursor or cursor/query/context mismatch | 400 | Require a fresh search |
| Permission/index/database dependency unavailable | 503 | Fail closed; no partial unfiltered results |
| Unexpected internal failure | 500 | Generic safe message with correlation ID |

An empty result set is a successful `200` response with an empty `items` array, not a 404.

## Acceptance criteria mapping

| Backlog acceptance criterion | Design response |
|---|---|
| Capability available in appropriate World/workspace context | Global workspace search bound to active World; separate Wiki-scoped search |
| Relevant flows and invalid/unavailable states | Workspace/Wiki flows, query validation, loading, empty, forbidden, stale-result, and unavailable states |
| Changes persisted and reflected consistently wherever content is reused | Search projection follows committed canonical source versions; canonical Cards/documents remain authoritative |
| Access follows World membership, document permissions, and role | Permission-scoped candidate query using shared authorization services; Wiki publication policy separately |
| Content not silently lost or overwritten | Read-only search; outbox retries/reconciliation; source mutations remain owned by ROS-004/009/010 |

## Test strategy

### Backend

- Query validation: blank, whitespace, maximum length, Unicode, phrase syntax, malformed operators, and injection-shaped input.
- Scope: World A results never appear in World B; Wiki search never crosses publication boundaries.
- Content coverage: Card name/alias/text property, document/folder title, supported text block, unsupported provider block exclusion.
- Ranking: exact title ahead of alias/body match; deterministic tie-break and stable pagination.
- Matching: partial title/alias/body text, close spellings including missing letters, multi-term fragments, Unicode substrings, literal wildcard characters, strict quoted/operator queries, and relevant excerpts deep inside long documents.
- Authorization: owner/admin/editor/viewer role combinations; restricted document descendants; inaccessible Cards; permission-service outage fails closed.
- Non-disclosure: inaccessible content cannot affect counts, snippets, facets, or cursors.
- Lifecycle: create/edit/move/archive/restore/delete/republish events update projections; stale/out-of-order events do not overwrite newer versions.
- Reliability: duplicate events are idempotent; transient indexing failure retries; reconciliation repairs missing/stale projections.
- Wiki: private/unlisted/password-protected/public visibility and current publication membership are enforced by the Wiki adapter.
- API: response schema, cursor binding, error envelopes, and canonical IDs.

### Frontend

- Search opens from global navigation in the active World.
- World switch resets old results and pending requests.
- Debounced query and rapid typing never render an older response over a newer query.
- Filters reset pagination and do not leak across Worlds.
- Keyboard navigation, screen-reader announcements, responsive layout, and escaped snippets.
- Empty, invalid, unavailable, forbidden, and stale-result states preserve query text.
- Selecting a result navigates to the canonical target and destination authorization is rechecked.

### Cross-feature integration

- ROS-004 Card changes are searchable after index propagation.
- ROS-009 document rename/move/archive/restore is reflected without breaking canonical result identity.
- ROS-010 text block changes update the owning document's searchable body.
- A permission change immediately affects result eligibility even if the search projection itself has not changed.
- A successful source save is never reported as failed solely because the search index is unavailable.

## Implementation handoff

### Implementation decisions

- Workspace search is exposed through `GET /api/v1/worlds/{worldId}/search` and the `/worlds/[worldId]/search` client route, with a global World-context entry point and Ctrl/Cmd+K shortcut.
- The documents feature exposes `SearchScope`, which resolves the current readable active hierarchy using its canonical authorization service. The search repository applies those IDs to its SQL candidate set before matching, ranking, snippets, and pagination. Search stores no independent permissions.
- PostgreSQL migration `0014_create_search.sql` creates the projection and coalesced outbox. Transactional triggers enqueue stable source identifiers for Card, Card type, document, and content-block changes. The consumer reloads committed canonical content; source writes do not depend on successful projection processing.
- Card projections track canonical Card version and a separate Card-type dependency marker. A type change can lower the dependency version, so queue-row serialization and reloading current source data protect updates instead of comparing sums of unrelated versions.
- Migration `0015_search_partial_and_similar.sql` adds PostgreSQL trigram matching and excerpts around literal/approximate matches. Existing indexed content needs no rebuild. The ranking binding is `search-v2`, so continuation cursors from the earlier ranking require a fresh search.
- The background consumer runs every two seconds with bounded work; periodic reconciliation enqueues bounded repair batches. Archived/deleted sources are removed from the projection, and canonical lifecycle joins also suppress them before projection refresh.
- The search page keeps query and filters in its URL, cancels obsolete requests, and resets on World or account changes. Results navigate through existing canonical routes, which repeat normal access checks.
- No Wiki subsystem currently provides an authoritative published-content selection and reader access check. The Wiki search endpoint is therefore unregistered and the client exposes no Wiki search surface.

### Implementation verification

- From `client/`, `npm run test:search` runs the isolated search browser regressions without requiring a live backend. `npm run check` validates Svelte and TypeScript. The browser suite builds the production client before running.
- From `server/`, `go test ./...` and `go vet ./...` cover the backend. Set `ROSSETE_TEST_DATABASE_URL` to enable the PostgreSQL search lifecycle test; it applies all migrations inside an automatically created and removed isolated schema.
- Initial implementation verification passed the five browser regressions, client build, Svelte check, targeted frontend lint/format checks, full Go suite including PostgreSQL, and Go vet. Repository-wide frontend lint still reports formatting issues in unchanged files.

### Frontend agent

Own workspace global-search UI, Wiki search UI integration, request lifecycle, filters, result rendering, accessibility, navigation, and cache invalidation. Do not implement authorization rules in the client or mutate source content through search.

### Backend agent

Own search API, projection schema/indexes, query/ranking/cursor logic, outbox consumer/reconciliation, and adapters to canonical content and authorization services. Do not duplicate Cards, documents, or Wiki publication state.

### Architect coordination

The architect owns this shared design and OpenAPI contract. Before implementation, confirm the ClickUp task's full details when ClickUp access returns, and verify whether the Wiki publication feature exposes a stable published-content selection and access-check API. If not, keep the Wiki endpoint disabled rather than weakening visibility guarantees.
