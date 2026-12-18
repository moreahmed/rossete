# ROS-001: Create and manage user accounts

## Status

Proposed — implementation-ready design

## Source

- ClickUp task: [ROS-001 — Create and manage user accounts](https://app.clickup.com/t/124ebdj9kx5)
- Jira ID: KAN-86
- SRS: [FR-001](../../Rossete_Software_Requirements_Specification.md), FR-036, §14.1 Global Navigation
- Related backlog: [ROS-002 — Create and manage Worlds](https://app.clickup.com/t/124ebdj9kx7), [ROS-040 — Invite members to a World](https://app.clickup.com/t/124ebdj9kyd), [ROS-041 — Manage World roles and permissions](https://app.clickup.com/t/124ebdj9kyg)

## Problem

An administrator needs a supported way to create, inspect, update, and remove user accounts while preserving the account's isolation, World membership, role-based access, and auditability.

## Scope

### In scope

- Platform-administrator-only account administration.
- A globally privileged `super_admin` account bootstrapped from backend environment configuration.
- Login, session refresh, and logout for super-admins, platform administrators, and normal users.
- Create and activate an account.
- List and retrieve account details.
- Update profile and account status.
- Soft-remove or deactivate an account.
- Clear feedback for empty, invalid, unavailable, and API error states.
- Authorization based on platform role, World membership, and World/document permissions.

### Out of scope

- Public self-registration.
- Password recovery and passwordless authentication implementation.
- A static, non-expiring bearer token or a credential/token printed to application logs.
- Creator profile editing by the account owner.
- World membership invitations and role assignment (covered by ROS-040 and ROS-041).
- Content anonymization or legal deletion of account data.

## Product decision

The administrative account-management capability is separate from normal creator profile management:

- Super-admins, platform administrators, and normal users use the same credential login flow.
- Platform administrators and super-admins may create, list, view, update, and deactivate accounts; only super-admins have global World scope.
- Account owners may later manage their own profile through an account-settings API/UI, but that is not part of this task.
- Account removal is a **soft removal** (deactivate) initially. Permanent deletion is not exposed because World content, audit history, and authored records may reference the account.
- World membership and World roles are references associated with an account, not copied onto the account.

This assumption keeps account lifecycle operations independent from World lifecycle operations and avoids multiple authorization models.

## Authentication and authorization model

Login is available to `super_admin`, `platform_admin`, and `user` accounts through the same authentication endpoint. An account can authenticate only when it has `status: active`. Pending accounts must be activated before login, and deactivated accounts receive the same generic invalid-credentials response to avoid account enumeration.

After login, the platform issues a short-lived bearer access token and a refresh token. Access tokens carry only the account id and authorized platform role; World membership and World/document permissions remain server-authorized relationships and must be checked by the relevant APIs.

### Super-admin bootstrap credentials

The backend accepts `ROSSETE_SUPERADMIN_USERNAME` and `ROSSETE_SUPERADMIN_PASSWORD` as deployment secrets. For compatibility with the current login contract, `ROSSETE_SUPERADMIN_USERNAME` is the account's normalized email/login identifier. On initial bootstrap, the service creates one `super_admin` account in PostgreSQL and stores only a salted password hash using the configured password hasher. The account is thereafter treated as a normal persisted identity for login, sessions, revocation, and auditing; the environment values are not a second authentication path.

Bootstrap behavior:

- Both variables must be present and non-empty when no `super_admin` account exists. Startup fails clearly if initial provisioning is incomplete; the service must not fall back to a known username, password, or token.
- Bootstrap creates the account only when none exists. Restarting the service must not reset its password, role, or status from environment values.
- After successful provisioning, rotate the bootstrap password through the account credential-management procedure and remove the bootstrap secret from the runtime environment when operationally possible. Secret rotation must not silently overwrite the persisted credential.
- For deployments, inject these values through the deployment platform's secret mechanism. Do not commit them to source control, check them into a plain `.env` file, expose them in process arguments, or include them in logs, audit records, error messages, or telemetry.
- Local development uses explicitly supplied local secrets. There are no built-in bootstrap credentials or static bearer-token fallbacks.

The super-admin logs in through `POST /api/v1/auth/login` with the configured username and password. Successful login returns the same short-lived access token and rotating refresh token as other accounts. The access token is returned only in the HTTPS response to the authenticated client; it is never printed by the server. It remains revocable and subject to expiry and active-account checks.

### Authorization boundaries

`super_admin` is a distinct, highest platform role. It can perform all platform administration and has global World scope, including access to any World and its resources without individual World membership. This is intentionally broader than `platform_admin`, which remains subject to ordinary World membership and role checks. A super-admin token grants this capability only after authentication; it is not an anonymous bypass or a universal non-expiring key.

Every account-administration operation requires an authenticated active principal with either `platform_admin` or `super_admin`. For World-scoped requests, `super_admin` may cross World membership boundaries; normal users and platform administrators may not unless they have the required membership and permissions. Super-admin access covers all application-managed platform and World resources, but does not bypass authentication, account status, token expiry/revocation, or platform safety controls. All super-admin access to protected World data and all super-admin mutations must be auditable with actor, action, resource/World, timestamp, and correlation id.

The server must independently enforce:

1. Authentication and active-account status.
2. `platform_admin` or `super_admin` capability for `/api/v1/admin/accounts` routes.
3. Optional World context from `X-World-ID` or a validated world id in the operation.
4. Existing World membership and role checks for regular users and platform administrators; the explicit global scope for `super_admin`.
5. Read-only or unavailable behavior for protected or deactivated accounts.

The UI must hide unauthorized actions, but authorization is always enforced server-side.

## Data model

### Account

| Field | Type | Notes |
|---|---|---|
| `id` | UUID | Immutable server-generated identifier |
| `email` | string | Unique, normalized, validated |
| `displayName` | string | Required profile name |
| `avatarUrl` | string/null | Optional profile media |
| `status` | enum | `pending`, `active`, `deactivated` |
| `platformRole` | enum | `super_admin`, `platform_admin`, `user` |
| `createdAt` | RFC3339 timestamp | |
| `updatedAt` | RFC3339 timestamp | |
| `deactivatedAt` | timestamp/null | Set on soft removal |

### Credential state

Password values are never stored or returned. The credential record stores:

| Field | Type | Notes |
|---|---|---|
| `accountId` | UUID | One credential record per account |
| `passwordHash` | string | Argon2id or an approved equivalent |
| `passwordChangedAt` | timestamp/null | Used for session invalidation policy |
| `failedLoginCount` | integer | Reset after successful login |
| `lockedUntil` | timestamp/null | Temporary lockout when configured |

For account creation, `POST /admin/accounts` accepts an initial password or triggers an explicit activation credential flow. This design uses `initialPassword` for the initial implementation. Password-change and activation-credential endpoints remain follow-up capabilities rather than prerequisites for login. The super-admin bootstrap credentials are hashed before persistence. Passwords in API payloads are transmitted over TLS and excluded from logs, audit events, and telemetry.

### World membership reference

The account model should not duplicate World membership authorization. Membership remains a separate relationship:

| Field | Type | Notes |
|---|---|---|
| `worldId` | UUID | World reference |
| `accountId` | UUID | Account reference |
| `roleId` | UUID/string | World role reference |
| `status` | enum | `invited`, `active`, `removed` |

## API contract

The OpenAPI contract is at [docs/contracts/openapi/ROS-001-user-accounts.yaml](../contracts/openapi/ROS-001-user-accounts.yaml).

The contract must be updated alongside implementation to include `super_admin` in the platform-role schema and to preserve the global World authorization semantics described here.

### Operations

- `POST /api/v1/auth/login` — authenticate a super-admin, administrator, or normal user using the account email/login identifier and password.
- `POST /api/v1/auth/refresh` — rotate refresh and access tokens.
- `GET /api/v1/auth/me` — return the authenticated account and role.
- `POST /api/v1/auth/logout` — revoke the current refresh session.
- `POST /api/v1/admin/accounts` — create an account.
- `GET /api/v1/admin/accounts` — list/filter accounts.
- `GET /api/v1/admin/accounts/{accountId}` — retrieve an account.
- `PATCH /api/v1/admin/accounts/{accountId}` — update mutable account/profile fields.
- `DELETE /api/v1/admin/accounts/{accountId}` — deactivate an account. This is soft removal.
- `POST /api/v1/admin/accounts/{accountId}/reactivate` — restore a previously deactivated account.
- `POST /api/v1/admin/accounts/{accountId}/activate` — move a pending account to active.

### Behavioral rules

- Login rejects unknown email, wrong password, pending account, and deactivated account with the same `401` result to reduce account enumeration.
- The bootstrap username is normalized and unique; the super-admin account has no special authentication endpoint or reusable static bearer token.
- `ROSSETE_SUPERADMIN_USERNAME` must be a valid normalized email because the login request currently identifies accounts by email.
- Successful super-admin login returns an ordinary expiring, revocable access token and rotating refresh token. Neither credentials nor tokens are written to backend logs.
- Login applies temporary throttling and account lockout policy after repeated failures.
- Successful login returns the account identity and role plus short-lived access and refresh credentials.
- Refresh tokens are rotated on use and may be revoked on logout, password change, or account deactivation.
- `/auth/me` is available to both administrators and normal users.
- A deactivated account's existing access and refresh tokens are revoked or become ineffective immediately.
- Password values are never returned by account or authentication endpoints.
- Email addresses are trimmed and normalized before uniqueness checks.
- New accounts default to `pending` unless the system explicitly activates them.
- `platformRole` may only be changed by an authenticated `platform_admin` or `super_admin`; ordinary account-management operations cannot remove or demote the last active `super_admin`.
- A transactional invariant must preserve at least one active `super_admin`. Bootstrap configuration alone does not recreate or reset a deleted/deactivated persisted account on every restart.
- The final active `platform_admin` may not deactivate or demote themselves.
- Deactivated accounts cannot authenticate or mutate World content.
- Deactivation does not remove historical authorship or memberships.
- Reactivation does not silently restore memberships or elevated roles.
- Mutating responses include `ETag` or a version field so stale edits do not overwrite concurrent changes.
- List endpoints return pagination metadata and stable, deterministic ordering.

## Frontend design

A public `/login` route accepts the account email/login identifier and password and is available to all three account roles. It redirects users according to the server-returned role, with no role-specific login form. It provides empty-field validation, invalid-credentials feedback, loading, unavailable-service, and retry states without retaining passwords after submission.

A protected `/admin/accounts` route is added to the global navigation. It contains:

1. A searchable, paginated account table.
2. Status and platform-role filters, including a visibly protected `super_admin` identity.
3. A create-account dialog.
4. Account detail and edit panel.
5. A deactivation confirmation dialog with a clear explanation.
6. Activation action for pending accounts and reactivation for deactivated accounts.
7. Empty, loading, permission-denied, not-found, network-error, and validation states.

Forms must preserve draft values on API failure and expose field-level validation errors. Destructive actions require confirmation and must not optimistically remove identity data or membership history.

The UI must not infer authorization from a role stored only in local state. It must render from a server-provided capability or account response and handle `403` responses safely.

## Backend design

### Components

- Authentication HTTP handlers for login, refresh, logout, and current account.
- Credential service and secure password-hasher integration.
- Startup bootstrap configuration/validation for the initial super-admin account.
- Session and refresh-token store.
- Login throttling/lockout component.
- Account HTTP handlers.
- Account application service.
- Account repository.
- Authorization middleware/capability service.
- Audit writer.
- Optional account-event publisher.

### Persistence

Use a single account aggregate as the source of identity fields and status. Store profile and account fields separately only if the profile becomes independently versioned.

For this task:

- Account and profile fields belong to the account aggregate.
- World memberships remain outside the account aggregate.
- Changes create an audit event containing actor id, account id, action, changed fields, timestamp, and request correlation id.

### Consistency and validation

- Database unique constraint on normalized email.
- Database constraint limiting platform roles to `super_admin`, `platform_admin`, and `user`; a transactional service-level check enforces the at-least-one-active-super-admin invariant.
- Database constraint preventing unknown enum values.
- Optimistic concurrency for updates.
- Transactional update and audit-event write.
- Idempotent deactivation where repeated deactivation returns the current resource or `204` consistently.

### Events

Publish domain events only after the transaction is committed:

- `account.created`
- `account.updated`
- `account.activated`
- `account.deactivated`
- `account.reactivated`

Events must not include passwords or authentication secrets.

The deployment environment is the bootstrap credential source only. The PostgreSQL account record is the source of truth after creation, and standard account/session controls govern subsequent login and access.

## Error states

| Case | HTTP response |
|---|---|
| Invalid or incomplete input | `400` or `422` with field errors |
| Invalid login, pending/deactivated account, or expired session | `401` |
| Too many login attempts | `429` with retry guidance |
| Not authenticated | `401` |
| Authenticated user without the required platform capability | `403` |
| Account or World context unavailable | `404` |
| Duplicate email | `409` |
| Concurrent update conflict | `409` |
| Last active administrator protection | `409` |
| Service dependency failure | `503` with retry guidance |

## Acceptance-criteria mapping

- **Login:** super-admin, administrator, and normal-user accounts authenticate through the same credential flow and receive role-aware current-account responses.
- **Super-admin access:** a bootstrapped super-admin can authenticate through the common login endpoint and receives the same expiring, revocable token format, with explicit global World scope enforced by the backend.
- **World/workspace context:** all routes require valid authentication and optionally validate the active World header; memberships are never inferred by client input.
- **Create/view/update/remove:** the contract defines four lifecycle operations plus reactivation.
- **Persistent consistency:** account state is transactional and updates are exposed through the same account resource.
- **Membership and role access:** platform admin capability is required for administration; World membership and roles remain separate authorization data.
- **Empty, invalid, unavailable, error states:** frontend and API states are explicitly specified above.

## Implementation work items

### Frontend agent

1. Implement `/login`, shared authentication state, token refresh, and logout handling for all account types.
2. Route users after login according to server-returned platform role without granting UI-only privileges.
3. Add a platform-admin route guard and `/admin/accounts` navigation entry; present super-admin-only global controls distinctly and make global access visible to the operator.
4. Implement account list, filters, pagination, and loading/empty/error states.
5. Implement create-account and edit-account forms with field validation.
6. Implement account detail, deactivate, and reactivate flows.
7. Add accessible confirmation dialogs and draft-preserving error handling.
8. Add Playwright coverage for login, role denial, lifecycle success, validation, and server errors.

### Backend agent

1. Add account and credential data migrations and repository operations.
2. Implement fail-fast environment configuration and idempotent initial super-admin bootstrap using the Go backend and PostgreSQL access layer (`pgx`/`sqlc`), with schema changes managed by Goose.
3. Implement login, refresh, logout, and current-account authentication flows.
4. Implement account application commands and status invariants.
5. Implement platform-admin/super-admin authorization middleware and World-context validation.
6. Implement the five account lifecycle endpoints and `ETag`/version handling.
7. Add login throttling, session rotation, audit records, and domain events.
8. Add unit/integration tests for bootstrap, login, refresh, logout, uniqueness, authorization, super-admin global scope, last-admin protection, deactivation, and reactivation.

## Verification

- Login works for `super_admin`, `platform_admin`, and `user` accounts and rejects pending/deactivated accounts.
- Initial provisioning requires explicit environment credentials, persists only a password hash, and does not reset the credential on restart.
- Super-admin login returns a standard expiring, revocable token only in the HTTP response; no credential or token is emitted in logs.
- Super-admin permissions are enforced server-side and audited across World boundaries.
- Refresh rotation and logout/revocation are tested; deactivation invalidates active sessions.
- Backend tests cover every authorization status and lifecycle transition.
- Frontend tests cover login, the protected route, and all required empty/error states.
- API contract validation passes against the OpenAPI document.
- A deactivated account cannot authenticate or change World content.
- Account data remains consistently connected to authored content and membership records.
