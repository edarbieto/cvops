# Roadmap — CVOps MVP

> Milestones toward a self-hostable MVP used daily by the maintainer.
> Built in fast, vertical slices; milestones are gated by a demo, not by dates.
> Status: v11 — Last updated: 2026-12-21

## Working agreement

**Flexible:** task order inside a milestone, how a slice is split into commits, small
UI decisions.

**Not negotiable:**
- Every commit leaves `make lint test` green and adds tests for new logic (happy path +
  the main failure case).
- Contracts (`docs/contracts/`) and ADRs change in the same commit as the code.
- Items marked 🔒 (security/data safety) are never deferred.
- A milestone closes only after a demo on a running instance that meets its
  **Done when**; the next one starts after the maintainer approves it.
- New ideas go to **Later**, not into the current milestone.

## Overview

| Milestone | Outcome | Status |
|-----------|---------|--------|
| **M0** | Plan, ADRs, contracts, skeleton, preview spike | ✅ Done |
| **M1** | Foundation: one-command dev stack and login | ✅ Done |
| **M2** | Editor & history: write a CV with live preview, version it, diff it | ✅ Done |
| **M3** | Outputs & tracking: export, import, applications, share links | ✅ Done |
| **M4.0** | Web app design & style: one visual language, in-app dialogs and notifications | ✅ Done |
| **M4.1** | Web app i18n: the interface in English and Spanish, switchable | ✅ Done |
| **M4.2** | Mobile & PWA: the signed-in app usable on phones, on the home screen, online only | ✅ Done |
| **M4.3** | Locales & launch: translations of saved versions, self-host package | In progress |

**Later (post-MVP):** Microsoft login · more translation providers (DeepL, LibreTranslate) · application
status timeline · cover letter per application · S3-compatible storage · multi-arch images.

---

## M0 — Planning and spike ✅

- [x] Architecture, ADRs 001-010, contracts, roadmap, risks
- [x] Monorepo skeleton (`apps/api`, `apps/web`, `apps/engine`), AGPL license, third-party notices
- [x] Spike: typst.ts compiles rendercv output in the browser with vendored packages and fonts (ADR-004)

## M1 — Foundation ✅

- [x] `deploy/compose.dev.yaml` with `web`, `api`, `engine-http`, `postgres`; `make dev` with hot reload for all three apps (`engine-worker` joins in M3 with the task queue)
- [x] Engine image ships vendored Typst packages and theme fonts; no registry access at runtime 🔒
- [x] CI: `make lint test` on push
- [x] Migrations `users`, `identities`, `sessions`; migrations run on API start
- [x] Google (OIDC) + GitHub (OAuth2) login, cookie sessions, `SIGNUP_MODE`, `GET /me`, logout 🔒 (GitHub verified end to end; Google verification moved to M4.3)
- [x] Web: login page, authenticated shell, logout

**Done when:** from a fresh clone, `make dev` starts everything and both providers log in
to an empty dashboard.

✅ Closed 2026-11-30: GitHub sign-in verified end to end. Google needs an HTTPS redirect
URI, so its live check moves to M4.3 together with the HTTPS self-host guide.

## M2 — Editor & history ✅

- [x] Engine `/internal/render/typst` and `/internal/validate`, diagnostics mapped to YAML paths; runs with an empty working dir, no input path, photo URLs rejected, 256 KB limit 🔒
- [x] API: preview proxy with per-user rate limit
- [x] API: CV CRUD, drafts (autosave, `409 DRAFT_CONFLICT`); new CVs start from the engine sample
- [x] Web: CV list (create, archive, delete) and draft page with autosave and conflict handling
- [x] Web: YAML editor (CodeMirror) with inline diagnostics, live preview pane (400 ms debounce, typst.ts in a worker, packages and fonts cached per engine version)
- [x] Web: form view for the header, social networks and section entries, editing through the `yaml` document API (comments preserved)
- [x] Versions: save with message, history list, restore to draft, discard changes, `engine_version` recorded
- [x] Diff view (`@codemirror/merge`): version↔version and draft↔base
- [x] Measure browser preview timings (edit → paint) and record them in ADR-004

**Done when:** the maintainer edits their real CV with live preview, saves v1 and v2, and
reads the diff between them.

✅ Closed 2026-12-01: approved by the maintainer. Functional; visual design deferred to
the UI design pass (Later).

## M3 — Outputs & tracking ✅

