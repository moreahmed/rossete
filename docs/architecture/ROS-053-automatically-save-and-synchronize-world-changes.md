# ROS-053: Automatically save and synchronize World changes

## Status

Implemented for existing REST-backed World settings/preferences, Cards, document hierarchy operations, and supported document block editors. ClickUp backlog reconciliation remains pending; ROS-042 collaboration and future specialized resource adapters retain their own delivery scope.

### Implementation notes

- `client/src/lib/sync/` provides the Dexie draft/operation transaction, typed domain adapters, resource ordering, debounce/max-wait, retries, conflict recovery, and account/World isolation.
- Valid edits to existing Cards, World metadata/preferences, and supported existing content blocks save automatically. Explicit create/insert, hierarchy actions, reset, archive/delete, and restore retain their existing user intent controls and use the same durable queue where integrated. Incomplete form input remains a local recovery draft.
- World metadata and preferences share a server version, so their edits use one World resource queue. Only never-attempted local successors based on their own acknowledged predecessor advance to its new version; independently stale versions still require conflict recovery.
- Queue acknowledgement, canonical create identity, and successor version changes commit in one IndexedDB transaction. Storage failures retain recovery data and surface an accessible error.
- Clean Card reads refresh on focus, reconnect, and foreground polling. Document block queries revalidate through TanStack Query with the same lifecycle triggers. An active block draft remains intact when its remote collection changes.
- Card form recovery keys include the authenticated account. Existing unscoped legacy records remain on the device and are not automatically attributed to a different account.

Run verification from `client/`:

```sh
npm run check
npx playwright test --config playwright.sync.config.ts
npx playwright test --config playwright.sync-browser.config.ts --grep "autosave|pending changes|local persistence|offline-card"
```

The sync browser configuration uses a localhost authentication fixture and browser-intercepted domain responses; it never starts the database-backed Go application. Run backend unit tests separately from `server/` using `go test -count=1 ./...`. Live database/migration verification requires an explicitly approved test database.

## Source and traceability

- Backlog ID: ROS-053.
- User story and acceptance criteria: supplied in the feature request.
- SRS: §16.1 Automatic Saving; FR-044; NFR-001–NFR-004; relevant authorization and collaboration requirements in §§11 and 16.
- Dependencies: ROS-002 (World context and membership), ROS-004 (Card persistence), ROS-009 (document hierarchy), ROS-010 (content-block persistence).
- Related capabilities: ROS-042 (real-time collaborative editing and Yjs/Hocuspocus), ROS-054 (revision history), and feature-owned APIs for specialized tools and other World resources.
- Technical constraints: `docs/tech-stack.md` — Svelte 5/SvelteKit, TanStack Query, IndexedDB/Dexie, Go/Chi, PostgreSQL, Yjs/Hocuspocus.
- API contract: `docs/contracts/openapi/ROS-053-world-sync.yaml`.

ClickUp task descriptions, parent/subtasks, dependencies, and discussion could not be rechecked because the ClickUp connector reported its daily request limit. The repository root README.md was not retrievable from the configured repository path. No unobserved backlog discussion is treated as an architectural decision.

## Problem

Creators should be able to work in a World without manually saving each change or waiting for network round trips. Local edits must be durable on the current device and synchronize to the authoritative World state when connectivity is available again. The system must also make remote changes visible to other authorized clients.

A generic “save everything” endpoint would duplicate domain ownership and undermine existing resource contracts. ROS-053 therefore defines a shared client-side save/synchronization capability and server-side integration requirements, while each domain remains responsible for validating and persisting its own resources.

## Goals

- Persist edits locally before depending on network availability.
- Automatically submit changes to the owning domain API or collaboration provider.
- Recover and replay pending work after reload, tab restart, and network restoration.
- Converge authorized clients on canonical server state.
- Prevent stale writes, duplicate creates, silent overwrites, and silent draft loss.
- Expose clear per-resource save/sync states and actionable recovery.
- Preserve World membership, role, and document-level authorization on every server operation.
- Keep editing responsive and avoid introducing a new backend service or storage technology.

## Scope

### In scope

