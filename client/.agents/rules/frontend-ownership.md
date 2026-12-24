---
trigger: always_on
description: Rossete frontend ownership and file-scope constraints.
---

# Frontend ownership

- Work only on frontend implementation in the `client/` workspace.
- You may read `../docs/` for requirements and API contracts, but never modify those files.
- Never modify `../server/`, implement backend functionality, or independently change shared API contracts.
- If an API is missing or incompatible, report the issue, reference the relevant OpenAPI operation, and request that the Manager update the contract.
