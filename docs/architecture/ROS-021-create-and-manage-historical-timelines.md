# ROS-021: Create and manage historical Timelines

## Status

Proposed — implementation-ready design.

## Source and traceability

- Backlog: ROS-021 — Create and manage historical Timelines.
- ClickUp: [ROS-021 — Create and manage historical Timelines](https://app.clickup.com/t/124ebdj9kxv), Wisteria → Rossete → Development; priority High; status In progress.
- SRS: §3 Main System Structure, §5.1 Content Block System, §6.4 Visual Relationship Systems, §8.2 Timelines and Historical Systems; FR-017 and FR-018.
- Dependencies recorded on the ClickUp task: ROS-004 (Cards) and ROS-005 (Card types/subtypes).
- Related: ROS-009 (document hierarchy), ROS-010 (content blocks), ROS-015 (explicit Card relationships), ROS-020 (Maps), ROS-022 (Relation Trees), ROS-025 (media gallery), ROS-053 (save/sync), ROS-054 (revisions).
- Stack: `docs/tech-stack.md` — Svelte 5/SvelteKit, TypeScript, TanStack Query, IndexedDB/Dexie, Go modular monolith, PostgreSQL.
- API contract: `docs/contracts/openapi/ROS-021-historical-timelines.yaml`.

The ClickUp task contains generic capability-level acceptance criteria and identifies ROS-004 and ROS-005 as blockers. It has no subtasks or linked tasks in the retrieved task record. Further ClickUp searches and discussion inspection were unavailable because the ClickUp connector had reached its daily request limit. The ClickUp hierarchy identifies the root workspace as “Workspace” and the Rossete project as a folder under Wisteria; it is not a separately named workspace. The repository root README.md was not retrievable at the configured path. The SRS, technical stack, ROS-010 block design, ROS-015 design/contract, and existing timeline block registry were inspected.

## Problem

Creators need to organize a World’s history as a chronological visual system without duplicating the Cards that describe its people, places, organizations, objects, and other entities. A timeline must support both isolated historical events and long-running periods, while allowing the World to define its own calendar rules—including calendars whose year numbering resets across Eras.

The SRS describes Timelines as specialized Worldbuilding tools that can create their own documents and be embedded inside other documents. ROS-010 already recognizes a `timeline` block type, but its current registry only validates a generic `config` object. That placeholder is not a timeline domain model or a persistence contract. ROS-021 owns timeline data, calendar semantics, ordering, and timeline editing; ROS-010 continues to own document/block placement.

## Goals

- Create, view, update, and remove World-scoped Timelines.
- Support Earth-style, generic 12-month/30-day, and custom calendars.
- Support custom month names, days per month, and hours per day.
- Provide reusable calendar presets.
- Represent extended Ages as date ranges and Events as date-specific occurrences.
- Support linear time and cyclical time with multiple named Eras, year ranges, and year suffixes.
- Support configurable date precision without inventing missing month/day/hour values.
- Give Ages and Events names, descriptions, media, color, icon, and links to Cards.
- Provide stable chronological ordering and a usable visual timeline.
- Make Timelines available as standalone tools and as references embedded in ROS-010 documents.
- Enforce World membership, document permissions where embedded, and role capabilities on the server.
- Persist changes safely and preserve drafts through invalid, offline, conflict, and unavailable states.

## Non-goals

- Creating or editing Cards, Card types, or Card properties (ROS-004/005/007).
- Automatically deriving timeline entries from Card dates, prose, mentions, or relationships.
- Treating an Age or Event as a canonical Card. They are timeline-owned historical records that may reference Cards.
- Editing maps, Relation Trees, World Graphs, or their presentation state.
- Defining a universal chronology shared across Worlds.
- Time-zone conversion, astronomical calendars, leap-second handling, or arbitrary mathematical calendar engines beyond the supported custom month/day/hour rules.
- Collaborative simultaneous editing/Yjs transport (ROS-042).
- Revision browsing/restoration (ROS-054); ROS-021 mutations must remain compatible with the shared revision/sync architecture.
- A new service, database, queue, or third-party calendar dependency.

## Product and architecture decisions

1. **A Timeline is a first-class World-scoped resource.** It is not a Card, a document, or a content-block array. It has its own stable ID and lifecycle. It may be opened as a standalone tool and referenced by one or more ROS-010 document blocks.
2. **Timeline content is canonical in ROS-021.** A ROS-010 `timeline` block stores a reference to a Timeline plus optional view configuration; it does not copy Ages, Events, or calendar definitions. Editing a Timeline updates every authorized embed that references it.
3. **The World is the ownership and authorization boundary.** Every Timeline, Calendar preset, Era, Age, Event, and Card link belongs to the same World. Cross-World Card links and cross-World embeds are rejected without disclosing hidden resources.
4. **One Timeline has one active calendar configuration.** Calendar changes are validated against existing Era, Age, and Event dates before commit. A change that would make existing dates invalid returns 409 with actionable validation details; the server never silently shifts or truncates dates.
5. **Built-in calendars are presets, not mutable global state.** Earth-style and generic 12×30 calendars are available as built-in presets. A user can create a World-scoped custom preset by copying a preset or defining a calendar. Editing a saved preset affects future selections only; existing Timelines retain a snapshot of the calendar rules they selected unless the user explicitly applies a compatible preset update.
6. **Calendar configuration is explicit and bounded.** A calendar has a stable key, display name, ordered months (name and days), hoursPerDay, and a calendar kind. Earth-style preset month lengths follow the standard Gregorian month sequence and leap-year rule. Generic preset has twelve 30-day months. A custom calendar has 1–24 months, each with a unique normalized name and 1–999 days, and 1–1000 hours per day. Calendar calculations use proleptic Gregorian rules for the Earth preset and the declared fixed month lengths for generic/custom presets; no locale-dependent parsing is used.
7. **Date precision is represented, not guessed.** A date contains year and optional month/day/hour fields plus an explicit precision: year, month, day, or hour. The fields required by precision must be present; less precise dates must not contain more precise fields. A year-only Event remains year-only in storage and display. Calendar validation rejects invalid month/day/hour combinations.
8. **Time mode is explicit.** Linear timelines use a single continuous year axis and do not require Eras. Cyclical timelines require at least one Era. Each Era has a name, year start/end (inclusive), and optional suffix. Dates in a cyclical timeline must identify the Era; a year value is interpreted within that Era. The same numeric year in two Eras is not treated as the same instant.
9. **Ages are periods; Events are points.** An Age has startDate and endDate and renders as a bar. An Event has one date and renders as an occurrence. Age boundaries may have different precisions; validation compares their normalized interval bounds and rejects an end that precedes the start. Event date precision remains independently configurable.
10. **No implicit ordering by creation time.** Timeline entries are sorted by normalized chronology, then by stable ID as a deterministic tie-breaker. Entries with overlapping or imprecise dates are allowed; the UI communicates uncertainty and does not invent an exact ordering within an indistinguishable interval. Users can optionally set a displayOrder tie-breaker for entries sharing the same normalized start.
11. **Card links are references, not copies.** An Age or Event may link to zero or more active, readable Cards in the same World. Store link associations by IDs. Card rename/type change is reflected on subsequent reads. Soft-deleted or unreadable Cards are omitted from the visible link projection; restoring a Card makes the link visible again when authorized. Permanent cleanup follows Card lifecycle policy.
12. **Media is owned by ROS-025.** Age/Event image selection stores a media asset ID, not bytes or a public URL. Resolve and authorize the asset through the existing World media service. Removing a timeline image reference does not delete the media asset.
13. **Mutations use optimistic concurrency.** Timeline and child-resource mutations require the current Timeline ETag via If-Match and return a new ETag. Missing preconditions return 428; stale versions return 412. Creation may accept Idempotency-Key. Mutation plus audit/change record is atomic.
14. **Soft removal preserves references safely.** Removing a Timeline soft-deletes it. It disappears from normal lists and embedded views, while restore/retention behavior follows the shared World resource lifecycle. Removing an Age or Event soft-deletes only that entry. Removing a Calendar preset does not invalidate Timelines already using its snapshotted configuration.
15. **Authorization is server-side.** Standalone operations require active World membership and the relevant timeline read/write capability. An embedded read additionally requires read permission on the containing document; embedded mutations require both timeline write capability and effective document write permission. Client-side controls are hints only.
16. **No new technology.** Use the existing frontend, API, persistence, media, authorization, audit, and local-first synchronization boundaries. Follow the repository’s current runtime implementation conventions rather than introducing a parallel stack or attempting a stack migration within ROS-021.

## Domain model

### Timeline

| Field | Type | Rules |
|---|---|---|
| id | UUID | Server-generated |
| worldId | UUID | Immutable owning World |
| name | string | Required, trimmed, 1–200 characters |
| description | string/null | Optional, max 10,000 characters |
| timeMode | enum | `linear` or `cyclical` |
| calendar | object | Immutable-by-reference snapshot of calendar rules |
| eras | collection | Required for cyclical mode; empty for linear mode |
| createdBy / updatedBy | UUID | Audit actor |
| createdAt / updatedAt | date-time | Server timestamps |
| deletedAt | date-time/null | Soft removal |
| version | integer | Monotonically increasing |

### Calendar snapshot

| Field | Type | Rules |
|---|---|---|
| kind | enum | `earth`, `generic`, `custom` |
| presetId | UUID/null | Optional World preset source; snapshot remains authoritative |
| name | string | Display name |
| months | array | Ordered month definitions |
| months[].name | string | Unique after Unicode normalization/case folding |
| months[].days | integer | 1–999 |
| hoursPerDay | integer | 1–1000 |
| leapYearRule | object/null | Earth preset only; Gregorian rule identifier |

The Earth preset uses Gregorian month lengths and leap years. Generic and custom calendars use fixed month lengths as defined in the snapshot. A custom calendar with variable month lengths or a custom leap-year algorithm is not supported in version 1.

### Era

| Field | Type | Rules |
|---|---|---|
| id | UUID | Stable identifier |
| timelineId | UUID | Parent Timeline |
| name | string | Required, 1–100 characters |
| startYear | integer | Inclusive |
| endYear | integer | Inclusive; must be >= startYear |
| suffix | string/null | Optional display suffix, max 32 characters |
| position | integer | Stable user-defined Era order |

Cyclical Era ranges may overlap numerically because they are separate cycles, but two Eras in one Timeline must not have the same normalized name. A date's eraId disambiguates year numbering.

### Timeline entry common fields

| Field | Type | Rules |
|---|---|---|
| id | UUID | Stable server-generated ID |
| timelineId | UUID | Parent Timeline |
| kind | enum | `age` or `event` |
| name | string | Required, trimmed, 1–200 characters |
| description | string/null | Optional, max 10,000 characters |
| imageMediaId | UUID/null | Authorized ROS-025 asset |
| color | string/null | Optional validated hex color |
| icon | string/null | Optional icon key, max 100 characters; rendered through the app icon registry, never as markup |
| cardIds | UUID[] | Same-World Card references |
| displayOrder | integer | Optional tie-breaker; non-negative |
| createdBy / updatedBy | UUID | Audit actor |
| createdAt / updatedAt | date-time | Server timestamps |
| deletedAt | date-time/null | Soft removal |
| version | integer | Monotonically increasing |

Age-specific fields: `startDate`, `endDate`.
Event-specific field: `date`.

### TimelineDate

A date is a structured value, never a locale-formatted string:

| Field | Type | Rules |
|---|---|---|
| eraId | UUID/null | Required for cyclical; null for linear |
| year | integer | Required; bounded to -999999..999999 |
| month | integer/null | 1-based month index; required at month/day/hour precision |
| day | integer/null | 1-based day; required at day/hour precision |
| hour | integer/null | 0-based hour; required only at hour precision |
| precision | enum | `year`, `month`, `day`, `hour` |

For linear dates, year ordering is continuous. For cyclical dates, compare Era position first, then year/month/day/hour within the Era. Era year ranges are inclusive. Age interval comparison expands partial precision to the full represented interval: a year-only start begins at the first instant of that year, and a year-only end includes the entire year. The UI labels approximate/partial precision explicitly.

## API contract

Authoritative contract: `docs/contracts/openapi/ROS-021-historical-timelines.yaml`.

| Method | Path | Purpose |
|---|---|---|
| GET | `/worlds/{worldId}/timelines` | List Timelines |
| POST | `/worlds/{worldId}/timelines` | Create Timeline |
| GET | `/worlds/{worldId}/timelines/{timelineId}` | Read Timeline and calendar/era metadata |
| PATCH | `/worlds/{worldId}/timelines/{timelineId}` | Update Timeline metadata, mode, or calendar snapshot |
| DELETE | `/worlds/{worldId}/timelines/{timelineId}` | Soft-remove Timeline |
| GET | `/worlds/{worldId}/timelines/{timelineId}/entries` | List Ages and Events chronologically |
| POST | `/worlds/{worldId}/timelines/{timelineId}/entries` | Create Age or Event |
| GET | `/worlds/{worldId}/timelines/{timelineId}/entries/{entryId}` | Read one entry |
| PATCH | `/worlds/{worldId}/timelines/{timelineId}/entries/{entryId}` | Update one entry |
| DELETE | `/worlds/{worldId}/timelines/{timelineId}/entries/{entryId}` | Soft-remove one entry |
| GET/POST | `/worlds/{worldId}/calendar-presets` | List/create World calendar presets |
| PATCH/DELETE | `/worlds/{worldId}/calendar-presets/{presetId}` | Update/remove a World preset |
| PUT | `/worlds/{worldId}/timelines/{timelineId}/eras` | Replace Era definitions atomically |

The Era replacement endpoint is intentional: Era IDs are stable and the full set is small. The request must include the current Timeline ETag; existing date references are validated against the proposed Era set before commit. Existing Era IDs may be retained; new Eras omit IDs and receive server-generated IDs. An Era with referenced dates cannot be removed or have its range changed so that those dates become invalid.

List endpoints use opaque cursor pagination, bounded limits (1–100), stable ordering, and safe visibility filtering. Timeline entry listing supports `kind`, `eraId`, and date-range filters. Date filters use the structured TimelineDate schema and must not be interpreted using server locale.

## Embedded Timeline blocks (ROS-010 boundary)

- ROS-010 continues to own document block identity, position, and document-content ETag.
- ROS-021 owns the referenced Timeline and its data.
- A version-1 `timeline` block's `data.config` must contain `timelineId` and may contain presentation-only fields such as `viewMode` and `visibleKinds`. It must not contain duplicated entry/calendar data.
- Resolve `timelineId` in the same World as the containing document. An inaccessible, deleted, or cross-World Timeline renders a safe unavailable placeholder.
- Reading an embedded Timeline requires both document read access and Timeline read access. Mutating the Timeline requires Timeline write capability and effective document write permission for the embedding document.
- Deleting a block removes only the embedding reference; it never deletes the Timeline.
- A Timeline may be embedded in multiple documents. Updates are visible through every authorized reference.
- Coordinate the exact config validation and editor UI with the ROS-010 owner; do not silently change the ROS-010 contract as part of this feature.

### Implementation handoff

The architect-approved version-1 block config is `{ "timelineId": "uuid", "viewMode": "timeline|list", "visibleKinds": ["age", "event"] }`. Only `timelineId` is required; `visibleKinds`, when supplied, contains unique supported kinds. New and edited references validate this shape. Legacy blocks without a valid reference render an unavailable placeholder without discarding their original payload.

Embedded clients send the containing `documentId` query parameter on Timeline, entry, and Era requests. The backend verifies an active block reference in that same-World document and effective document permission in addition to the Timeline capability. Standalone requests omit this parameter and use World Timeline capabilities.

Timeline list and detail reads expose `X-Rossete-Can-Write-Timelines` as a UI capability hint. Embedded detail reflects effective document write access as well as World capability. Clients treat a missing header as read-only; server mutation authorization remains authoritative.

All Timeline, entry, and Era response ETags identify the aggregate Timeline version. Every child mutation advances this version, so edits through different embeds conflict safely. The entry's own `version` remains entry metadata and must not be used to construct the aggregate ETag. Calendar preset update ETags use the quoted preset version exposed in preset listings.

Timeline PATCH accepts optional `eras` alongside `timeMode` and `calendar` so a mode transition can satisfy all invariants atomically. Omitting `eras` preserves the current set. Switching an empty Timeline to cyclical time supplies its initial Eras; switching back to linear time supplies an empty Era set. Existing entry dates must validate against the complete proposed configuration before any change commits.

## Frontend design

### Entry points and workspace

- Add a Timelines tool entry within the current World context.
- Provide a World Timeline list with create/open/rename/remove actions and empty/loading/error states.
- Provide an embedded Timeline renderer for ROS-010 blocks using the same Timeline view component as the standalone tool.
- Keep the active World visible in the tool context; never silently switch Worlds when opening a Card link or embed.

### Create and configure

1. Create a Timeline with name, optional description, time mode, and a selected calendar preset.
2. For custom calendars, edit ordered month names/day counts and hours per day with inline validation and a live date preview.
3. For cyclical time, create and order Eras with inclusive year ranges and optional suffixes.
4. Show a warning before changing calendar/time mode when existing entries or Era dates would be affected.
5. Preserve the full form draft when validation, permission, conflict, offline, or network errors occur.

### Timeline visualization

- Render Ages as horizontal bars spanning their start/end interval.
- Render Events as point markers.
- Group or label the axis by year/month/day/hour according to the precision present and available zoom/space.
- For cyclical time, visibly segment the axis by Era and display the Era suffix; do not merge equal numeric years from different Eras.
- Visually distinguish approximate dates and partial precision.
- Provide list/accessible view so all entries remain usable without relying on color or spatial position.
- Use semantic colors and the shared icon registry; do not require a new visualization library.
- Support zoom/pan and a reset-to-fit action; avoid silently changing date data when changing the viewport.

### Entry editing

- Create Age or Event from a contextual action.
- Provide a structured date editor that adapts to calendar rules and date precision.
- Allow name, description, image, color, icon, and Card links.
- Card picker searches only active, readable Cards in the current World using ROS-004.
- Media picker reuses ROS-025.
- Allow editing/removal with explicit confirmation for destructive removal.
- Update local caches for the Timeline and all relevant embedded views after successful mutations.

### Accessibility and resilience

- All actions must be keyboard accessible and screen-reader labeled.
- Provide a chronological list alternative to the visual canvas.
- Do not use color as the only Age/Event distinction.
- Preserve drafts and unsaved edits across transient failures.
- Offline mode may show cached Timelines and queue supported mutations only through the shared sync policy; it must not claim a server mutation succeeded before acknowledgement.
- Unsupported schema versions render read-only with the original payload preserved.

## Backend design

- Implement a timeline feature module inside the existing Go modular monolith.
- Add Timeline, calendar preset, Era, Age, Event, and entry-Card-link persistence using the repository's existing database and migration conventions.
- Enforce composite World ownership constraints for Timelines, entries, Era references, media assets, and Card links.
- Keep calendar snapshot validation and date comparison in a domain package with deterministic tests.
- Validate all dates server-side; never trust client-side calendar calculations.
- Use transactions for Timeline creation, calendar/mode changes, Era replacement, entry mutation, audit, and change-feed records.
- Reuse ROS-002 World membership/capability authorization, ROS-009 effective document access for embeds, ROS-004 Card search/visibility, and ROS-025 media resolution.
- Return minimal Card summaries only for links the caller may read. Do not leak hidden Card names, IDs, or counts.
- Soft-deleted Timeline/entries are excluded from ordinary reads. A restore endpoint is not added here unless the shared lifecycle contract requires it.
- Use stable ordering and cursor pagination; cap page size and payload sizes.
- Do not infer Ages/Events from Card properties, mentions, or prose. Do not mutate Cards when an entry is created or changed.

## Persistence and indexes

Use relational tables for queryable timeline structure; use JSONB only for the immutable calendar snapshot and bounded optional presentation metadata where it is consistent with repository conventions.

Required logical tables:

- `timelines`: World, metadata, time mode, calendar snapshot, audit, soft deletion, version.
- `timeline_eras`: Era identity, year range, suffix, position, audit.
- `timeline_entries`: common Age/Event fields, kind, structured date payload, media reference, visual metadata, audit, soft deletion, version.
- `timeline_entry_cards`: entry-to-Card associations with same-World foreign keys and uniqueness.
- `world_calendar_presets`: World-owned reusable calendar definitions; built-in presets are code-defined immutable presets.

Indexes/constraints:

- World + active Timeline listing.
- World + Timeline + active entry chronology fields.
- Unique active Era normalized name per Timeline.
- Unique entry/Card association.
- Composite foreign keys enforce same-World ownership.
- Checks for supported time mode, entry kind, positive month/day/hour values, and valid year bounds.
- Foreign keys from entry media to the existing media asset relation where supported.

Exact physical date columns versus JSONB date payload can follow the existing repository's persistence style, but queryable chronology must have an indexed normalized sort key or deterministic domain projection. Do not store only a localized display string.

## Errors and consistency

Use the shared error envelope `{ code, message, fieldErrors? }`.

| Status | Condition | Required behavior |
|---|---|---|
| 400 | Malformed IDs, invalid query, invalid JSON | Preserve draft; show recoverable validation |
| 401 | Missing/invalid authentication or inactive account | Preserve draft; request re-authentication |
| 403 | No World membership, role capability, or required document permission | Do not disclose resource data |
| 404 | Timeline, entry, Card, media, or World missing/deleted/not visible | Safe unavailable state |
| 409 | Duplicate active name/preset, incompatible calendar/mode change, Era change invalidates existing dates | Explain conflict; retain draft |
| 412 | If-Match is stale | Retain draft; reload and reconcile |
| 413 | Payload or entry collection exceeds configured bounds | Explain limit; do not silently truncate |
| 422 | Invalid calendar/date/Era range, cross-World link, unsupported color/icon | Field-level feedback |
| 428 | Required If-Match missing | Reload latest representation before retry |
| 429 | Request rate limit | Preserve draft and honor Retry-After |
| 503 | Database, media, Card, or authorization dependency unavailable | Fail closed; allow retry |

Empty Timeline lists and empty entry collections are successful responses. A Timeline with no entries displays a helpful empty state. A date with lower precision is valid when its declared precision and required fields agree.

## Acceptance criteria

1. A World member with the appropriate capability can create, open, rename, update, and remove a Timeline.
2. Timelines support Earth-style, generic 12-month/30-day, and custom calendars with configurable month names, days per month, and hours per day.
3. Users can reuse calendar presets; built-in presets remain immutable and custom presets are World-scoped.
4. Users can configure linear and cyclical time. Cyclical Timelines support multiple named Eras with inclusive year ranges and optional suffixes.
5. Users can create, view, update, and remove Ages and Events. Ages have start/end dates and render as bars; Events have a date and render as points.
6. Ages and Events support name, description, image, color, icon, links to Cards, and configurable date precision.
7. Dates are validated against the selected calendar and Era. Missing precision is never silently inferred.
8. Timeline entries are displayed chronologically with deterministic handling of imprecise/overlapping dates.
9. Card links resolve to active, readable Cards in the same World and reflect canonical Card changes without copying Card data.
10. A Timeline can be embedded in an ROS-010 document by reference. Deleting an embed does not delete its Timeline; changes are reflected in every authorized embed.
11. Changes persist and are reflected consistently in standalone and embedded views.
12. World membership, role capabilities, media/Card visibility, and effective document permissions for embeds are enforced server-side.
13. Empty, invalid, unavailable, offline, stale-version, and error states provide clear feedback without losing user content.
14. No AI inference, automatic Card mutation, cross-World links, new microservice, or new technology is introduced.

## Implementation work packages

### Backend agent

- Implement timeline/calendar/era/entry domain types and deterministic calendar/date validation.
- Add migrations, constraints, indexes, repositories, and transactional services.
- Implement the OpenAPI endpoints, pagination, ETags, idempotency, and shared error envelope.
- Integrate World, document, Card, and media authorization/resolution.
- Add tests for Gregorian leap years, fixed custom calendars, precision validation, Era boundaries/cycles, overlapping ranges, Card/media lifecycle, concurrency, and permission failures.

### Frontend agent

- Add the World Timelines entry point and list/create/configuration flows.
- Build calendar and Era editors with live validation.
- Build the timeline visualization and accessible chronological list.
- Implement Age/Event CRUD, date precision controls, Card picker, and media picker.
- Add ROS-010 embedded Timeline reference rendering and unavailable state.
- Preserve local drafts and handle ETag conflicts/offline/unavailable states.

### Cross-agent contract

`docs/contracts/openapi/ROS-021-historical-timelines.yaml` is the shared source of truth. Frontend and backend agents must not independently invent calendar fields, date precision rules, Era semantics, entry types, embed config, or mutation semantics. ROS-021 owns timeline data; ROS-010 owns block placement and document content concurrency.

## Open boundaries

- The exact UI/contract handoff for the `timeline` block config must be coordinated with ROS-010. The intended reference shape is `{ "timelineId": "uuid", "viewMode": "timeline|list", "visibleKinds": ["age", "event"] }`.
- Built-in Earth-style calendar must use Gregorian leap-year behavior; any future historical/local calendar system beyond the supported rules requires a versioned calendar-engine extension.
- The current ClickUp task does not specify finer-grained acceptance criteria beyond the SRS references and generic lifecycle/access criteria. This design derives the detailed behaviors from SRS §8.2; no unverified ClickUp discussion is treated as an approved decision.