- A shared local-first save and synchronization coordinator for World-scoped resources.
- Durable local draft storage and an ordered pending-operation queue using IndexedDB/Dexie.
- Debounced autosave for editable structured resources, with explicit flush points.
- Retry, backoff, idempotency, reconnect replay, and queue recovery.
- Conflict detection and safe user-directed resolution using each resource's concurrency contract.
- Remote-change detection and cache refresh for resources not currently being edited.
- Integration rules for REST-backed resources, document blocks, and Yjs-backed collaborative content.
- World-scoped status indicators, pending-change visibility, and error recovery.
- Authorization revalidation at replay time.

### Out of scope

- Owning Card, document, block, tool, or media domain data models and validation.
- Replacing resource-specific APIs with a generic mutation endpoint.
- Document revision browsing, snapshots, restore, or draft history (ROS-054).
- Implementing Yjs collaboration, WebSocket transport, cursors, or presence (ROS-042).
- Archive/restore semantics for World content (ROS-009 and resource-specific features).
- Import/export, permanent deletion, or cross-World synchronization.
- Background execution guarantees when the browser or operating system has terminated the application.

## Product and architecture decisions

1. **Local-first interaction.** The editor applies a change to its in-memory state immediately and writes a recoverable local representation to IndexedDB. It must not block typing, dragging, or other editing on a network round trip.
2. **Local durability precedes remote acknowledgement.** A change is not considered safely queued until its local transaction commits. The UI distinguishes local-pending from server-saved state.
3. **Domain APIs remain authoritative.** Cards use ROS-004 APIs; hierarchy changes use ROS-009; block collection changes use ROS-010; specialized resources use their owning APIs. ROS-053 does not create an alternate resource store or bypass domain validation.
4. **Two synchronization lanes.** Versioned REST mutations are queued and replayed by resource adapter. Collaborative text/document state uses the Yjs/Hocuspocus provider defined by ROS-042. ROS-053 coordinates status and recovery but does not serialize Yjs updates into REST patches.
5. **Resource-scoped ordering.** Operations affecting the same resource are replayed in creation order. Independent resources may synchronize concurrently within bounded limits. A failed/conflicted operation blocks later dependent operations for that resource until resolved.
6. **No silent last-write-wins.** Versioned mutations carry their captured base ETag/version. A stale write is rejected by the server and retained locally as a conflict. Automatic merge is allowed only when a domain adapter can prove the operation is merge-safe and can preserve user intent.
7. **Idempotent replay.** Creates and other non-idempotent operations carry a stable idempotency key that is reused across retries. Updates/deletes use domain preconditions and must not be retried as a new logical operation.
8. **Server acknowledgement is explicit.** A request being sent, accepted by a transport, or queued locally is not equivalent to persisted success. The client marks an operation server-saved only after the domain API/provider confirms durable acceptance.
9. **Authorization is re-evaluated.** Local cached permission state is never sufficient to authorize replay. The server rechecks active account, World membership, role, and effective document/resource permissions for every request.
10. **World boundary is strict.** Queue records include the owning World ID and resource identity. Switching Worlds never replays one World's work under another World. A logged-out or removed member's pending data is isolated and shown as requiring sign-in/access recovery; it is not silently discarded.
11. **Unknown payloads are preserved.** The sync coordinator does not normalize or rewrite provider-owned content. ROS-010 opaque block data and future tool payloads must survive clients that do not understand them.
12. **No new infrastructure.** Use the existing browser IndexedDB/Dexie, TanStack Query, Go modular monolith, PostgreSQL, and Yjs/Hocuspocus. Do not add a message broker, external sync SaaS, or separate sync microservice.
13. **Revision history is separate.** Autosave operations may produce domain audit/change events, but ROS-053 does not define user-facing historical revisions or snapshot retention; ROS-054 owns those.
14. **Best-effort lifecycle flush.** Flush on editor debounce, blur, explicit navigation intent, visibility change, and before controlled World switching. Browser unload/background hooks are best effort only; correctness depends on the prior local IndexedDB write, not on unload requests completing.

## Terminology and save states

The UI should expose a concise state per editable resource and, where useful, an aggregate World indicator.

