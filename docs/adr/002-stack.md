# ADR-002: Technology stack

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

CVOps renders CVs with rendercv, a Python 3.12+ library (YAML → pydantic model → Jinja2 →
Typst → PDF/PNG). Around it we need an authenticated web API, a highly interactive editor
(form + YAML + diff + live preview) and background processing. Target: ~1000 users on a
single 4-core / 6 GB server, run by self-hosters. Which stack?

### Decision drivers

- rendercv is Python: rendering must run in Python
- Small footprint and low ops burden for self-hosters
- Editor is an app, not a content site: rich client state
- Maintainer preference for Go on the backend

## Considered Options

| Option | Description |
|--------|-------------|
| A | Go API + React/Vite SPA + Python engine (HTTP + worker) + PostgreSQL |
| B | Python-only: FastAPI serving API, rendering and workers + SPA |
| C | Go API + Astro + RabbitMQ + S3 + Keycloak |

## Decision Outcome

Chosen option: **A**.

| Layer | Choice |
|-------|--------|
| Web | React, Vite, TypeScript, TanStack Query + Router, CodeMirror 6 (`@codemirror/lang-yaml`, `@codemirror/merge`), `yaml` (comment-preserving document API), typst.ts (WASM) |
| API | Go (stdlib `net/http` routing), pgx, sqlc, goose, `coreos/go-oidc` + `x/oauth2`, SSE |
| Engine | Python 3.12+, `rendercv[full]` (pinned), FastAPI + uvicorn, psycopg 3, uv |
| Data | PostgreSQL (data, sessions, task queue) |
| Files | Local volume |

Go owns everything user-facing (auth, data, permissions, realtime); Python is confined to
what only Python can do (rendering, schema validation) plus translation tasks that sit
next to it in the worker.

### Positive consequences

- Go gives a small static binary, cheap concurrency for SSE and proxying.
- SPA fits the editor; Vite keeps the toolchain light. Built SPA is embedded in the Go binary.
- The engine stays a thin, replaceable adapter around rendercv.

### Negative consequences

- Three languages to maintain (accepted: each is confined to a clear boundary).
- Task payloads and DB access are shared between Go and Python; mitigated by the
  documented contracts and sqlc for Go / plain SQL for Python.

### Revisit trigger

If the engine grows beyond rendering/translation (e.g. business logic creeping in), or the
Go↔Python contract churns weekly, reconsider option B.

## Pros and Cons of the Options

### A — Go + React + Python engine + PostgreSQL

- Good, because each language does what it is best at; minimal infrastructure.
- Bad, because of polyglot context switching.

### B — Python only

- Good, because one language and direct rendercv access.
- Bad, because it drops the preferred Go backend.

### C — Heavyweight

- Good, because each concern gets a dedicated product.
- Bad, because +3 services to operate for a workload a single Postgres handles; Astro's
  island model adds little for a single-page editor.

## Links

- [ADR-003](003-postgres-task-queue.md), [ADR-004](004-live-preview-hybrid-rendering.md), [ADR-010](010-self-hosted-deployment.md)
