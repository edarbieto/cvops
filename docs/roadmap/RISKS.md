# Risk Register — CVOps

> Identified risks, impact, likelihood, mitigations.
> Status: v7 — Last updated: 2026-12-18 (versions can be deleted; license compliance done; milestones as in ROADMAP.md v10)

## Register

| ID | Risk | Impact | Likelihood | Mitigation | Owner | Status |
|----|------|--------|------------|------------|-------|--------|
| R1 | **Scope creep** — versioning, translations, JDs, sharing and exports together are a large surface for a solo maintainer | High | High | Out-of-scope list in the plan is binding; any new feature goes to "Later" in ROADMAP.md first; each milestone ends with a demo on a running instance. So far: M2 UI design pass moved to Later instead of extending the milestone, then planned as its own milestone (M4.0) with i18n after it (M4.1), both ahead of launch (M4.3); the redesign kept existing screens and flows, small editor conveniences (YAML format and wrap, auto-growing textareas) landed with it | Maintainer | Open |
| R2 | **Bus factor = 1** — one maintainer holds all context | Medium | High | ADRs for every key decision; contracts kept current in the same commit as code; `make dev` reproduces the full stack from a clean clone (done in M1) | Maintainer | Open |
| R3 | **Data loss on self-hosted instances** — operators skip backups; a bad migration corrupts versions | High | Medium | Additive-only migrations (constraints may be relaxed, nothing dropped); versions immutable (done in M2), deletable only one at a time after the user confirms the applications and share links that use it (2026-12-17); `GET /me/export` (done in M4.3: every CV, version and translation as YAML); backup guide with `pg_dump` cron + verified restore drill (M4.3) | Maintainer | Open |
| R4 | **Untrusted CV content reaching the render pipeline** — Typst/rendercv reading local files or making network calls (photo paths/URLs, includes, user template overrides searched in the working directory, Typst packages downloaded at runtime), YAML bombs, oversized input | High | Medium | Done: engine never exposed; vendored Typst packages, no registry access at runtime (M1); rendercv runs from an empty working dir with no input path, photos rejected, 256 KB limit, engine runs as non-root (M2); worker compiles Typst in a child process with CPU/memory/time limits, no secrets, empty root, engine on an internal-only network (M3, ADR-011); since M4.3 `engine-worker` has outbound access for the translation provider (ADR-011 amendment), so the child's remaining network defenses are dead proxies and vendored packages. Imported YAML goes through the same validation, with nesting deeper than 64 levels refused before parsing and alias bombs, Python tags and theme paths covered by tests (M3). The share-link viewer serves pre-rendered output instead of compiling another user's Typst (M3). Pending: read-only container filesystems in the security pass (M4.3) | Maintainer | Open |
| R5 | **Typst version coupling** — typst.ts must match the Typst version and package rendercv targets; fonts/packages must load offline; compiler WASM is 10.8 MB gzipped | High | Low | Spike passed (ADR-004 Validation): typst.ts 0.7.0 compiles rendercv 2.8 offline with near-identical output; browser timings recorded in M2. Pin rendercv, typst and typst.ts together; serve packages + fonts as versioned assets, cached per engine version; fallback = server SVG render | Maintainer | Mitigated |
| R6 | **Upstream rendercv schema changes** break stored CVs or the translatable-leaf map | Medium | Medium | Pinned rendercv version; `engine_version` recorded per CV version (done in M2); upgrade only with fixture suite (validation, leaf map covered by `test_locales.py` since M4.3, rendering); release notes call out required content migrations | Maintainer | Open |
| R7 | **Translation quality and markup breakage** — Markdown/links mangled, wrong terminology | Medium | Medium | Done in M4.3: translation only on request and on saved versions, the result is freely editable and saved explicitly (ADR-007); Markdown↔XML tag protection with URLs and code never sent, a text whose tags come back broken (or with Markdown the model added) is retried once, then keeps its source and is counted in the task result; LLM prompt that keeps proper nouns and technologies, JSON-schema output, a model of ~7B or more recommended after a trial (ADR-008); provider interface (ADR-008). Pending (M4.3): show untranslated counts and failures in the UI | Maintainer | Open |
| R8 | **Shared provider quota exhaustion** — one user monopolises the instance's shared inference server or hosted-API quota | Medium | Medium | Done in M4.3: translation only when the user asks (never on save), each distinct text sent once; per-user monthly AI quota in model tokens shared by every AI operation, `AI_MONTHLY_TOKENS_PER_USER` (default 200 000, counted from finished AI tasks, ADR-014); `AI_QUOTA_EXCEEDED` error; `TRANSLATION_PROVIDER=none` default | Maintainer | Open |
| R9 | **Capacity on 4 cores / 6 GB** — concurrent exports (Typst compile, PNG) starve previews or exhaust memory | Medium | Low | Preview never compiles server-side (done in M2, ADR-004); per-user preview rate limit (M2); separate `engine-http` and `engine-worker` with bounded `WORKER_CONCURRENCY` (done in M3); per-export 30 s / 1 GiB compile budget (done in M3, ADR-011); worker memory limit ≥ `WORKER_CONCURRENCY` × 1 GiB in the production compose (M4.3); artifact cache by content hash (M3); k6 load check (M4.3) | Maintainer | Open |
| R10 | **Auth misconfiguration by operators** — OAuth app setup is error-prone; open signup on a public instance invites abuse | Medium | Medium | Done in M1: startup validation of auth env vars with explicit errors; `SIGNUP_MODE` defaults to `allowlist`. Pending (M4.3): step-by-step provider registration guide, `.env.example`, Google sign-in verified over HTTPS, rate limits in the security pass | Maintainer | Open |
| R11 | **Public share link leakage** — CVs contain personal data (phone, email, address) | High | Low | Done in M3: 128-bit random tokens; links disabled/revoked instantly (`Cache-Control: no-store`); `X-Robots-Tag: noindex` and `Referrer-Policy: no-referrer` on public responses, `noindex` meta in the viewer; no enumeration (one 404 for unknown, disabled and malformed tokens); per-IP rate limit with `TRUSTED_PROXIES`; the CV title is not exposed; visitors get pre-rendered PNG/PDF, never Typst. Pending (M4.3): the production SPA handler sends `X-Robots-Tag` for `/s/*` | Maintainer | Mitigated |
| R12 | **License compliance** — missing notices for MIT dependencies and bundled fonts; AGPL §13 source offer | Medium | Low | `THIRD_PARTY_LICENSES.md` kept since M0, updated with each new dependency/font. Done in M4.3: license checks in CI for the web bundle and the Go and Python dependencies (`make licenses`), "Source code" link on every page (`SOURCE_URL`), About page with the full license texts | Maintainer | Mitigated |

