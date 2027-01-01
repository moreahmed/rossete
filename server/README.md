# Rossete server

## Entity detection integration (ROS-014)

`POST /api/v1/worlds/{worldId}/documents/{documentId}/entity-detections` is a
read-only, authenticated endpoint requiring the content collection `If-Match`.
World AI preferences and effective document write permission are checked before
extraction. Suggestions never create Cards or modify document content.

Groq is the initial provider, using API key authentication. Configure
`ROSSETE_LLM_API_KEY` (or `GROQ_API_KEY`) in the server's untracked `.env` or secret
manager. The default model is `openai/gpt-oss-20b`, with base URL
`https://api.groq.com/openai/v1`; model and endpoint are configurable. No live
provider request is made at startup. Without a key, nonempty eligible text returns
`503 entity_detection_unavailable`; empty or fully excluded text succeeds with no
suggestions. Ordinary writing and saving remain available.

The provider-neutral `llm.JSONProvider` interface owns JSON generation. The Groq
adapter uses Chat Completions with JSON object mode, then validates all output.
Set `ROSSETE_LLM_PROVIDER=openai-compatible`, `ROSSETE_LLM_MODEL`, and
`ROSSETE_LLM_BASE_URL` to switch to another compatible service with its own key.
Services using other wire formats implement `JSONProvider` and are selected in
the factory; document and Card feature logic remains unchanged. The Groq key
fallback applies only when provider is `groq`. Endpoints require HTTPS except
loopback development addresses, and redirects are never followed.

The extractor receives only eligible text with excluded code/link/URL/mention
characters replaced by spaces, preserving Unicode code-point offsets. The model
receives source text as untrusted JSON data and returns grouped entities with
exact source strings and their 1-based occurrence ordinals. The application
deterministically anchors those strings to Unicode ranges; the model does not
calculate offsets. The adapter preserves grouping for contextually distinct
entities sharing a name. The server validates grounding, exclusions, ranges, overlaps, schema,
and limits, then resolves active readable Cards in the canonical document World.
Each occurrence is limited to 200 Unicode code points so its exact original text
can be preserved as the ROS-012 mention label when the user accepts it.
Provider adapters must honor the request context and cap their HTTP response
body at 1 MiB before returning it. HTTP has a 25-second timeout, the service applies a 30-second deadline, and
validates the same size limit before decoding. Rate limits may return
`EntityExtractionError{RateLimited: true, RetryAfterSeconds: ...}`; other
provider errors map to safe 503 responses without logging provider error text.

Go HTTP API for Rossete. ROS-001 implements platform-admin user account administration and authentication for `super_admin`, `platform_admin`, and `user` accounts.

## Run

The first start requires explicit super-admin bootstrap secrets; there are no built-in bootstrap
credentials and no static bearer-token fallbacks.

```sh
ROSSETE_DATABASE_URL='postgres://rossete:replace-me@localhost:5432/rossete?sslmode=disable' \
ROSSETE_TOKEN_SECRET='replace-with-a-stable-random-secret-at-least-32-characters' \
ROSSETE_SUPERADMIN_USERNAME=root@example.com \
ROSSETE_SUPERADMIN_PASSWORD='choose-a-long-password' \
ROSSETE_MEDIA_DIR=./var/media \
go run ./cmd/server
```

Environment variables:

The server loads an optional `.env` file from its current working directory at startup.
Variables already set in the process environment take precedence over values in `.env`.