- [x] Task queue per ADR-003 (enqueue + NOTIFY, SKIP LOCKED claim, retries, reaper) with concurrent-claim tests
- [x] Exports: pdf, png (zip), typst, markdown, html; content-addressed artifacts with TTL cleanup; SSE task events in the UI
- [x] Worker compiles Typst sandboxed: no network, no filesystem outside its root 🔒
- [x] Import an existing rendercv YAML with a validation report
- [x] Job descriptions linked to version + locale, with status; applications list
- [x] Share links: create/disable, public viewer + pre-generated PDF (never compiles the owner's Typst in the visitor's browser, ADR-011), per-IP rate limit, `noindex`, 404 for unknown/disabled 🔒

**Done when:** export a PDF from v2, track an application against v2, and open its share
link while logged out.

✅ Closed 2026-12-01: approved by the maintainer.

## M4.0 — Web app design & style ✅

The app works but looks like a prototype: browser `confirm()`/`prompt()` boxes, inline
notices that push the layout, crowded headers, styles grown one screen at a time.

Design system **Ink** (approved 2026-12-15, reference in `docs/design/system.html`):
monochrome, radius 0, true-black dark theme, IBM Plex Sans + JetBrains Mono, Phosphor
icons (regular weight). `docs/design/directions.html` and `ink.html` keep the explored
options.

- [x] Design tokens: colors, spacing, radius, typography and elevation as CSS variables, light and dark (`styles/tokens.css`); self-hosted fonts
- [x] Styles split by component in `apps/web/src/styles/` (tokens, base controls, overlays, then one file per screen); `index.css` gone, pre-Ink rules nothing used dropped
- [x] Base components: buttons (primary, secondary, danger, icon), inputs, selects, chips, tabs, cards, all with hover/focus/disabled states
- [x] Dialog component (modal, focus trap, `Esc`, accessible title) replacing every `confirm()`/`prompt()`: delete CV, application, share link and translation; restore and discard; rename; leave with unsaved changes
- [x] Notifications: toasts for results and errors instead of inline notices; inline alerts only for blocking states (conflicts)
- [x] Menus and popovers: export menu, "Translate…" picker, overflow menu for secondary header actions (rename, discard, delete)
- [x] Screens: CV list, editor header and panes, history, translation page, applications, share panel, account, login and public viewer; empty, loading and error states
- [x] Accessibility pass: keyboard navigation, focus order, contrast in both themes (axe-core WCAG 2.2 AA clean on every screen, light and dark; the public viewer only in its not-found state)
- [x] Responsive down to a laptop width; public share viewer also on phones (no sideways scroll at 1024/1280/1366 nor at 640, i.e. 200% zoom; viewer and login at 375)

**Done when:** no browser dialog is left, every screen follows the same tokens and
components in light and dark, and the maintainer approves the screens in a demo.

✅ Closed 2026-12-15: approved by the maintainer in a demo. Every screen on Ink, no browser
dialog left; also landed: colour-scheme favicon, canonical YAML layout with format and word
wrap, auto-growing form textareas. The signed-in app on phones was out of scope (laptop
width only; the public viewer works on phones); it is planned in M4.2.

## M4.1 — Web app i18n ✅

The interface is English-only, with strings written inline in each screen. It comes after
M4.0 so the strings are extracted once, from the redesigned screens. CV content
translation (ADR-007) is a separate matter and does not change.

- [x] ADR-012: i18n approach (a small in-house layer: TypeScript catalogues typed by the English one, plurals and formats through `Intl`, API error codes mapped in the web app)
- [x] Every user-facing string in a catalogue, including errors, empty states, dialogs, toasts and the public share viewer; dates, numbers and relative times through `Intl`
- [x] Interface language: browser preference on first visit, a picker on the account page, the choice kept per user (additive column); the login page and public viewer follow the browser
- [x] Catalogues for `en` and `es`; the other CV languages (de, fr, pt, it) later
- [x] CI check: no catalogue key missing in any language (the type checker), no unused keys (`scripts/i18n-unused.ts` in `pnpm lint`)

**Done when:** every screen reads in English and Spanish with no English left in the
Spanish interface, the language switches without a reload, and the maintainer approves.

✅ Closed 2026-12-16: approved by the maintainer. English and Spanish catalogues cover every
screen, the public viewer included; the account page switches the language without a reload.
The other CV languages as interface languages stay for later.

## M4.2 — Mobile & PWA ✅

Below 900 px the app only stacks the editor panes; controls are sized for a mouse and
it cannot be added to a home screen. It comes after M4.1 so the mobile screens reuse the
extracted strings, and before launch so the self-host package ships it. The app stays
online only: installable, but no service worker and no offline start (ADR-013).

