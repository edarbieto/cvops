# Risk Register — CVOps

> Identified risks, impact, likelihood, mitigations.
> Status: v1 (M0) — Last updated: 2026-11-30

## Register

| ID | Risk | Impact | Likelihood | Mitigation | Owner | Status |
|----|------|--------|------------|------------|-------|--------|
| R1 | **Scope creep** — versioning, translations, JDs, sharing and exports together are a large surface for a solo maintainer | High | High | Out-of-scope list in the plan is binding; any new feature goes to "Later" in ROADMAP.md first; each milestone ends with a usable build | Maintainer | Open |
| R2 | **Bus factor = 1** — one maintainer holds all context | Medium | High | ADRs for every key decision; contracts kept current in the same PR as code; `make dev` reproduces the full stack from a clean clone | Maintainer | Open |
| R3 | **Data loss on self-hosted instances** — operators skip backups; a bad migration corrupts versions | High | Medium | Additive-only migrations; backup guide with `pg_dump` cron + verified restore drill (M6); `GET /me/export` gives users their own copy; versions immutable | Maintainer | Open |
| R4 | **Untrusted CV content reaching the render pipeline** — Typst/rendercv reading local files or making network calls (photo paths/URLs, includes, user template overrides searched in the working directory, Typst packages downloaded at runtime), YAML bombs, oversized input | High | Medium | Engine never exposed; run rendercv from an empty working directory with no input file path; vendor all Typst packages and block registry access; reject local file references and limit photo to uploaded/inline data; Typst compiled with a sandboxed root and no network; 256 KB content limit and safe YAML loader; containers non-root with read-only FS; security pass in M6 | Maintainer | Open |
| R5 | **Typst version coupling** — typst.ts must match the Typst version and package rendercv targets; fonts/packages must load offline; compiler WASM is 10.8 MB gzipped | High | Low | Spike passed (ADR-004 Validation): typst.ts 0.7.0 compiles rendercv 2.8 offline with near-identical output. Pin rendercv, typst and typst.ts together; serve packages + fonts as versioned assets; CI fixture compiles in both; fallback = server SVG render | Maintainer | Mitigated |
| R6 | **Upstream rendercv schema changes** break stored CVs or the translatable-leaf map | Medium | Medium | Pin exact rendercv version; record `engine_version` per CV version; upgrade only with fixture suite (validation, leaf map, rendering); release notes call out required migrations of content | Maintainer | Open |
| R7 | **Translation quality and markup breakage** — Markdown/links mangled, wrong terminology | Medium | Medium | Markdown↔XML tag protection; protected spans for URLs/code; translation memory preserves manual fixes; `needs_review` highlights; provider swap via ADR-008 | Maintainer | Open |
| R8 | **Shared provider quota exhaustion** — one user burns the instance's DeepL free tier | Medium | Medium | Translation memory (only changed text is sent); per-user monthly character quota; clear `TRANSLATION_QUOTA_EXCEEDED` error; `TRANSLATION_PROVIDER=none` fallback | Maintainer | Open |
| R9 | **Capacity on 4 cores / 6 GB** — concurrent exports (Typst compile, PNG) starve previews or exhaust memory | Medium | Low | Preview never compiles server-side (ADR-004); separate `engine-http` and `engine-worker`; bounded `WORKER_CONCURRENCY`; artifact cache by content hash; k6 load test in M6 | Maintainer | Open |
| R10 | **Auth misconfiguration by operators** — OAuth app setup is error-prone; open signup on a public instance invites abuse | Medium | Medium | Step-by-step provider registration guide; startup validation of auth env vars with explicit errors; default `SIGNUP_MODE=allowlist` in `.env.example`; rate limits | Maintainer | Open |
| R11 | **Public share link leakage** — CVs contain personal data (phone, email, address) | High | Low | 128-bit random tokens; links disabled/revoked instantly; `noindex` headers on public pages; no enumeration (404 for unknown and disabled) | Maintainer | Open |
| R12 | **License compliance** — missing notices for MIT dependencies and bundled fonts; AGPL §13 source offer | Medium | Low | `THIRD_PARTY_LICENSES.md` from W1, updated with each new dependency/font; footer "Source code" link; license check in CI | Maintainer | Open |

Status values: Open / Mitigated / Closed / Accepted.

## Risks by phase

### M1 — Foundation
- **Critical:** R5, R10
- **Action:** run the typst.ts spike before writing editor code; validate auth configuration at startup.

### M2 — Editor & preview
- **Critical:** R4, R5
- **Action:** enforce content limits and file-reference rejection in the engine from the first endpoint; keep the fixture-compile CI check green.

### M3 — Versioning
- **Critical:** R3, R6
- **Action:** immutable versions with `engine_version`; migration tests against seeded data.

### M4 — Exports, import & applications
- **Critical:** R4, R9
- **Action:** sandbox the worker's Typst compilation; bound concurrency; treat imported YAML as untrusted.

### M5 — Locales & sharing
- **Critical:** R7, R8, R11
- **Action:** markup-protection tests per provider; quotas on by default; review share-link privacy headers.

### M6 — Self-host & launch
- **Critical:** R1, R3, R10, R12
- **Action:** freeze scope; restore drill; operator-guide dry run on a clean VPS; license audit.