| State | Meaning | User-facing behavior |
|---|---|---|
| `clean` | Local state matches the latest known server state; no pending operation | “Saved” or no persistent indicator |
| `local_pending` | Change is committed to local storage but not acknowledged by server | “Saved on this device · Waiting to sync” |
| `syncing` | One or more queued operations are being submitted | “Syncing…” |
| `saved` | Server/provider acknowledged the latest local change | “Saved” with acknowledgement time where useful |
| `offline` | No usable connection; local edits continue and queue | “Offline · Changes saved on this device” |
| `conflict` | Server rejected a stale/incompatible mutation | “Needs attention”; preserve both local and remote versions |
| `blocked` | Authorization, validation, or dependency failure prevents replay | Explain action required; retain recoverable draft |
| `error` | Unexpected retryable or terminal failure | Retry when safe; preserve local data |

A resource can have multiple queued operations. Its displayed state is derived from the oldest unresolved operation and latest local/server versions, not merely from browser connectivity.

## Data and local persistence model

The following are logical Dexie stores; implementations may extend existing stores rather than create duplicate ones.

### LocalResourceState

| Field | Type | Notes |
|---|---|---|
| `worldId` | UUID | Required scope |
| `resourceType` | string | Domain adapter key, e.g. card, document-node, document-block-collection, tool resource |
| `resourceId` | string | Canonical domain ID; temporary client ID permitted only for a not-yet-acknowledged create |
| `localPayload` | JSON/adapter data | Recoverable local representation; opaque provider data remains opaque |
| `baseVersion` | string/null | ETag or provider sync vector/state token from which local edits were made |
| `localVersion` | integer | Monotonic local revision |
| `serverVersion` | string/null | Latest acknowledged server version |
| `updatedAt` | timestamp | Local update time |
| `status` | enum | Derived sync state |

### PendingOperation

| Field | Type | Notes |
|---|---|---|
| `operationId` | UUID | Stable local operation ID |
| `worldId` | UUID | World boundary |
| `resourceType` | string | Registered domain adapter |
| `resourceId` | string | Canonical or temporary resource ID |
| `sequence` | integer | Monotonic per-resource order |
| `operationType` | string | Adapter-defined create/update/delete/move/etc. |
| `payload` | JSON/adapter data | Minimal operation or desired state required for replay |
| `baseVersion` | string/null | Captured ETag/version or collaboration state vector |
| `idempotencyKey` | UUID/null | Stable across every retry of the same operation |
| `createdAt` | timestamp | Enqueue time |
| `attemptCount` | integer | Retry diagnostics |
| `nextAttemptAt` | timestamp/null | Backoff scheduling |
| `status` | enum | queued, sending, conflict, blocked, acknowledged |
| `lastErrorCode` | string/null | Safe structured code; no sensitive content |

Local records are partitioned by authenticated account and World. They must not store access tokens. Sensitive content is subject to the application's existing local-data security and logout policy.

### Local transaction rules

- Persist the draft and enqueue/update the pending operation in one IndexedDB transaction.
- Coalesce unsent updates for the same resource only when the adapter confirms that intermediate states are not semantically significant. Preserve operation ordering for create/move/delete and other non-coalescible actions.
- Never coalesce across different World IDs, resource IDs, or base versions.
- A create followed by edits may be represented as one create payload only before the create is sent and only if the adapter explicitly supports this collapse.
- A delete must not erase the local recovery copy until the server confirms the delete and the configured recovery policy permits cleanup.
- On storage quota or IndexedDB failure, stop claiming local durability, surface a blocking warning, and offer copy/export recovery where supported. Do not silently continue as if queued.

## Synchronization lifecycle

### Local edit and autosave

1. The editor applies the edit immediately to its local state.
2. The resource adapter validates the local shape enough to prevent obviously invalid queue entries without pretending to replace server validation.
3. The coordinator commits the local draft and pending operation atomically to IndexedDB.
4. The UI changes to `local_pending`.
5. After a short debounce (default 700 ms, configurable per adapter), the coordinator schedules a remote flush. Continuous editing resets the debounce, but periodic max-wait flushing prevents indefinite postponement.
6. Blur, controlled navigation, and World switching request an immediate flush; they do not discard or block local recovery if the network is unavailable.
7. The adapter submits the operation using the owning API/provider's concurrency and idempotency rules.
8. On acknowledgement, the coordinator records canonical server state/version, removes or acknowledges the pending operation, invalidates dependent TanStack Query caches, and displays `saved`/ `clean`.
9. If the request fails, the operation remains durable and is classified as retryable, conflict, or blocked.