- [x] ADR-013: installable web app, online only (manifest, no service worker, lost-connection handling)
- [x] Phone layout (≥ 360 px): compact top bar, editor header actions on their own line, one editor pane at a time (an Editor / Preview switch), applications as cards, panels and dialogs full width
- [x] Touch: targets of 44 px on coarse pointers, no hover-only actions, safe-area insets (`viewport-fit=cover`)
- [x] Web app manifest: name, icons 192/512 and maskable, `display: standalone`, theme colour per scheme; every screen has its own way back in the standalone window
- [x] Lost connection: an offline banner, autosave keeps edits in the page and saves them when the connection returns, server actions disabled while offline
- [x] Checked on a real iPhone, added to the home screen and in the browser (Android not checked on a device)

**Done when:** the maintainer adds CVOps to a phone's home screen, edits a CV, saves a
version and shares it from there, and approves the screens in a demo.

✅ Closed 2026-12-16: approved by the maintainer after installing CVOps on an iPhone over
the tailnet. Also landed: the signed-in app fills the window (fixed top bar, no page
scroll, panes scroll on their own), the one-pane switch below 900 px, and the YAML editor
at its normal size on touch screens. Android was checked in emulation only.

## Adjustments round (before M4.3) ✅

Fixes and small improvements found by the maintainer using the app daily, before the
launch work freezes what ships. No new screens.

- [x] YAML editor in dark mode: caret, error tooltips and search panel
- [x] YAML editor suggestions: field completion and hover descriptions from the JSON schema of the engine's rendercv, served by the engine for its installed version; a `# yaml-language-server` comment is kept when present, never added; Enter after a key with no value indents its block
- [x] CodeMirror's own texts (search panel, diff, problems) in the catalogues
- [x] Editor preferences on the account page, kept per account: default view (YAML or Form) and YAML word wrap
- [x] Dependency updates: Dependabot weekly, grouped per ecosystem; rendercv and Typst pinned and upgraded by hand with a checklist (`docs/DEPENDENCIES.md`)
- [x] Phone: history diff in one column on narrow screens, compact translation header, version rows on one line with icon actions
- [x] Preview zoom: fit page and fit width as in a PDF viewer, zoom in and out, + / - / 0, pinch on touch screens and trackpads
- [x] Zoom tools fade out when the preview is left alone and come back on the pointer, a touch, a pinch, the wheel, scrolling or the keyboard
- [x] Phone in landscape: a compact CV header on short screens (the pane switch in it, as icons; no preview timings), so the editor and the preview keep most of the height (preview 124 → 203 px at 812 × 375)

✅ Closed 2026-12-16: approved by the maintainer, checked on an iPhone (zoom, pinch and
landscape included). Dependabot's first pull requests merged the same day.

## M4.3 — Locales & launch