| Variable | Required | Purpose |
|---|---|---|
| `ROSSETE_ADDR` | no (default `:8080`) | HTTP listen address |
| `ROSSETE_SUPERADMIN_USERNAME` | first start | Normalized email/login identifier for the bootstrapped `super_admin` account |
| `ROSSETE_SUPERADMIN_PASSWORD` | first start | Initial password for the bootstrapped `super_admin` account (12–128 characters) |
| `ROSSETE_TOKEN_SECRET` | yes | Stable HMAC secret (at least 32 bytes) for signing access tokens across server restarts |
| `ROSSETE_DATABASE_URL` | yes | PostgreSQL connection URL for persistent accounts, credentials, audit events, and refresh sessions |
| `ROSSETE_MEDIA_DIR` | yes | Persistent directory for uploaded media originals and thumbnails (back it up with PostgreSQL) |
| `ROSSETE_MEDIA_MAX_UPLOAD_BYTES` | no (default `20971520`) | Maximum accepted upload size in bytes (20 MiB default) |
| `ROSSETE_CORS_ORIGINS` | no (default `http://localhost:5173,http://localhost:4173`) | Comma-separated allowed browser origins |
| `ROSSETE_LLM_PROVIDER` | no (default `groq`) | `groq` or `openai-compatible` |
| `ROSSETE_LLM_API_KEY` | for AI detection | Provider API key; never sent to clients |
| `GROQ_API_KEY` | no | Groq-only fallback when `ROSSETE_LLM_API_KEY` is unset |
| `ROSSETE_LLM_MODEL` | no for Groq | Groq default `openai/gpt-oss-20b`; explicit model required for compatible services |
| `ROSSETE_LLM_BASE_URL` | no for Groq | Groq default `https://api.groq.com/openai/v1`; explicit URL required for compatible services |

The server requires PostgreSQL and fails at startup if the database URL, stable token
signing secret, or media storage directory is missing. It applies the embedded migrations on startup and records completed
migrations in `schema_migrations`. If an `accounts` table exists without migration history, startup
stops rather than replaying the initial schema over it; back up and reconcile that database before
starting this version. Keep the database URL and signing secret in the untracked local `.env` or the
deployment secret manager; the server no longer starts with memory-only storage.

Bootstrap behavior:

- Both `ROSSETE_SUPERADMIN_USERNAME` and `ROSSETE_SUPERADMIN_PASSWORD` must be present and valid
  when no `super_admin` account exists; otherwise startup fails clearly.
- The service creates exactly one active `super_admin` account and stores only a salted password
  hash. Later restarts do nothing when a `super_admin` already exists and never reset its password,
  role, or status from the environment.
- Deployment secrets must be supplied through the deployment platform or an untracked local shell.
  They are never logged, included in audit records, error messages, or events.
- The `super_admin` account is the only account provisioned from environment variables; other
  accounts are created through the account-management API.

Seeded/local data:

- Super-admin: account from `ROSSETE_SUPERADMIN_USERNAME` — role `super_admin`, status `active`
- Demo World context: `33333333-3333-4333-8333-333333333333` (accessible globally to `super_admin`)

Passwords are stored only as PBKDF2-HMAC-SHA256 hashes (an approved equivalent to Argon2id) and are
never returned by the API, logged, audited, or emitted in events. Access and refresh credentials
expire after seven days; refresh tokens are rotated on use and revoked on logout or account
deactivation. Account status and platform role are resolved from the account record on every
request, so deactivation and role changes take effect immediately. Revoked sessions are never
restored by reactivation.

## Endpoints

