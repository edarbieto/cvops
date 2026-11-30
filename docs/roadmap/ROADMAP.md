# Roadmap — CVOps MVP

> Milestones toward a self-hostable MVP used daily by the maintainer and a public launch.
> Weeks are nominal sprint units; the pace may compress.
> Status: v1 (M0) — Last updated: 2026-11-30

## Now / Next / Later

| Now | Next | Later |
|-----|------|-------|
| Monorepo skeleton, auth, preview spike (typst.ts + rendercv package) | Editor, drafts, versions + diff, exports | Translations, share links, self-host hardening, launch |

| Later (post-MVP) |
|------------------|
| Microsoft login · LibreTranslate and LLM providers · application status timeline · cover-letter field per JD · S3-compatible storage option |

## Milestone overview

| Milestone | Focus | Key deliverable |
|-----------|-------|-----------------|
| **M0** | Planning | Architecture, ADRs, contracts, roadmap, risks (this set) |
| **M1** | Foundation | Login with Google/GitHub on `docker compose up`; preview spike proves typst.ts compiles engine output |
| **M2** | Editor & preview | Form + YAML editor with live preview and autosaved drafts |
| **M3** | Versioning | Save version, history list, git-style diff, restore |
| **M4** | Exports, import & applications | Async export in 5 formats with SSE; YAML import; job descriptions linked to versions |
| **M5** | Locales & sharing | Parallel locales with DeepL + translation memory; public share links |
| **M6** | Self-host & launch | Published images, operator guide, load test, backups, launch post |

---

## M1 — Foundation (Week 1)

### W1: Skeleton, auth and the riskiest spike
- [ ] Review and freeze `docs/contracts/api.md` and `docs/contracts/db-schema.md` (v1)
- [ ] Monorepo layout per ADR-001: `apps/api`, `apps/web`, `apps/engine`, `db/migrations`, `deploy/`, `Makefile`
- [ ] `LICENSE` (AGPL-3.0), `THIRD_PARTY_LICENSES.md` (rendercv MIT notice), README stub
- [ ] Spike: engine renders a sample CV to Typst; typst.ts compiles it to SVG in a bare page with locally served package + fonts (pin compiler versions; record result in ADR-004)
- [ ] compose with `api`, `engine-http`, `engine-worker`, `postgres`; `make dev` hot reload for all three apps
- [ ] goose migrations: `users`, `identities`, `sessions`
- [ ] Google OIDC + GitHub OAuth2 login, sessions, `SIGNUP_MODE`; `GET /me`, logout
- [ ] CI: lint + test per app with path filters; fixture-compile check from the spike

## M2 — Editor & preview (Week 2)

### W2: Edit and see it live
- [ ] Migrations: `cvs`, `cv_locales`, `cv_drafts`; CV CRUD endpoints
- [ ] Engine `/internal/render/typst` + `/internal/validate` with diagnostics mapped to YAML paths
- [ ] API proxy `POST /render/typst` with per-user rate limit and stale-sequence handling
- [ ] YAML editor (CodeMirror) with inline diagnostics
- [ ] Form view generated for core sections from the JSON schema, editing via the `yaml` document API (comments preserved)
- [ ] Preview pane: debounce 400 ms, typst.ts compile, page swap without flicker
- [ ] Draft autosave with `409 DRAFT_CONFLICT` handling

## M3 — Versioning (Week 3)

### W3: Git-like history
- [ ] Migrations: `cv_versions`, `cv_version_contents`
- [ ] `POST /versions` (commit draft with message), list, get content, restore
- [ ] "Unsaved changes since vN" indicator from draft vs base
- [ ] Diff view (`@codemirror/merge`): version↔version and draft↔base, unified and side-by-side
- [ ] Record `engine_version` on each version; test fixture for an upstream schema bump

## M4 — Exports, import & applications (Week 4)

### W4a: Async export
- [ ] Migrations: `tasks`, `artifacts`
- [ ] Task queue per ADR-003: enqueue + NOTIFY, worker claim with SKIP LOCKED, retries, reaper; tests for concurrent claims
- [ ] Worker export for pdf, png (zip), typst, markdown, html; content-addressed cache
- [ ] SSE `GET /tasks/events` with single LISTEN fan-out; export button UX ("processing…" → download)
- [ ] Artifact TTL cleanup job

### W4b: Import and job descriptions
- [ ] `POST /cvs/import` with validation report
- [ ] Migration `job_descriptions`; CRUD + status; link to version + locale
- [ ] Applications list view; "which version did I send?" from the JD page

## M5 — Locales & sharing (Week 5)

### W5a: Parallel locales
- [ ] Migration `translation_memory`
- [ ] Engine: translatable-leaf map from rendercv schema + structural-invariant validator (fixtures)
- [ ] `TranslationProvider` interface + DeepL adapter with Markdown↔XML tag protection
- [ ] Translate task: memory lookup, batched misses, `leaf_origins`, `needs_review`, rendercv locale settings
- [ ] Secondary-locale save updates memory as `manual`; structure locked in editor
- [ ] UI: locale switcher, translation status, needs-review highlights + mark reviewed
- [ ] Per-user monthly translation quota

### W5b: Public share links
- [ ] Migration `share_links`; CRUD endpoints
- [ ] Public viewer page (typst.ts) + pre-generated PDF download
- [ ] Per-IP rate limit; disabled/unknown tokens indistinguishable (404)

## M6 — Self-host & launch (Week 6)

### W6: Ship it
- [ ] Multi-arch images on GHCR, semver tags, release workflow
- [ ] `deploy/compose.yaml` + `.env.example` + Caddy example; operator guide incl. OAuth app registration for Google and GitHub
- [ ] Backup/restore guide (`pg_dump` cron) verified by a restore drill
- [ ] Load test (k6): 1000 simulated users on 4 cores / 6 GB; preview p95 < 300 ms; tune `WORKER_CONCURRENCY`
- [ ] Security pass: engine isolation, Typst file/network access, cookie flags, rate limits, dependency audit
- [ ] `GET /me/export` and `DELETE /me`
- [ ] Maintainer's real CV (EN + ES) fully migrated; at least one application tracked
- [ ] Public repo, screenshots/GIF, launch post
