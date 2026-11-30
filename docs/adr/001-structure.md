# ADR-001: Monorepo layout and documentation structure

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

CVOps has three deployable parts in three languages (Go API, React SPA, Python engine)
that share contracts (REST API, database schema, task payloads). A solo maintainer must
change them together and keep docs next to the code. How should the repository be laid out?

### Decision drivers

- One maintainer; cross-cutting changes must land in a single commit/PR
- Simplicity: no monorepo build orchestrator to learn or maintain
- Clear ownership of the database schema
- Docs versioned with the code

## Considered Options

| Option | Description |
|--------|-------------|
| A | Single repo, `apps/<name>` per deployable, native tooling per language, root `Makefile` |
| B | Single repo with a monorepo orchestrator (Nx / Turborepo / Bazel) |
| C | One repository per component |

## Decision Outcome

Chosen option: **A**, because it keeps atomic cross-component changes without adding a
build system; each app uses its ecosystem's standard tooling (`go`, `pnpm`, `uv`).

```
cvops/
├── apps/api/        Go module: cmd/cvops-api, internal/{auth,db,...}; SQL migrations in internal/db/migrations
├── apps/web/        React + Vite SPA (pnpm)
├── apps/engine/     Python package (uv): cvops_engine.{http,worker,render,translate}
├── deploy/          compose.yaml, .env.example, Caddyfile example
├── docs/            ARCHITECTURE.md, adr/, contracts/, roadmap/
└── Makefile         dev, test, lint, build, migrate targets
```

Rules:
- The database schema is owned by `apps/api/internal/db/migrations` (goose SQL files embedded in the API binary;
  `go:embed` cannot reach outside the Go module, so they live inside it). The API runs
  migrations at startup.
  The engine never migrates, it only reads/writes the tables documented in the contracts.
- Code is organized by feature (package per domain), not by technical layer; no file
  holds more than one concern, but no premature layering (no repository/service/handler
  triad unless a package grows into it).
- Docs: ADRs in MADR format, contracts design-first (updated before implementation),
  diagrams in Mermaid.

### Positive consequences

- One clone, one PR per feature across API, web and engine.
- No orchestrator: `make dev` starts compose + watchers.

### Negative consequences

- CI must path-filter jobs per app to stay fast (acceptable: simple `paths:` filters).

### Revisit trigger

Build times above ~5 minutes or a fourth deployable with shared code generation needs.

## Pros and Cons of the Options

### A — apps/ + Makefile

- Good, because zero extra tooling and native per-language workflows.
- Bad, because shared code generation (e.g. API types for web) needs explicit make targets.

### B — Orchestrator

- Good, because caching and dependency graph out of the box.
- Bad, because Go and Python support is second-class and it adds a tool to master.

### C — Polyrepo

- Good, because independent versioning.
- Bad, because every feature spans three repos and contract drift is likely.

## Links

- [ARCHITECTURE.md](../ARCHITECTURE.md)
- [ADR-002](002-stack.md)