The 700 ms debounce is a default interaction policy, not a guarantee that the server receives every keystroke individually. Adapters may use different policies for large or collaborative payloads.

### Reconnect and replay

- Detect network restoration and resume queued work with bounded exponential backoff and jitter.
- Replay operations in per-resource sequence order.
- Before replay, confirm the currently authenticated account and intended World context. The server remains the final authorization authority.
- Refresh the current resource version where necessary; do not silently replace the operation's captured base version.
- Reuse the original idempotency key for every retry.
- After an acknowledgement, update local server version and re-evaluate the next queued operation.
- A transient `429` or `503` honors Retry-After when supplied; network failures use bounded exponential backoff.
- Stop automatic retry for validation, forbidden, not-found, and precondition failures until user or application action resolves the cause.
- A queue item whose resource was archived/deleted or whose membership was revoked remains visible as blocked/conflict with safe recovery options; it is never silently dropped.

### Remote changes

- Structured resources: use domain change notifications where already available; otherwise revalidate active resources through TanStack Query on reconnect, focus, and bounded polling while a World is open. Do not invent a second authoritative cache.
- Collaborative document text: ROS-042 Yjs/Hocuspocus sync owns document update propagation and conflict-free text merging.
- On receiving a remote change, update clean cached resources immediately. If local edits are pending, preserve the local draft and compare/rebase only through the adapter's defined safe merge behavior.
- Changes are visible wherever a resource is reused by invalidating/refetching canonical IDs and dependent queries, not by copying edited values into separate consumers.
- Respect document visibility and World membership when refreshing. Do not reveal inaccessible resource names, IDs, counts, or payloads in sync status.

## Conflict and recovery policy

A conflict is not a generic network retry.

1. Keep the local draft and pending operation unchanged.
2. Fetch the latest server representation only if the caller is still authorized.
3. Present the changed resource and explain that the server version advanced.
4. Offer safe actions supported by the adapter:
   - **Use server version:** discard the local pending change only after explicit confirmation.
   - **Keep a copy of my draft:** preserve/export the local content and reload canonical state.
   - **Review and apply my changes:** show a diff/compare view and submit a new mutation against the latest ETag after explicit user confirmation.
   - **Merge automatically:** only for adapter-defined merge-safe fields or CRDT state; never for arbitrary structured data.
5. Do not use last-write-wins, overwrite with stale ETags, or silently rebase a destructive operation.
6. If access is revoked, do not offer a retry that could bypass authorization. Preserve the local copy according to local-data policy and explain that access is required to sync.

For Yjs-backed text, CRDT merge behavior is provided by ROS-042. Structural operations such as adding/removing/reordering blocks remain governed by ROS-010 collection semantics and must not be treated as text CRDT updates unless ROS-042 explicitly defines that integration.

## Frontend design

### Shared coordinator

Implement a framework-independent TypeScript sync coordinator and typed domain-adapter interface, consumed by Svelte components and TanStack Query.

Adapter responsibilities:
- Identify the resource and World scope.
- Serialize/restore local drafts without data loss.
- Validate local queue payloads and determine coalescing safety.
- Submit creates/updates/deletes through the canonical domain API.
- Provide ETag/version and idempotency handling.
- Classify errors and define conflict-resolution capabilities.
- Apply canonical acknowledgements and invalidate dependent queries.
- Delegate Yjs resources to the ROS-042 provider rather than REST-serializing them.

The coordinator owns queue lifecycle, local durability, retry scheduling, aggregate status, and telemetry. It does not own domain schemas or permissions.

### UI

