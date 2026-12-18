
# Rossete — Technical Architecture

## 1. Overview

Rossete will use a self-hosted, modular architecture built around a shared information system. Cards, documents, and relationships form the foundation, while specialized tools operate on the same underlying data.

The system is designed to remain manageable for a single developer while supporting collaboration, offline editing, and future extensibility.

## 2. Technology Stack

| Layer                   | Technology                      |
| ----------------------- | ------------------------------- |
| Frontend                | Svelte 5, SvelteKit, TypeScript |
| Styling                 | Tailwind CSS, shadcn-svelte     |
| Server State            | TanStack Query                  |
| Local Persistence       | IndexedDB, Dexie                |
| Backend                 | Go, Chi                         |
| Database Access         | pgx, sqlc                       |
| Database                | PostgreSQL                      |
| Migrations              | Goose                           |
| Rich Text Editor        | Tiptap                          |
| Real-time Collaboration | Yjs, Hocuspocus                 |
| Infinite Canvas         | tldraw                          |
| Graph Visualization     | Svelte Flow                     |
| Maps                    | Konva.js                        |
| Charts                  | Apache ECharts                  |
| Deployment              | Docker Compose, Caddy           |

## 3. Architecture

### Frontend

A persistent SvelteKit workspace shell will host independent tabs and specialized tools. Client-side navigation, cached server state, and lazy-loaded tools will keep navigation responsive.

IndexedDB will provide local persistence and support offline workflows.

### Backend

A Go modular monolith will expose APIs and handle authentication, permissions, business logic, collaboration coordination, media management, publishing, and AI integration.

Modules will share one PostgreSQL database rather than being deployed as separate microservices.

### Data Layer

PostgreSQL will be the primary source of truth.

- Relational tables for Cards, relationships, users, permissions, and documents.
- JSONB for custom properties and flexible content blocks.
- Full-text search for keyword-based discovery.
- pgvector for semantic search when needed.

### Collaboration

Yjs and Hocuspocus will handle real-time collaborative editing and presence.

Yjs will primarily manage collaborative document content. Cards, relationships, and other structured data will use regular API operations with optimistic updates.

### Infrastructure

All core infrastructure will be self-hosted.

- Docker Compose for service orchestration.
- Caddy for reverse proxy and HTTPS.
- PostgreSQL for persistent data.
- Local filesystem storage initially, with an S3-compatible storage service as a future option.
- A dedicated WebSocket collaboration service.

## 4. Architectural Principles

1. **Single source of truth:** All tools operate on shared world data.
2. **Modular monolith:** Keep backend development and deployment simple.
3. **Local-first:** Support local persistence and offline editing.
4. **Selective real-time sync:** Use collaboration technology where it provides real value.
5. **Infrastructure ownership:** Avoid dependence on third-party backend platforms.
6. **Extensibility:** Keep domain modules independent enough to support future APIs and integrations.
