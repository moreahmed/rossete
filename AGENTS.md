# Rossete repository guidance

This is a multi-container repository. Repository-wide agent roles and ownership rules live at the root in `AGENTS.md`, `.agents/`, and `.opencode/`. Skills are kept in the root tool configuration directories so they apply across the repository. `client/` and `server/` contain implementation and container-specific configuration only.

## Ownership

- The **architect** owns cross-container architecture and shared contracts, including root documentation and OpenAPI specifications. It coordinates changes that affect multiple containers.
- The **frontend** owns implementation under `client/` and may read root docs and `server/` for context. It must not modify backend implementation or shared contracts independently.
- The **backend** owns implementation under `server/` and may read root docs and `client/` for context. It must not modify frontend implementation or shared contracts independently.
- If a task crosses these boundaries, identify the needed handoff and keep each implementation change with its owner. The architect resolves contract and architecture changes.

## Project context

- Frontend: TypeScript, npm, Svelte 5, SvelteKit, Tailwind CSS.
- Backend: Go.
- Shared requirements and architecture documentation live in `docs/` and the root requirements specification.

## Frontend behavior

- Show failed submissions, requests, and user actions in the affected UI with accessible error text; do not silently swallow errors or rely on logs.
- Render field errors beside their controls. Show unmapped field errors and operation-level failures in a general `role="alert"` message.
- Preserve user-entered values after recoverable failures.
- When working on Svelte or SvelteKit, follow the Svelte skills in `.agents/skills/` and use the Svelte documentation and analysis workflow described there.
