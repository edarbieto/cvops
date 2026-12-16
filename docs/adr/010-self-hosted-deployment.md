# ADR-010: Self-hosted deployment with docker compose

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

CVOps is distributed for operators to run on their own VPS (reference box: 4 cores, 6 GB
RAM, ~1000 users). Deployment must be one command, with as few containers and external
services as possible. How is it packaged, where are files stored, and who terminates TLS?

### Decision drivers

- One-command install and upgrade
- Minimal container count and memory footprint
- Works behind whatever reverse proxy the operator already has

## Considered Options

| Option | Description |
|--------|-------------|
| A | docker compose with 4 services; SPA embedded in the Go binary; local volume for artifacts; TLS by operator's reverse proxy (Caddy example provided) |
| B | Separate web container (nginx) + bundled Caddy + MinIO for artifacts |
| C | Kubernetes / Helm chart |

## Decision Outcome

Chosen option: **A**.

| Service | Image | Notes |
|---------|-------|-------|
| `api` | `cvops-api` (Go binary + embedded SPA + preview assets) | Only published port (8080) |
| `engine-http` | `cvops-engine` (`cvops-engine http`) | Internal only |
| `engine-worker` | `cvops-engine` (`cvops-engine worker`) | Internal only; `WORKER_CONCURRENCY` (default 2) |
| `postgres` | `postgres` (pinned major) | Named volume |

- Artifacts: named volume mounted in `api` (read) and `engine-worker` (write),
  content-addressed paths, TTL cleanup (`ARTIFACT_TTL`, Go duration, default `168h`);
  they are caches and can be regenerated. Both services read the mount point from
  `ARTIFACTS_DIR` (default `/data/artifacts`).
- Configuration exclusively via environment (`deploy/.env.example`): `PUBLIC_URL`,
  `DATABASE_URL`, `GOOGLE_CLIENT_ID/SECRET`, `GITHUB_CLIENT_ID/SECRET`,
  `SIGNUP_MODE`, `SIGNUP_ALLOWLIST`, `TRANSLATION_PROVIDER`, `TRANSLATION_API_URL/KEY`, `TRANSLATION_MODEL`,
  `ARTIFACTS_DIR`, `ARTIFACT_TTL`, `WORKER_CONCURRENCY`, `SOURCE_URL`,
  `TRUSTED_PROXIES` (the reverse proxy's address, so per-IP limits on public share links
  see visitors instead of the proxy).
- Migrations run automatically on `api` start (goose, advisory-locked).
- Images published to GHCR with semver tags; upgrade = bump tag + `docker compose up -d`.
- Backups: documented `pg_dump` cron example; artifacts excluded. Operator guide:
  [OPERATING.md](../OPERATING.md).
- Containers run as non-root with read-only root filesystems where possible.
- `engine-http` and `engine-worker` sit only on an `internal: true` network with
  `postgres` and `api`; no route to the internet ([ADR-011](011-sandboxed-typst-compilation.md)).

### Positive consequences

- Four containers, one exposed port, one stateful volume that matters.
- No TLS/certificate logic inside CVOps.

### Negative consequences

- Single-node only (acceptable at target scale).
- Operators without a reverse proxy must add one (Caddy example covers it in ~5 lines).

### Revisit trigger

Operators needing horizontal scaling or more than one API replica (would require moving
SSE fan-out and rate limiting out of process).

## Pros and Cons of the Options

### A — Lean compose

- Good, because smallest footprint and simplest docs.
- Bad, because API restarts also restart the static file server (irrelevant in practice).

### B — Extra web/proxy/storage containers

- Good, because conventional separation.
- Bad, because three more services for no user-visible gain.

### C — Kubernetes

- Good, because scalable.
- Bad, because far beyond a single-VPS audience.

## Links

- [ADR-003](003-postgres-task-queue.md), [ADR-009](009-license.md), [ADR-011](011-sandboxed-typst-compilation.md)