| Method | Path | Behavior |
|---|---|---|
| `POST` | `/api/v1/auth/login` | Authenticate a super-admin, administrator, or normal user; returns access/refresh credentials |
| `POST` | `/api/v1/auth/refresh` | Rotate refresh credentials and issue a new access token |
| `GET` | `/api/v1/auth/me` | Return the authenticated account and role |
| `POST` | `/api/v1/auth/logout` | Revoke the current refresh session (idempotent, `204`) |
| `POST` | `/api/v1/admin/accounts` | Create account with `initialPassword` (`201`, `ETag`) |
| `GET` | `/api/v1/admin/accounts` | List accounts with search, filters, and cursor pagination |
| `GET` | `/api/v1/admin/accounts/{accountId}` | Retrieve account (`ETag`) |
| `PATCH` | `/api/v1/admin/accounts/{accountId}` | Merge-patch mutable fields with `If-Match` optimistic concurrency (`ETag`) |
| `DELETE` | `/api/v1/admin/accounts/{accountId}` | Soft-remove (deactivate) idempotently (`204`) |
| `POST` | `/api/v1/admin/accounts/{accountId}/activate` | Activate a pending account (`ETag`) |
| `POST` | `/api/v1/admin/accounts/{accountId}/reactivate` | Reactivate a deactivated account (`ETag`) |
| `GET` | `/api/v1/worlds` | List active Worlds visible to the caller with search and cursor pagination |
| `POST` | `/api/v1/worlds` | Create a World owned by the authenticated account (`201`, `ETag`) |
| `GET` | `/api/v1/worlds/deleted` | List deleted Worlds owned by or administratively visible to the caller |
| `GET` | `/api/v1/worlds/{worldId}` | Retrieve a visible World (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}` | Merge-patch World metadata/theme with `If-Match` optimistic concurrency (`ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}` | Soft-delete a World idempotently, retaining its content (`204`) |
| `POST` | `/api/v1/worlds/{worldId}/restore` | Restore a soft-deleted World (`ETag`) |
| `GET` | `/api/v1/worlds/{worldId}/preferences` | Retrieve effective World preferences and appearance (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}/preferences` | Merge-patch AI and appearance preferences with `If-Match` (`ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/preferences` | Reset preferences to defaults with `If-Match`, idempotently (`ETag`) |
| `GET` | `/api/v1/worlds/{worldId}/cards` | List/search visible active Cards with type, parent-document, and cursor filters |
| `GET/POST` | `/api/v1/worlds/{worldId}/relation-trees` | List and create World Relation Trees |
| `GET/PATCH/DELETE` | `/api/v1/worlds/{worldId}/relation-trees/{treeId}` | Read, update, and soft-delete a tree |
| `GET/POST` | `/api/v1/worlds/{worldId}/relation-trees/{treeId}/variants` | List, create, and duplicate variants |
| `GET/PATCH/DELETE` | `/api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}` | Read, update, and soft-delete a variant |
| `GET/PUT` | `/api/v1/worlds/{worldId}/relation-trees/{treeId}/variants/{variantId}/graph` | Read and atomically replace a graph snapshot with `If-Match` |
| `POST` | `/api/v1/worlds/{worldId}/cards` | Create a Card with optional `Idempotency-Key` (`201`, `ETag`, `Location`) |
| `GET` | `/api/v1/worlds/{worldId}/cards/{cardId}` | Retrieve a visible active Card (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}/cards/{cardId}` | Merge-patch Card fields with `If-Match` (`ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/cards/{cardId}` | Soft-delete a Card with `If-Match`, idempotently (`204`) |
| `GET` | `/api/v1/worlds/{worldId}/card-types` | List active World Card types, subtypes, and property definitions |
| `POST` | `/api/v1/worlds/{worldId}/card-types` | Create a World Card type with subtypes/property definitions (`201`, `ETag`, `Location`) |
| `GET` | `/api/v1/worlds/{worldId}/card-types/{typeId}` | Retrieve a Card type, including archived types (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}/card-types/{typeId}` | Update a Card type with `If-Match`, rejecting invalidating changes (`409`, `ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/card-types/{typeId}` | Archive an unused Card type with `If-Match` (`204`) |
| `GET` | `/api/v1/worlds/{worldId}/media` | List/search visible active media with tag, usage, status, and cursor filters |
| `POST` | `/api/v1/worlds/{worldId}/media` | Upload one JPEG, PNG, WebP, or GIF image (`Idempotency-Key`, `201`, `ETag`, `Location`) |
| `GET` | `/api/v1/worlds/{worldId}/media-tags` | List tags and active-asset counts for the World |
| `GET` | `/api/v1/worlds/{worldId}/media/{mediaId}` | Retrieve media metadata (`ETag`); removed assets require manage permission |
| `PATCH` | `/api/v1/worlds/{worldId}/media/{mediaId}` | Rename or retag an active asset with `If-Match` (`ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/media/{mediaId}` | Soft-remove an asset with `If-Match`; used assets need `confirmInUse=true` (`204`) |
| `POST` | `/api/v1/worlds/{worldId}/media/{mediaId}/restore` | Restore a removed asset with `If-Match` (`ETag`) |
| `GET` | `/api/v1/worlds/{worldId}/media/{mediaId}/content` | Download `original` or `thumbnail` bytes with byte ETag and `If-None-Match` (`304`) |
| `GET` | `/api/v1/worlds/{worldId}/media/{mediaId}/usages` | List Card/template usages visible to the caller with cursor pagination |
| `GET` | `/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks` | List the canonical ordered content blocks and version (`ETag`) |
| `POST` | `/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks` | Insert a supported block with `If-Match` and optional `Idempotency-Key` (`201`, `ETag`, `Location`) |
| `GET` | `/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks/{blockId}` | Retrieve one content block, preserving unknown provider payloads (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks/{blockId}` | Update a supported block payload with `If-Match` (`ETag`) |
| `POST` | `/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks/{blockId}/move` | Reorder a block with `If-Match`, normalizing positions (`ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/documents/{documentId}/content-blocks/{blockId}` | Remove a block with `If-Match`, normalizing positions (`204`, `ETag`) |

`/api/v1/auth/me` and `/api/v1/auth/logout` require any authenticated active account. All
`/api/v1/admin/accounts` routes require either the `platform_admin` or `super_admin` platform role.
`X-World-ID` is optional on account routes; when supplied it must be a valid UUID for a World
visible to the caller. `platform_admin` and `user` accounts require World membership; `super_admin`
has explicit global World scope and may access any existing World without membership. All
mutations include actor, action, resource, World context, timestamp, and correlation id in the audit
trail.

Example:

```sh
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"email":"root@example.com","password":"choose-a-long-password"}' \
  'http://127.0.0.1:8080/api/v1/auth/login'

curl -s -H 'Authorization: Bearer <accessToken>' \
  'http://127.0.0.1:8080/api/v1/auth/me'

curl -s -H 'Authorization: Bearer <accessToken>' \
  'http://127.0.0.1:8080/api/v1/admin/accounts?limit=25'

curl -s -X POST -H 'Authorization: Bearer <accessToken>' \
  -H 'Content-Type: application/json' \
  -d '{"email":"new@example.com","displayName":"New User","initialPassword":"initial-password-123"}' \
  'http://127.0.0.1:8080/api/v1/admin/accounts'
```

The API contracts are `../docs/contracts/openapi/ROS-001-user-accounts.yaml`,
`../docs/contracts/openapi/ROS-002-worlds.yaml`,
`../docs/contracts/openapi/ROS-003-world-preferences.yaml`,
`../docs/contracts/openapi/ROS-004-cards.yaml`,
`../docs/contracts/openapi/ROS-010-content-blocks.yaml`, and
`../docs/contracts/openapi/ROS-025-media.yaml`.
World routes require an authenticated active account and enforce World membership and role
independently from platform roles (`super_admin` has explicit global administrative scope).
World mutations accept `If-Match` version ETags and commit audit entries atomically; soft deletion
keeps content references intact and restoration makes the World available again.
World preferences share the World version and ETag: active members can read effective preferences,
while owners, World admins, and `super_admin` can update or idempotently reset them. Preference
mutations and reset audits commit with the World version increment.
Card routes are World-scoped with soft-deleted Card tombstones and atomic audit entries. Active
members can read Cards; owners, admins, editors, and `super_admin` can create, update, and delete
Cards; owners, admins, and `super_admin` can manage Card types. `platform_admin` does not bypass
World membership. Card and Card-type mutations require `If-Match` (`428` when missing, `412` on a
stale ETag), and Card creation accepts an optional UUID `Idempotency-Key` scoped to the World and
caller. Successful Card and Card-type responses expose the `X-Rossete-Can-Create-Cards`,
`X-Rossete-Can-Update-Cards`, `X-Rossete-Can-Delete-Cards`, and
`X-Rossete-Can-Manage-Card-Types` capability headers; CORS allows `Idempotency-Key` and exposes
the capability headers, `ETag`, and `Location`.
Media routes are World-scoped. Active members can list, view, download, list tags, and list
usages; Owners, Admins, Editors, and `super_admin` can upload, edit, remove, and restore. Removed
assets are visible and downloadable only to managers. Non-members, deleted Worlds, and
cross-World media IDs return `404`; members without manage permission receive `403`.
`platform_admin` does not bypass World membership. Uploads detect JPEG, PNG, WebP, and GIF from
bytes (rejecting SVG and spoofed content types), enforce the configured byte limit and 40
megapixel ceiling before full decode, apply EXIF orientation, preserve immutable originals, and
store a thumbnail at upload (longest edge 512 px without upscaling; PNG for transparent images,
JPEG otherwise; first frame for GIF). Upload replays with the same `Idempotency-Key` and bytes
return the original asset, while different bytes return `409 idempotency_key_reused`.
Media metadata and mutations require `If-Match` (`428` when missing, `412` when stale), soft
removal keeps bytes and references for restore, and deleting a used asset requires
`confirmInUse=true` after the visible/hidden usage check (`409 media_in_use`). Usages are derived
from active Cards and active Card templates (deleted Cards excluded, `mediaId` matched at any
depth case-insensitively) and filtered by document read access. Content responses carry
`X-Content-Type-Options: nosniff`, `Cache-Control: private, no-cache`, and a byte ETag; successful
media responses carry `X-Rossete-Can-Manage-Media`. Card and Card-template media references are
validated through the media resolver; unchanged existing `mediaId` values remain saveable even
after the asset is removed, while newly introduced removed, cross-World, or unknown IDs are
rejected.
Document content-block routes are document-scoped and require an active ROS-009
`document` node (folders and archived mutations return `404`/`409`, and
cross-World IDs return `404`). Reads require effective document read; mutations
require effective document write, `If-Match` collection version (`428` missing,
`412` stale with the current `ETag`), and return a strong collection `ETag`.
Baseline `text` (ProseMirror JSON `data.content`) and `media` (`data.mediaId`
referencing a visible active ROS-025 asset in the same World) providers validate
payloads; unknown block types remain readable as opaque data and can only be
moved or deleted, while payload edits return `409 block_provider_unavailable`.
Block mutations update positions, increment the collection version, and write
structural audit entries atomically; creation accepts an optional UUID
`Idempotency-Key` scoped to the World and caller.
Error responses use `{ "code", "message", "fieldErrors"?, "retryAfterSeconds"? }`.
`X-Request-ID` is echoed and stored in audit entries.

Login errors are identical for unknown emails, wrong passwords, pending accounts, and deactivated
accounts (`401`). Repeated failed attempts trigger temporary account lockout (`429` with
`Retry-After` and `retryAfterSeconds`). Passwords and tokens are excluded from logs, audit entries,
and domain events.

## Structure

```text
cmd/server/                         process wiring, bootstrap, and graceful shutdown
internal/features/accounts/         handlers, service, repository, auth, bootstrap, passwords, sessions, validation, tests
internal/features/worlds/           World handlers, service, repository, access checker, validation, tests
internal/features/cards/            Card/Card-type handlers, service, repositories, validation, block registry hooks, tests
internal/features/contentblocks/    Document content-block handlers, service, provider registry, text/media providers, repositories, tests
internal/features/media/            Media handlers, service, memory/PostgreSQL repositories, BlobStore, image processing, usage providers, tests
internal/features/search/           World search API, PostgreSQL projection, durable indexing queue, ranking, cursors, and tests
internal/platform/config/            environment variable names and runtime configuration loader
internal/platform/httpapi/          correlation ID, CORS, panic recovery
internal/platform/httpx/            JSON/error HTTP helpers
migrations/0001_create_accounts.sql canonical relational schema
migrations/0002_account_credentials_and_sessions.sql super_admin role, audit World context, credential and refresh-session schema
migrations/0003_allow_account_activation.sql account activation audit action
migrations/0004_create_worlds.sql   World metadata, membership FK, and world audit actions
migrations/0005_world_preferences.sql World preference JSONB, validation constraints, and preference audit actions
migrations/0006_create_cards.sql    Card, Card-type, create-idempotency, and Card audit schema
migrations/0007_card_type_active_name_uniqueness.sql active-only Card type name uniqueness
migrations/0008_create_card_templates.sql Card templates and audit actions
migrations/0009_untyped_cards_and_system_templates.sql untyped Cards and system template provenance
migrations/0010_global_system_card_types.sql global system Card types
migrations/0011_create_document_nodes.sql  document tree nodes, Card parent-document relations, and document audit actions
migrations/0012_create_media_assets.sql media assets, upload idempotency, indexes, and media audit actions
migrations/0013_create_document_content_blocks.sql document content-block collection, ordering state, creation idempotency, and audit fields
migrations/0014_create_search.sql    search projection, GIN index, transactional change queue, and lifecycle triggers
migrations/0015_search_partial_and_similar.sql pg_trgm extension, namespace adapter, and relevant fragment/typo excerpts
```

The server uses PostgreSQL-backed account, credential, audit, and refresh-session stores. Account
mutations and audit entries are committed in the same transaction; domain events are published only
after a successful commit. Memory-backed repositories remain available for tests only.

Business rules include duplicate-email `409`, stale-version `409`, protection of the final active
`super_admin` and final active `platform_admin` (`409`), idempotent deactivation, and reactivation
that preserves the account's platform role, never restores revoked sessions, and never restores
World memberships.

## Tests

```sh
go test ./...
go test -race ./...
```

Set `ROSSETE_TEST_DATABASE_URL` to a PostgreSQL connection URL to run the search
integration test. It creates a unique temporary schema, applies all migrations
there, and drops that schema on completion. The database user needs permission
to create schemas; normal application tables are left unchanged. Migration 0015
installs the trusted `pg_trgm` extension in `public` when absent, which requires
`CREATE` privilege on the database. A pre-existing extension stays in its own
schema. Integration-test cleanup never removes this shared extension.

World search is available at `GET /api/v1/worlds/{worldId}/search?q=...`.
Plain queries match case-insensitive literal fragments across titles, aliases
and searchable text, requiring every term to match. Alphanumeric terms of four
or more characters also accept close whole-word spellings (similarity threshold
0.35 for four characters and 0.4 for longer terms); short terms use fragments
only. Quoted phrases, standalone `OR`, and leading negation keep PostgreSQL's
precise web-search behavior. `%` and `_` in plain queries are literal characters.
Exact titles rank first, then title/alias fragments and full-text matches, with
fuzzy matches lower. Excerpts locate relevant text even deep inside a document.
The ranking version is `search-v2`; older pagination cursors require a fresh
search. Existing indexed content needs no rebuild.
The indexer consumes committed changes every two seconds in bounded batches and
reconciles missing or stale projections every five minutes. Search uses current
document permissions and canonical lifecycle state before ranking. Query logs
contain status, duration and result counts; periodic index logs report queue
size, retry count and oldest queued-change age without queries or source text.
Wiki search remains unregistered until an authoritative publication/access
adapter exists.