- Provide a subtle save-state indicator in document/Card/tool editing surfaces and a World-level pending-sync indicator when one or more operations remain unresolved.
- Show whether changes are saved on this device or acknowledged by the server.
- Provide a pending-changes view grouped by resource, with retry, inspect conflict, and copy/export draft actions where supported.
- Do not show “Saved” until server acknowledgement. On offline mode show the local-only status.
- Preserve editor contents and selection/caret state while autosave runs.
- Keep the interface responsive while local writes and network operations occur.
- On World switch, preserve each World queue separately and show unresolved work in the previous World; do not replay it under the newly selected World.
- On logout, follow account-local data policy and explicitly warn if pending changes remain. Never silently clear them.
- Support keyboard and touch interaction for status and recovery controls.

## Backend design

### Responsibilities

No separate sync microservice is introduced. Domain services remain responsible for persistence, validation, authorization, and versioning.

Every participating mutation endpoint must:
- Validate active account, World membership, role, and applicable resource/document permission at request time.
- Validate World/resource identity and reject cross-World references.
- Provide a durable acknowledgement only after the database transaction or collaboration provider has persisted the update.
- Support optimistic concurrency for mutable structured resources using ETag/If-Match or an equivalent domain version token.
- Support idempotency for retriable create/non-idempotent operations.
- Return the canonical resource representation and new version after success.
- Return stable error codes for validation, authorization, missing resources, stale versions, and transient dependency failures.
- Avoid logging content bodies, secrets, or complete opaque payloads.

### Persistence and events

- PostgreSQL remains the source of truth for REST-backed resources.
- Resource mutation and audit/change metadata commit atomically where the domain contract requires it.
- If the application publishes resource-change notifications, publish only after commit (prefer an outbox row written in the same transaction where reliable delivery is needed). Notifications are invalidation hints, not an alternative source of truth.
- Consumers must re-fetch canonical resource data under current authorization.
- Do not add a global change-feed endpoint or event broker in this feature unless a concrete existing client gap is demonstrated; the first implementation uses existing resource APIs, TanStack Query revalidation, and ROS-042 collaboration transport.
- Yjs persistence and document update propagation remain under ROS-042/Hocuspocus.

### Domain integration matrix

| Resource | Canonical persistence path | Concurrency/replay | ROS-053 responsibility |
|---|---|---|---|
| World metadata | ROS-002 API | ETag/If-Match; idempotency for create if queued | local draft, queue, retry, state |
| Card | ROS-004 API | ETag/If-Match; Idempotency-Key for create | local draft, queue, retry, state |
| Document/folder hierarchy | ROS-009 API | ETag/If-Match; idempotent create | local draft, queue, retry, state |
| Content block collection | ROS-010 API | Collection ETag/If-Match; Idempotency-Key for create | local draft, queue, retry, state; preserve unknown blocks |
| Collaborative text | ROS-042 provider | Yjs state vectors/updates | local recovery and aggregate state; do not REST-patch CRDT state |
| Specialized tool resources | Owning tool API/provider | Domain-defined version/idempotency | adapter integration; no generic payload assumptions |
| Media assets | ROS-025 | Media-owned lifecycle and upload semantics | show upload/save status through media adapter; never duplicate asset storage |

Existing API gaps discovered during implementation must be resolved in the owning feature contract rather than hidden in the coordinator.

## Authorization and security

- World ID is mandatory for every queue item and adapter operation.
- World owner/admin/editor/viewer capabilities are resolved by the existing membership service; role names do not replace resource permissions.
- Document read/write restrictions are enforced for nested document content and every retry.
- A queued operation created while authorized may be rejected later after membership or permission changes.
- Cached data may be displayed only according to the application's established offline-access policy; it does not grant permission to sync or disclose newly fetched data.
- Never replay an operation across Worlds or accounts.
- Do not put credentials, session tokens, or sensitive permission snapshots in IndexedDB queue payloads.
- Errors and sync summaries must not leak inaccessible resource metadata.

## Error handling

