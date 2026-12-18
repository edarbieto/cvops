# Architecture — CVOps

> Status: v2 — Last updated: 2026-12-18

CVOps is a self-hosted CV editor built on the open-source
[rendercv](https://github.com/rendercv/rendercv) engine (MIT). It adds database-backed
version history with diffs, translations of saved versions (machine or by hand),
job-application tracking and public share links.

## C4 Level 1 — System Context

```mermaid
flowchart LR
  user([CV owner]) -->|edits, versions, exports| cvops[CVOps instance]
  viewer([Public viewer]) -->|opens share link| cvops
  admin([Instance operator]) -->|docker compose, .env| cvops
  cvops -->|OIDC / OAuth2 login| idp[Google / GitHub]
  cvops -->|translate, import, tailor| tr[Inference server<br/>OpenAI-compatible LLM, run outside cvops]
```

## C4 Level 2 — Containers

```mermaid
flowchart LR
  subgraph browser[Browser]
    spa[Web SPA<br/>React + Vite<br/>CodeMirror · typst.ts WASM]
  end

  subgraph instance[CVOps instance · docker compose]
    api[api · Go<br/>auth, sessions, REST, SSE,<br/>preview proxy, serves SPA]
    eh[engine-http · Python/FastAPI<br/>YAML → Typst, validate, schema]
    ew[engine-worker · Python<br/>export, translate, import, tailor tasks]
    db[(PostgreSQL<br/>data · sessions · task queue)]
    fs[(artifacts volume)]
  end

  spa -->|HTTPS /api/v1| api
  api -->|internal HTTP| eh
  api --> db
  api -->|read artifacts| fs
  ew -->|claim tasks SKIP LOCKED<br/>LISTEN/NOTIFY| db
  ew -->|write artifacts| fs
  ew -->|HTTP| tr[Inference server]
  api -->|OIDC / OAuth2| idp[Google / GitHub]
```

| Container | Responsibility | Exposed |
|-----------|----------------|---------|
| `api` (Go) | Single public entry point. OIDC login, cookie sessions, REST API, SSE task updates, proxy to engine for preview/validation, serves the embedded SPA build | Yes (behind operator's reverse proxy / TLS) |
| `engine-http` (Python) | Stateless: YAML → Typst source, YAML validation, JSON schema | No (internal network only) |
| `engine-worker` (Python) | Claims tasks from Postgres: exports (PDF, PNG, Typst, Markdown, HTML), translations, and AI import and tailoring | No (outbound only, for the inference server; ADR-011 amendment) |
| `postgres` | All persistent state, sessions and the task queue | No |
| artifacts volume | Exported files, content-addressed, TTL cleanup | No (served through `api`) |

`engine-http` and `engine-worker` share one image and codebase with two entrypoints,
so slow exports never delay previews.

## Key flows

### Live preview

```mermaid
sequenceDiagram
  participant W as Web SPA
  participant A as api (Go)
  participant E as engine-http
  participant D as PostgreSQL
  W->>W: edit (debounce 400 ms)
  par draft save
    W->>A: PUT /cvs/{id}/draft
    A->>D: upsert cv_drafts
  and preview
    W->>A: POST /render/typst {content}
    A->>A: auth + rate limit
    A->>E: POST /internal/render/typst
    E-->>A: {typst, diagnostics}
    A-->>W: {typst, diagnostics}
    W->>W: typst.ts compile → SVG pages
  end
```

### Save version, then translate it on request

```mermaid
sequenceDiagram
  participant W as Web SPA
  participant A as api
  participant D as PostgreSQL
  participant K as engine-worker
  participant T as Inference server
  W->>A: POST /cvs/{id}/versions {message}
  A->>D: tx: insert cv_version N + base content
  A-->>W: 201 version N
  W->>A: POST /cvs/{id}/versions/N/translations {locale, method: machine}
  A->>D: tx: content(locale, status=pending) + translate task; NOTIFY
  A-->>W: 202 {translation, task}
  K->>D: claim translate task (SKIP LOCKED)
  K->>T: translatable text of the base content (batched)
  K->>D: write content(locale), status=done; NOTIFY
  A-->>W: SSE task.completed
  W->>A: PUT /cvs/{id}/versions/N/translations/{locale} {content, if_revision}
```

See [ADR-007](adr/007-translations-of-saved-versions.md) for the translation model.

### Export

```mermaid
sequenceDiagram
  participant W as Web SPA
  participant A as api
  participant D as PostgreSQL
  participant K as engine-worker
  participant F as artifacts volume
  W->>A: POST /exports {cv, version|draft, locale, format}
  A->>D: artifact cached for (content hash, format)?
  alt cached
    A-->>W: 200 {artifact url}
  else not cached
    A->>D: insert task(export); NOTIFY
    A-->>W: 202 {task_id}
    W->>A: GET /tasks/{id}/events (SSE)
    K->>D: claim task
    K->>F: rendercv render → file
    K->>D: insert artifact, task done; NOTIFY
    A-->>W: event: task.completed {download url}
  end
```

## Monorepo layout

See [ADR-001](adr/001-structure.md).

```
cvops/
├── apps/
│   ├── api/        Go module (cmd/, internal/; migrations in internal/db/migrations)
│   ├── web/        React + Vite SPA
│   └── engine/     Python package (http + worker entrypoints)
├── deploy/         compose.yaml + .env.example (production), compose.dev.yaml + .env.dev.example, Caddyfile.example
├── docs/           architecture, ADRs, contracts, roadmap
├── Makefile
├── LICENSE         AGPL-3.0
└── THIRD_PARTY_LICENSES.md
```

## Cross-cutting concerns

- **Security:** engine is never exposed: `engine-http` sits on an internal-only network and
  `engine-worker` only has outbound access, for the inference server; Typst
  compilation runs in a resource-limited child process with an empty root, no secrets
  in its environment and no network use ([ADR-011](adr/011-sandboxed-typst-compilation.md));
  CV content cannot reference local file paths. Session cookies are `HttpOnly`, `Secure`, `SameSite=Lax`;
  unsafe methods require an `Origin` check.
- **Rate limiting:** in-memory token bucket per user in `api` (single instance) for
  preview, exports and translations.
- **Upstream pinning:** the engine pins an exact rendercv version; each CV version records
  the engine version it was created with ([ADR-006](adr/006-versioning-drafts-and-snapshots.md)).
- **Observability:** structured JSON logs in all containers, `/healthz` endpoints,
  task table doubles as an audit log of exports/translations.
- **Backups:** `pg_dump` + artifacts volume are the full state; artifacts are reproducible
  caches, so only the database is critical.

## Decisions

| ADR | Decision |
|-----|----------|
| [001](adr/001-structure.md) | Monorepo layout and documentation structure |
| [002](adr/002-stack.md) | Go API + React SPA + Python engine + PostgreSQL |
| [003](adr/003-postgres-task-queue.md) | PostgreSQL as the task queue |
| [004](adr/004-live-preview-hybrid-rendering.md) | Hybrid live preview: server Typst generation, browser WASM compilation |
| [005](adr/005-authentication.md) | Direct OIDC/OAuth2 with Google and GitHub, Postgres sessions |
| [006](adr/006-versioning-drafts-and-snapshots.md) | Full-snapshot versions, drafts and client-side diff |
| [007](adr/007-translations-of-saved-versions.md) | Translations of saved versions |
| [008](adr/008-translation-providers.md) | Pluggable translation providers, external OpenAI-compatible LLM first |
| [009](adr/009-license.md) | AGPL-3.0 license |
| [010](adr/010-self-hosted-deployment.md) | docker compose self-hosting, SPA embedded in API, local artifact storage |
| [011](adr/011-sandboxed-typst-compilation.md) | Typst compiled in a resource-limited child process, engine on an internal network |
| [012](adr/012-web-app-i18n.md) | Interface language of the web app (i18n) |
| [013](adr/013-installable-web-app.md) | Installable web app, online only |
| [014](adr/014-hosted-model-for-ai-assistance.md) | Hosted model for AI assistance: DeepSeek V4.1 Flash through OpenRouter, zero data retention |
