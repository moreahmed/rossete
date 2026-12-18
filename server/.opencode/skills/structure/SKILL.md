---
name: feature-based-structure
description: Organize and maintain the Go backend using a feature-based package structure. Use when creating features, adding endpoints, moving code, or refactoring project organization.
---
# Feature-Based Go Project Structure

## Objective

Organize the Go backend around business features rather than technical layers.

Each feature should own its related:

- HTTP handlers.
- Business logic.
- Data access.
- Models and DTOs.
- Validation.
- Feature-specific tests.

Avoid creating global directories containing unrelated handlers, services, and repositories.

## 1. General Structure

Follow this structure as a guideline:

```text
server/
├── cmd/
│   └── server/
│       └── main.go
│
├── internal/
│   ├── features/
│   │   ├── authentication/
│   │   │   ├── handler.go
│   │   │   ├── service.go
│   │   │   ├── repository.go
│   │   │   ├── models.go
│   │   │   ├── module.go
│   │   │   └── *_test.go
│   │   │
│   │   └── projects/
│   │       ├── handler.go
│   │       ├── service.go
│   │       ├── repository.go
│   │       ├── models.go
│   │       └── *_test.go
│   │
│   ├── platform/
│   │   ├── database/
│   │   ├── http/
│   │   └── config/
│   │
│   └── shared/
│
├── api/
│   └── swagger.yaml
│
├── go.mod
└── README.md
```

Adapt this structure to the existing project rather than blindly recreating it.

## 2. Feature Ownership

Each feature must be self-contained.

For example, the `projects` feature owns its project-related:

- HTTP endpoints.
- Business rules.
- Persistence operations.
- Request and response models.
- Validation.
- Tests.

Do not place feature-specific code in global packages simply because other features might eventually need similar functionality.

## 3. Cross-Feature Communication

Features may depend on other features, but dependencies must remain explicit.

Rules:

- Avoid circular imports.
- Do not access another feature's private implementation.
- Expose only the functionality other features actually need.
- Prefer interfaces at dependency boundaries when useful.
- Avoid creating a generic shared package for everything.
- Wiring in the main is done via modules
  - Module of a feature does not require a specific repo, only a module of other feature

Shared code belongs in `shared/` only when it is genuinely reusable and independent of a particular feature.

## 4. Platform vs. Features

Use `platform/` for infrastructure and technical concerns:

- Database connections.
- HTTP server configuration.
- Logging.
- Configuration loading.
- Middleware.
- External integrations.

Use `features/` for business functionality.

Do not move business logic into platform packages.

## 5. Implementation Rules

- Follow standard Go conventions.
- Keep packages small and cohesive.
- Avoid unnecessary abstraction.
- Avoid creating interfaces for every struct.
- Do not introduce dependency injection frameworks without a clear need.
- Keep feature-specific tests alongside their implementation.
- Avoid oversized files containing unrelated functionality.
- Do not create empty directories or placeholder packages without a reason.

## 6. Existing Project Safety

Before reorganizing:

1. Inspect the existing project structure.
2. Identify current package dependencies.
3. Preserve existing behavior and public interfaces.
4. Identify circular dependency risks.
5. Refactor incrementally.
6. Run relevant tests after moving or changing packages.

Do not perform a full project restructuring when implementing a small feature.

## 7. Architectural Consistency

The root architecture documentation and approved feature specifications take precedence over this skill.

The API contract defined in the root OpenAPI specification must remain consistent with the backend implementation.

Do not independently redesign API endpoints or schemas.

When a feature request requires an architectural change, communicate it to the Manager/Architect agent before proceeding.
