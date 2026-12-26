# Rossete server

Go HTTP API for Rossete. ROS-001 implements platform-admin user account administration and authentication for `super_admin`, `platform_admin`, and `user` accounts.

## Run

The first start requires explicit super-admin bootstrap secrets; there are no built-in bootstrap
credentials and no static bearer-token fallbacks.

```sh
ROSSETE_DATABASE_URL='postgres://rossete:replace-me@localhost:5432/rossete?sslmode=disable' \
ROSSETE_TOKEN_SECRET='replace-with-a-stable-random-secret-at-least-32-characters' \
ROSSETE_SUPERADMIN_USERNAME=root@example.com \
ROSSETE_SUPERADMIN_PASSWORD='choose-a-long-password' \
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
| `ROSSETE_CORS_ORIGINS` | no (default `http://localhost:5173,http://localhost:4173`) | Comma-separated allowed browser origins |

The server requires PostgreSQL and fails at startup if the database URL or stable token
signing secret is missing. It applies the embedded migrations on startup and records completed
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
| `POST` | `/api/v1/worlds/{worldId}/cards` | Create a Card with optional `Idempotency-Key` (`201`, `ETag`, `Location`) |
| `GET` | `/api/v1/worlds/{worldId}/cards/{cardId}` | Retrieve a visible active Card (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}/cards/{cardId}` | Merge-patch Card fields with `If-Match` (`ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/cards/{cardId}` | Soft-delete a Card with `If-Match`, idempotently (`204`) |
| `GET` | `/api/v1/worlds/{worldId}/card-types` | List active World Card types, subtypes, and property definitions |
| `POST` | `/api/v1/worlds/{worldId}/card-types` | Create a World Card type with subtypes/property definitions (`201`, `ETag`, `Location`) |
| `GET` | `/api/v1/worlds/{worldId}/card-types/{typeId}` | Retrieve a Card type, including archived types (`ETag`) |
| `PATCH` | `/api/v1/worlds/{worldId}/card-types/{typeId}` | Update a Card type with `If-Match`, rejecting invalidating changes (`409`, `ETag`) |
| `DELETE` | `/api/v1/worlds/{worldId}/card-types/{typeId}` | Archive an unused Card type with `If-Match` (`204`) |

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
`../docs/contracts/openapi/ROS-003-world-preferences.yaml`, and
`../docs/contracts/openapi/ROS-004-cards.yaml`.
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
the capability headers, `ETag`, and `Location`. Documentation and media integration hooks are
injectable on the Card service; the default block registry validates registered block types and
the minimal typed shapes, and the default document/media hooks permit valid UUID references until
integrated with the document/media subsystems.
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