- [x] Translations of saved versions (ADR-007): one draft in the CV's base language (en, es, de, fr, pt, it); per version, translations made on request by machine or as a copy, edited freely and saved explicitly; translatable-leaf map
- [x] OpenAI-compatible LLM provider (external inference server) with Markdown tag protection; translate task; per-user monthly quota
- [x] UI: per version, a language picker with "translate" (machine or by hand), translation status (pending/failed, retry), and an editor that saves translations explicitly
- [x] `GET /me/export` and `DELETE /me` 🔒 (account page in the web app)
- [x] Self-host package: API image with the SPA embedded (`X-Robots-Tag: noindex` on `/s/*`, hashed assets cached for a year), production `compose.yaml` (non-root, read-only, no capabilities, memory limits, internal engine network), `.env.example` (default `SIGNUP_MODE=allowlist`), Caddy example, operator guide with OAuth app setup (`docs/OPERATING.md`), backup/restore verified once, image builds in CI 🔒
- [x] Verify Google sign-in live over HTTPS 🔒 — also: the provider asks which account to use; Google profile photos for Workspace accounts; connect several sign-in methods to one account
- [x] First release: tag `v1.0.0-rc.1`, images published to GHCR (`release.yml`), packages public
- [x] Main instance on the reference box behind its existing reverse proxy, with swap and a daily database backup kept 14 days
- [x] Privacy policy (`/privacy`) and terms of use (`/terms`), linked from the footer and the sign-in page; `OPERATOR_CONTACT`
- [x] Themes: new CVs start from rendercv's sample in any of its built-in themes, picked from a gallery of pictures (`apps/engine/scripts/theme_previews.py`); the editor's menu changes a CV's theme (`design.theme`)
- [x] The app moves under `/app`: `/` is always the public landing ("Your CVs" when signed in); old addresses redirect (301); share links unchanged
- [x] Link previews and search: per-page title, description, Open Graph and canonical tags rendered by the server for the public pages, `og-image.png`, `robots.txt` and `sitemap.xml` behind `ALLOW_INDEXING`; the app and share links stay `noindex`; brand PNGs in `docs/design/brand/`
- [x] Security pass: engine isolation (non-root, read-only container filesystems, internal-only network and `engine-worker` memory limit ≥ `WORKER_CONCURRENCY` × 1 GiB in the production compose per ADR-011), cookies/CSRF, rate limits, dependency audit 🔒. Added: security headers (CSP without third parties, HSTS for the host only), the browser preview no longer fetches fonts from a CDN, per-user write limit and export queue cap, server read/idle timeouts, Go 1.26.12 (net/http fixes)
- [x] Landing page for visitors (features, sign in, About) and an About page: versions, source code and AGPL-3.0, no-warranty notice, credits, third-party licenses with full texts
- [x] "Source code" link on every page (AGPL §13), configurable with `SOURCE_URL` for modified instances
- [x] Web license check: the build lists the browser bundle's dependencies with their license texts and fails on a license outside the allowlist or a missing license file
- [x] License compliance, server side: license check for the Go and Python dependencies in CI, `THIRD_PARTY_LICENSES.md` audit (`make licenses`; the API image ships the Go modules' notices)
- [x] Quick load check (k6) on the reference box; tune `WORKER_CONCURRENCY` (scripts: `deploy/load/`). 4 cores: no errors at 100 visitors + 50 signed-in users (server time ~3 ms, visitors bound by bandwidth); previews were capped at one core by a single engine process, so `engine-http` now runs `ENGINE_HTTP_WORKERS=2` (+55% throughput); exports ~0.6 s each with `WORKER_CONCURRENCY=2`, kept
- [x] Maintainer's real CV in EN + ES
- [x] README with screenshots (of a fictional person's CV, in `docs/images/`)
- [x] The server formats CV YAML on save (drafts, versions, translations, imports and tailorings); the browser never does (ADR-006)
- [x] Delete a single version, pulled forward from Later: numbers never reused, `409 VERSION_IN_USE` until the user confirms; job applications keep their status and lose the link, pinned share links are deleted (amends ADR-006)
- [x] Downloads and shared pages work in production: engine-worker's files are readable by the API (they were `0600` for another user)
- [x] Overwrite a version with the draft, to polish a CV already sent: the draft is a workbench tied to a version: restoring a version ties it to that one, which saving updates by default, and "New version" starts the next one from the latest; the editor shows "Draft of V3" or "New version"; job applications and share links keep the number and show the new text; translations stay, marked outdated; a translation sent with a job application can be edited (amends ADR-006 and ADR-007)
- [x] View a saved version: an eye button in the history opens it with its languages as tabs; the base language is read-only ("Edit in draft" restores it, a "Read-only" note over the editor), the translations stay editable; the history marks the draft's version as "working version" and shows how many share links each version has (opening the share tab)

**Done when:** a clean VPS runs CVOps from the guide in under 10 minutes, and the
maintainer's EN/ES CV and applications live in it.

## After the MVP — AI assistance

Agreed with the maintainer and built ahead of 1.0 alongside the launch work. They share one
decision: which model serves them and who pays for it.

- [x] Model and provider: DeepSeek V4.1 Flash through OpenRouter with zero data retention,
      reasoning off, prepaid credit; still any OpenAI-compatible endpoint for self-hosters
      ([ADR-014](../adr/014-hosted-model-for-ai-assistance.md), trial of 7 models)
- [ ] Bring your own key (optional): the instance pays within a per-user quota; users who
      want more add their own key, stored encrypted, used only by the server, deletable
- [x] Import an existing CV from a PDF or an image into rendercv YAML (text extraction for
      PDFs with text, a vision model for scans; validated by the engine, reviewed by the user)
- [x] Tailor a CV with a model to a job application's description, shown as a reviewable
      change, saved as a new version and translated into its other languages
- [x] Show how well a tailored CV matches the job (percentage, missing requirements) and
      add the missing skills the user confirms having; the saved version becomes the
      application's version
- [x] Tailor a CV to the user's own request without a job offer (a free-form instruction
      such as "make it shorter" or "focus it on leadership"), from the CV view, reviewed
      and saved the same way
- [x] Tailor to a job offer from the CV view: pick a job application or create one by
      pasting the offer, then the same review panel (match, missing skills, link)