Status values: Open / Mitigated / Closed / Accepted.

## Risks by phase

### M1 — Foundation ✅
- **Critical:** R4, R10
- **Done:** vendored Typst packages in the engine image; auth configuration validated at startup.

### M2 — Editor & history ✅
- **Critical:** R4, R5, R6
- **Done:** engine hardening on the first endpoint (empty working dir, photos rejected, size limit); immutable versions with `engine_version`; preview timings recorded.

### M3 — Outputs & tracking ✅
- **Critical:** R4, R9, R11
- **Done:** bounded worker concurrency; sandboxed worker compilation (ADR-011); imported YAML validated as untrusted input; share links with privacy headers, per-IP limits and pre-rendered output.

### M4.0 — Web app design & style ✅
- **Critical:** R1
- **Done:** every screen on the Ink design system; in-app dialogs and toasts replace every browser dialog.
- **Action:** reuse the existing screens and flows; no new features entered with the redesign beyond small editor conveniences. Closed 2026-12-15.

### M4.1 — Web app i18n ✅
- **Critical:** R1
- **Done:** every interface string in typed `en`/`es` catalogues, the language kept per user; an unused-message check in CI.
- **Action:** extract strings only after the M4.0 screens are approved; no new features entered with i18n. Closed 2026-12-16.

### M4.2 — Mobile & PWA ✅
- **Critical:** R1
- **Action:** reuse the M4.0 components, no new features on mobile only; online only, no service worker, so nothing on the device holds user data (ADR-013). Closed 2026-12-16.

### M4.3 — Locales & launch (next)
- **Critical:** R1, R3, R4, R7, R8, R10, R12
- **Done:** markup-protection tests; translation only on request, quota on by default; account export and deletion.
- **Action:** restore drill; read-only containers and security pass; operator-guide dry run on a clean VPS; license audit.