| Condition | Behavior |
|---|---|
| Offline/network timeout | Keep durable local operation; retry with backoff |
| Local IndexedDB write failure/quota | Warn that local durability failed; stop claiming saved locally; preserve in-memory draft and offer recovery |
| `400` malformed request | Block operation; retain draft; surface actionable error |
| `401` unauthenticated/inactive account | Pause queue and request authentication; retain local data |
| `403` permission denied | Mark blocked; retain local copy; no automatic retry loop |
| `404` missing/inaccessible resource | Mark blocked/conflict without revealing existence; retain local copy |
| `409` domain conflict | Fetch/compare if authorized; require resolution |
| `412` stale ETag | Enter conflict flow; never overwrite |
| `422` validation failure | Keep draft and show field-level errors; retry only after correction |
| `428` missing precondition | Adapter/contract defect; block and report |
| `429` rate limited | Honor Retry-After and retry safely |
| `5xx`/`503` | Retain queue and retry with bounded backoff |
| Unknown block/provider | Preserve opaque payload; do not rewrite or discard |

## Observability

Record structured metadata: operation ID, resource type, World ID, attempt count, queue age, duration, result class, error code, and correlation ID. Avoid recording content, raw payloads, credentials, or private resource names. Metrics should include pending queue size/age, replay success/failure, conflict frequency, local storage failures, and sync latency.

## Acceptance-criteria mapping

- **World/workspace context:** queue items and UI states are World-scoped; switching Worlds does not mix or replay data across contexts.
- **Relevant flows and unavailable states:** local edit, autosave, offline queue, reconnect replay, remote refresh, conflict recovery, permission revocation, and storage/network failures are specified.
- **Persistence and reuse:** canonical domain APIs remain the source of truth; successful acknowledgements update shared cache entries and dependent views by stable resource ID.
- **Membership, document permissions, role:** every replay is reauthorized by the owning backend service; local cached permissions never authorize mutations.
- **No silent loss or overwrite:** local drafts are durable before queue acknowledgement; stale writes are rejected; conflicts retain both local and remote states until an explicit safe resolution.

## Implementation work items

### Frontend

1. Inspect and reuse existing Dexie schemas, TanStack Query cache conventions, and draft persistence before adding stores.
2. Implement the typed sync coordinator, per-resource adapter interface, queue state machine, and account/World partitioning.
3. Implement atomic local draft + operation persistence, safe coalescing, idempotent replay, bounded backoff, reconnect handling, and resource ordering.
4. Integrate ROS-002, ROS-004, ROS-009, and ROS-010 adapters; coordinate Yjs status with ROS-042 without duplicating its transport.
5. Add save-state indicators and pending/conflict recovery surfaces across editable World resources.
6. Add tests for offline/reload recovery, World switching, duplicate retry, resource ordering, conflict preservation, permission revocation, storage failure, and unknown payload preservation.

### Backend

1. Audit ROS-002/004/009/010 and participating resource APIs for ETag/If-Match, idempotency, canonical acknowledgement, and stable error behavior; update the owning contracts where gaps exist.
2. Ensure every participating mutation revalidates account, World membership, role, and effective document/resource permission at replay time.
3. Ensure resource writes and audit/change metadata are atomic and that acknowledgement occurs only after durable persistence.
4. Add or standardize post-commit invalidation notifications only where existing infrastructure supports them; do not introduce a broker or new service.
5. Add integration tests for stale writes, duplicate idempotency keys, permission changes between queue and replay, cross-World rejection, and transient failure behavior.

### Shared contract gate

Frontend and backend agents must agree on adapter behavior for each resource before implementation. The domain API remains the source of truth; no generic endpoint may bypass domain validation or concurrency rules.

## Verification

- Editing while online immediately updates the UI and becomes locally durable without waiting for the network.
- A successful remote acknowledgement changes the state to saved and the resource remains correct after reload.
- Editing offline, refreshing/restarting the app, and reconnecting replays the pending change exactly once.
- Two devices editing the same versioned resource cannot silently overwrite one another; stale writes produce a recoverable conflict.
- A queued create retried after a lost response does not create duplicates.
- Operations for one resource replay in order; an unresolved conflict blocks dependent later operations.
- Switching Worlds never replays pending changes under the wrong World.
- Revoked membership or document permission prevents replay while preserving the local draft.
- A successful mutation is reflected in all consumers that reference the canonical resource ID.
- An unknown content block remains intact when another supported block is edited or synchronized.
- Local storage failure is not represented as a successful local save.
- ROS-042 collaborative text uses Yjs/Hocuspocus synchronization and does not create competing REST writes.
- ROS-054 revision history remains a separate capability and is not implicitly implemented by autosave.
