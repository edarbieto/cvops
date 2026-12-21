# API Contract — CVOps

> Source of truth for the public API surface. During the MVP this file is the spec;
> an OpenAPI 3.1 document is planned post-MVP.
> Status: v2 — Last updated: 2026-12-17

## Conventions

- Base path: `/api/v1/` (versioned from day 1). The SPA is served from `/`.
- Auth: session cookie `cvops_session` (`HttpOnly; Secure; SameSite=Lax`), see ADR-005.
  Unsafe methods (POST/PUT/PATCH/DELETE) require a matching `Origin` header.
- Content types: JSON; CV content is YAML text carried inside JSON as a string.
- Errors: `{"error": {"code": "CV_NOT_FOUND", "message": "…", "details": {…}}}`.
- Pagination: cursor (`?cursor=…&limit=…`, response `next_cursor`), default limit 50.
- Dates: ISO 8601 UTC. IDs: UUIDv7 strings.
- Locales: BCP 47 language tags (`en`, `es`, `pt-BR`).
- Login errors: the OAuth callback never returns JSON; it redirects to
  `/login?error=<code>` with `signup_not_allowed`, `email_unverified`, `email_in_use` or
  `login_failed`.
- Rate limits: `429 RATE_LIMITED` with `Retry-After`. Every signed-in user's state-changing requests share one limit (5 per second, bursts of 60); previews and share-link visits have their own.

## Endpoints

### Instance

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/instance | `{locales[], providers[], signup_mode, version, source_url, contact, translation: {enabled}, ai: {enabled}}`; `ai.enabled`: AI import is available (it uses the translation provider, ADR-014); `locales`: the supported languages; `source_url`: this instance's source code (`SOURCE_URL`, AGPL-3.0 §13); `contact`: how to reach the operator (`OPERATOR_CONTACT`), may be empty | public |
| GET | /api/v1/schema | rendercv JSON schema (proxied from engine, cached) | user |
| GET | /healthz | Liveness/readiness | public |

### Auth

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/auth/{provider}/login | Start login (`google`, `github`); redirects to IdP, which asks which account to use (`prompt=select_account`). With `link=1` a signed-in user connects this provider to their account instead (signed out: redirect to `/login`). `return_to` defaults to `/app` | public |
| GET | /api/v1/auth/{provider}/callback | IdP callback; creates session; redirects to SPA. A sign-in whose verified email belongs to another account goes to `/login?error=email_in_use`. A link goes back to `/app/account?linked=<provider>` or `/app/account?link_error=<code>`: `identity_in_use` (that provider account signs in to another user), `provider_linked` (another account of that provider is connected), `link_signed_out`, `link_failed`. Linking does not require the provider's email to match the account's | public |
| POST | /api/v1/auth/logout | Delete current session | user |
| GET | /api/v1/me | Current user `{id, email, display_name, avatar_url, ui_locale, editor_view, yaml_wrap, diff_view, identities[]}`; `ui_locale` is `en`, `es` or `null` (follow the browser, ADR-012); `editor_view` is `yaml` or `form` (the view a CV opens in); `yaml_wrap` is a boolean; `diff_view` is `split` (side by side) or `unified` (one column; phones always use it) | user |
| PATCH | /api/v1/me | `{ui_locale?, editor_view?, yaml_wrap?, diff_view?}` → `200` with the GET body; fields left out keep their value, at least one is required, and one invalid field rejects the request. `ui_locale` is `en`, `es` or `null` (`422 LOCALE_UNSUPPORTED` with `details.supported`); `editor_view` is `yaml` or `form`; `yaml_wrap` is `true` or `false`, not `null`; `diff_view` is `split` or `unified` (`400 REQUEST_INVALID`) | user |
| DELETE | /api/v1/me | Delete the account and everything it owns `{confirm}` → `204`, session cookie cleared; `confirm` must be the account's email, case-insensitive (`422 CONFIRMATION_INVALID`). CVs, versions, translations, share links, job applications and tasks go by cascade; generated files only this user's tasks point at expire at once and engine-worker deletes them | user |
| DELETE | /api/v1/me/identities/{provider} | Disconnect a sign-in method → `200` with the `GET /me` body; `409 LAST_IDENTITY` for the only one, `404 IDENTITY_NOT_FOUND` | user |
| GET | /api/v1/me/export | ZIP of all the account's data, from one snapshot: `account.json` (user, identities, job applications), and per CV `cvs/<title-slug>-<id[:8]>/` with `cv.json` (metadata, versions with their languages, share links), `draft.yaml` and `v<n>.<locale>.yaml` for every saved content | user |

### CVs

Saved CV texts are stored in one canonical layout, which the server applies (the engine
formats while it validates): a version, an edited translation, an import, a CV created with
content and an applied tailoring are all stored formatted, and the engine writes machine
translations, AI imports and tailorings in it. The draft is stored as typed while it is
edited; the browser never formats.

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| POST | /api/v1/format | `{content}` → `{content}` in the canonical layout (the editor's Format button); text that is not valid YAML comes back unchanged; `413 CONTENT_TOO_LARGE`, `502 ENGINE_UNAVAILABLE` | user |
| GET | /api/v1/cvs | `{items: Cv[]}`; active first, then archived; most recently edited first | owner |
| POST | /api/v1/cvs | Create CV `{title, primary_locale, content?, theme?}` → `201 Cv`; `content` is stored formatted; without `content` the draft starts from the engine's sample in that language and rendercv `theme` (one of the manifest's `themes`, default `classic`; else `422 THEME_INVALID`) | owner |
| POST | /api/v1/cvs/import | Create CV from an uploaded rendercv YAML `{title, primary_locale, content}` → `201 {cv, valid, diagnostics[]}`; a leading BOM is dropped and line endings become LF; the engine validates and formats it, and invalid content is still imported as the draft so it can be fixed in the editor (`502 ENGINE_UNAVAILABLE` creates nothing) | owner |
| POST | /api/v1/cvs/import/ai | Read a CV from a PDF or an image with AI (ADR-014): multipart with `file` (PDF, PNG, JPEG or WebP by content, at most 5 MB) and `locale` (the base language to use when the model cannot tell) → `202 {task_id}`. The `import` task's result carries the YAML to review; the client then creates the CV with `POST /cvs/import`. `409 AI_DISABLED`, `413 FILE_TOO_LARGE`, `415 FILE_UNSUPPORTED`, `429 IMPORT_IN_PROGRESS` (one import at a time per user), `429 AI_QUOTA_EXCEEDED` | owner |
| GET | /api/v1/cvs/{cvId} | CV detail | owner |
| PATCH | /api/v1/cvs/{cvId} | `{title?, archived?}` → `Cv` | owner |
| DELETE | /api/v1/cvs/{cvId} | Delete CV with all versions, links, JDs | owner |

`Cv`: `{id, title, primary_locale, locales[], archived_at, created_at, updated_at, latest_version}`;
`primary_locale` is the CV's base language, and `locales` lists it first, then every
language some version has a translation in.
Titles are 1-200 characters (`422 TITLE_INVALID`); languages are one of `en`, `es`, `de`,
`fr`, `pt`, `it` (`422 LOCALE_UNSUPPORTED` with `details.supported`). A CV owned by
another user, or a malformed ID, is `404 CV_NOT_FOUND`.

### Drafts and versions

A CV has one draft, in its base language (ADR-006).

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/cvs/{cvId}/draft | `Draft` | owner |
| PUT | /api/v1/cvs/{cvId}/draft | Autosave `{content, if_revision}` → `Draft`; `409 DRAFT_CONFLICT` with `details.revision` when stale | owner |
| DELETE | /api/v1/cvs/{cvId}/draft?if_revision=N | Discard draft: reset to its base version → `Draft` | owner |
| GET | /api/v1/cvs/{cvId}/versions | List versions (number, message, committed_locale, `created_at`, `updated_at` (last saved: created or overwritten), `locales[]`: the base content first, then the translations, each `{locale, origin, translation_status, outdated, revision, updated_at}` and, for the base, `same_as_draft`, true when the saved draft equals it; `applications`: job descriptions sent with that version; `share_links`: share links pinned to it) | owner |
| POST | /api/v1/cvs/{cvId}/versions | Save version from the draft `{message, if_revision}` → `201 {number, revision}`; the draft must be valid (`422 CV_INVALID`) and changed (`409 VERSION_NOTHING_TO_SAVE`). The version holds the formatted text, and the draft takes it too: `revision` is the draft's after that (the same as `if_revision` when the text was already formatted). A draft that differs from its version only in layout is `409 VERSION_NOTHING_TO_SAVE` with `details.revision`: the draft took the formatted text and is no longer dirty. The version holds only the base content; nothing is translated | owner |
| GET | /api/v1/cvs/{cvId}/versions/{n} | Version metadata + `locales[]` as in the list | owner |
| PUT | /api/v1/cvs/{cvId}/versions/{n} | Overwrite version `n` with the draft `{message, if_revision}` → `200 {number, revision}`: its base content becomes the draft (validated, `422 CV_INVALID`, and stored formatted) and its message `message`; the number, `created_at`, translations, job applications and share links stay. Job applications and share links show the new content (share files are generated again on the next visit); every translation of it becomes `outdated`. The draft takes the saved text and `n` becomes its base; `revision` is the draft's after that. The same content as `n` is `409 VERSION_NOTHING_TO_SAVE` (with `details.revision` when only the layout differed, as in `POST`); `409 TRANSLATION_PENDING` while a machine translation of `n` is pending; `409 DRAFT_CONFLICT` when stale | owner |
| DELETE | /api/v1/cvs/{cvId}/versions/{n} | `?force=true` → `204`: deletes the version and its translations. Job applications sent with it keep their status and job description and lose the link (`version` and `locale` become `null`); share links pinned to it are deleted. Without `force=true`, either is `409 VERSION_IN_USE` with `details.applications` and `details.share_links`, for the client to confirm. A draft based on it is rebased on the newest version left (none: no base). Numbers are not reused | owner |
| GET | /api/v1/cvs/{cvId}/versions/{n}/content/{locale} | `Translation` with `content` (the base or one translation); `404 VERSION_NOT_FOUND` when the version has no content in that language, `409 CONTENT_PENDING` while a machine translation is pending or failed | owner |
| POST | /api/v1/cvs/{cvId}/versions/{n}/restore | Copy the version's base content into the draft `{if_revision}` → `Draft`, tied to version `n` (`base_version` = n, `new_version` false, not dirty) | owner |
| POST | /api/v1/cvs/{cvId}/draft/new-version | Start a new version `{if_revision}` → `Draft`: the draft takes the latest version's base content, `base_version` = latest, `new_version` true; `409 NO_BASE_VERSION` without versions, `409 DRAFT_CONFLICT` when stale | owner |

`Draft`: `{locale, content, revision, base_version, new_version, dirty, updated_at}`. The
draft is a workbench tied to `base_version` (ADR-006): `dirty` compares with it, and
`new_version` says the client saves it as a new version (`POST /versions`) rather than over
`base_version` (`PUT /versions/{n}`); it is always true before the first version. `revision` starts at
1 and grows on every save; it is the optimistic-concurrency token. Drafts are stored as
typed, valid or not (max 256 KB).

Saving a version, new or overwritten, keeps the draft content and ties the draft to it
(`dirty` and `new_version` become false). Deleting the draft's version ties it to the newest
version left, as a new version. `Version`: `{number, message, committed_locale, engine_version, created_at, locales[]}`.

### Translations

Translations hang off saved versions, never the draft (ADR-007). Each one is made on
request, then edited freely and saved explicitly; there is no draft for translations.

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| POST | /api/v1/cvs/{cvId}/versions/{n}/translations | `{locale, method: "machine"\|"copy", replace?}`. `machine` → `202 {translation, task: {id, locale}}`: the translation is `pending` until the translate task ends (`done` or `failed`); `409 TRANSLATION_DISABLED` with `TRANSLATION_PROVIDER=none`, `429 AI_QUOTA_EXCEEDED`. `copy` → `201 {translation}`: a manual translation starting as a copy of the base content. An existing translation is replaced only with `replace: true` (`409 TRANSLATION_EXISTS`), never while pending (`409 TRANSLATION_PENDING`). The base language is `422 LOCALE_INVALID` | owner |
| PUT | /api/v1/cvs/{cvId}/versions/{n}/translations/{locale} | Save an edited translation `{content, if_revision}` → `Translation` (its `content` stored formatted); the content must be a valid CV (`422 CV_INVALID`); `409 TRANSLATION_CONFLICT` with `details.revision` when stale, `409 TRANSLATION_PENDING` before a machine translation has content; the base is `422 LOCALE_INVALID`. A translation sent with a job application can be edited too (the application shows the new text). Saving clears `outdated` | owner |
| DELETE | /api/v1/cvs/{cvId}/versions/{n}/translations/{locale} | → `204`; `409 TRANSLATION_IN_USE` (`details.applications`, `details.share_links`) while a job application or a share link pinned to this version uses it; the base is `422 LOCALE_INVALID` | owner |

### Tailoring with AI

A job application linked to a version can tailor that version to its description with
AI (ADR-014). Nothing changes until the user saves the result, as a new version.

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| POST | /api/v1/job-descriptions/{id}/tailor | `{confirmed?, requirements?}` (body optional) → `202 {task_id}`: a `tailor` task adapts the linked version to the application's company, title and description, in the application's language when the version has a finished translation in it, else its base content; its result carries the YAML to review and the match with the job. `confirmed` lists skills the user confirms having that the CV lacks (at most 20), which the model adds where they fit; `requirements` the list of an earlier run (at most 15), kept so the match stays comparable; 200 characters each, else `422 LIST_INVALID`. `409 AI_DISABLED`, `422 VERSION_REQUIRED` (no version linked), `422 DESCRIPTION_REQUIRED` (description under 80 characters), `429 TAILOR_IN_PROGRESS` (one at a time per user), `429 AI_QUOTA_EXCEEDED`, `404 JOB_DESCRIPTION_NOT_FOUND` | owner |
| POST | /api/v1/cvs/{cvId}/versions/{n}/tailor | `{instruction, locale?}` → `202 {task_id}`: a `tailor` task adapts version `n` to the user's own instruction (3 to 1000 characters, else `422 INSTRUCTION_INVALID`), in `locale` when the version has a finished translation in it, else in its base language; no match, and sections may go when the instruction asks for it. Reviewed and saved like a tailoring to a job application (nothing to link). `409 AI_DISABLED`, `422 LOCALE_UNSUPPORTED`, `429 TAILOR_IN_PROGRESS`, `429 AI_QUOTA_EXCEEDED`, `404 VERSION_NOT_FOUND` | owner |
| POST | /api/v1/cvs/{cvId}/tailorings/{taskId}/apply | `{if_revision, message?, translate[], overwrite_draft?, yaml?, base_yaml?}` → `201 {number, translations: [{id, locale}], job_description}`: puts the tailored YAML in the draft and saves it as the next version (`message` defaults to "Tailored with AI"), then machine-translates it into each language of `translate`, and links the job application it was made for to the new version: `job_description` is `{id, version, locale}`, in the application's language when that is being translated, else the base language; `null` when the application was deleted. The draft must have no unsaved changes (`409 DRAFT_DIRTY`) unless `overwrite_draft` is true, which replaces them (the client asks the user first); `yaml` and `base_yaml` replace the result's texts (validated like the result, and stored formatted like it) and be at `if_revision` (`409 DRAFT_CONFLICT`); a failed, invalid or expired tailoring is `409 TAILORING_UNAVAILABLE`; the same content as the draft is `409 VERSION_NOTHING_TO_SAVE`; when the tailoring was made on a translation, the base content made from it goes to the draft and the tailored translation is saved as it is in the new version (it cannot be in `translate`: `422 LOCALE_INVALID`; a base language changed since is `409 TAILORING_UNAVAILABLE`); `translate` follows the rules of machine translations (`422 LOCALE_UNSUPPORTED`, `LOCALE_INVALID` for the base language, `409 TRANSLATION_DISABLED`, `429 AI_QUOTA_EXCEEDED`). Another user's task, or one for another CV, is `404 NOT_FOUND` | owner |

`Translation`: `{locale, origin: "base"|"machine"|"manual", translation_status:
"none"|"pending"|"done"|"failed", outdated, revision, provider, updated_at, content?}`.
`outdated`: made from the base content as it was before the version was overwritten; a new
machine translation, a new copy or a save by hand clears it. `revision` grows with every
save and every new machine translation. A missing translation is
`404 TRANSLATION_NOT_FOUND`.

Diffs are computed client-side from two content responses (ADR-006).

### Rendering

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| POST | /api/v1/render/typst | `{content, seq}` → `{typst, diagnostics[], seq}`; proxied to engine; rate-limited | user |
| POST | /api/v1/render/validate | `{content}` → `{valid, diagnostics[]}` | user |
| GET | /api/v1/assets/typst/manifest | `{engine_version, packages[], fonts{family: files[]}, icon_family, schema, licenses[], themes[], base_url}` (`no-cache`); `schema` is the path, under `base_url`, of the JSON schema of the engine's rendercv for the YAML editor (content-hashed, without the CLI-only `settings.render_command`); `licenses`: `{kind: typst-package\|font, name, version?, files[]}`, the notice files (under `base_url`) of each Typst package and font family, shown on the About page; `themes`: rendercv's built-in themes (`design.theme`), pictured by the web app at `/themes/<theme>.png` | public |
| GET | /api/v1/assets/typst/{engine_version}/{packages\|fonts\|schema}/… | Typst package files, font files and their license notices, and the editor's JSON schema listed in the manifest (`immutable`, 1 year); other versions `404` | public |

`diagnostics[]`: `{severity: "error"|"warning", path?: "cv.sections.experience[0].start_date", message, line?, column?, end_line?, end_column?}`
(1-based YAML coordinates when known). `typst` is `null` when any diagnostic is an error.
Preview and validation share a per-user rate limit (5/s, burst 10). Content over 256 KB
returns `413 CONTENT_TOO_LARGE` without reaching the engine.

Engine-side input rules (RISKS R4): `cv.photo` is rejected until uploads exist;
`settings.render_command` is CLI-only and dropped (warning when it names overlay files);
the engine runs from an empty working directory, so custom theme folders and template
overrides never resolve.

### Exports and tasks

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| POST | /api/v1/exports | `{cv_id, version: n\|"draft", locale, format: pdf\|png\|typst\|markdown\|html}` → `200 {task_id, artifact}` if an identical export is cached, else `202 {task_id}` (`429 TOO_MANY_TASKS` while the user already has 5 exports queued or running); the CV is validated first (`422 CV_INVALID`); the draft only exists in the base language (`404 DRAFT_NOT_FOUND` otherwise) | owner |
| GET | /api/v1/tasks/{taskId} | Task status `{id, kind, status, attempts, error?, result?, download_url?}` | owner |
| GET | /api/v1/tasks/events | SSE stream of the user's finished tasks: `task.completed`, `task.failed` (data = task status above); `: ping` comment every 15 s | user |
| GET | /api/v1/artifacts/{artifactId} | Download artifact (`Content-Disposition: attachment; filename="<title>-<vN\|draft>-<locale>.<ext>"`, `.zip` for multi-page PNG) | owner |

`artifact`: `{id, format, media_type, size_bytes, filename, download_url}`. Artifacts are
shared by identical content (db-schema.md "artifacts"); a user can download one only
through their own task, so a cached answer still records a `done` task for the user.
Clients subscribe to the SSE stream before posting an export and fall back to
`GET /tasks/{id}` after reconnecting, since events are not replayed. `task.updated`
(retries, progress) is reserved and not emitted yet.

### Job descriptions

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/job-descriptions | `{items: JobDescription[]}`, most recent status change first; filters `cv_id`, `status`, `q` (case-insensitive substring of company or title) | owner |
| POST | /api/v1/job-descriptions | Create `{cv_id, version?, locale?, company, title, url?, description?, status?, notes?}` → `201 JobDescription`; `status` defaults to `saved` | owner |
| GET | /api/v1/job-descriptions/{id} | `JobDescription` | owner |
| PATCH | /api/v1/job-descriptions/{id} | Any subset of the create fields → `JobDescription`; `version: null` unlinks the version, and changing `cv_id` without `version` unlinks it too | owner |
| DELETE | /api/v1/job-descriptions/{id} | Delete → `204` | owner |

`JobDescription`: `{id, cv_id, cv_title, version, locale, company, title, url, description,
status, status_changed_at, notes, created_at, updated_at}`. `version` is the version
number (or null) and `locale` the language sent with it.

Status values: `saved`, `applied`, `interviewing`, `offer`, `rejected`, `withdrawn`.

Rules:
- Only `saved` may have no version. Any other status needs `version` and `locale`
  (`422 VERSION_REQUIRED`).
- The version must belong to the CV (`404 VERSION_NOT_FOUND`) and have content in that
  locale (`422 LOCALE_INVALID`).
- `company` and `title` are 1-200 characters (`422 COMPANY_INVALID`, `TITLE_INVALID`).
- `url` must be an `http(s)` address (`422 URL_INVALID`).
- `description` is limited to 50 KB and `notes` to 10 KB (`413 CONTENT_TOO_LARGE`).
- An empty `url`, `description` or `notes` clears the field.
- `status_changed_at` moves only when the status changes.
- A job description owned by another user, or a malformed ID, is
  `404 JOB_DESCRIPTION_NOT_FOUND`.

### Share links

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/cvs/{cvId}/share-links | `{items: ShareLink[]}`, newest first | owner |
| POST | /api/v1/cvs/{cvId}/share-links | Create `{locale, version?: n\|null}` → `201 ShareLink`; a null or absent `version` follows the latest version with content in that locale | owner |
| PATCH | /api/v1/share-links/{id} | `{enabled?, version?: n\|null, locale?}` → `ShareLink` | owner |
| DELETE | /api/v1/share-links/{id} | Revoke → `204` | owner |
| GET | /api/v1/public/{token} | `{status: "ready", version, locale, pages}`; counts one view per visitor IP and link every 30 minutes | public |
| GET | /api/v1/public/{token}/pages/{n} | Page `n` (1-based) as `image/png` | public |
| GET | /api/v1/public/{token}/download | The PDF, as `cv-v<n>-<locale>.pdf` | public |

`ShareLink`: `{id, token, url, locale, version (number, or null for latest), enabled,
view_count, created_at}`. Rules:
- Only saved versions are shared, never the draft. A CV without a saved version in that
  locale is `404 VERSION_NOT_FOUND`, and a version without that locale is
  `422 LOCALE_INVALID`.
- Creating, re-pinning or re-enabling a link queues the PDF and PNG exports of the version
  it shows, attributed to the owner, unless identical exports are cached or already queued.
- A link owned by another user is `404 SHARE_LINK_NOT_FOUND`.

Public endpoints:
- Visitors never receive Typst; the owner's source is not compiled in their browser
  (ADR-011). The CV title is not exposed.
- While the PNG or PDF of the version shown is being generated, they answer
  `202 {status: "generating"}` with `Retry-After`. A missing or expiring file is queued
  again for the owner, and every visit extends the files' expiry.
- When the last export of a file failed permanently within the past 15 minutes, they
  answer `503 SHARE_UNAVAILABLE` with `Retry-After: 900` instead of queuing it again.
- They are rate-limited per client IP (`429 RATE_LIMITED` with `Retry-After`). Behind a
  reverse proxy, set `TRUSTED_PROXIES` so the visitor's address is read from
  `X-Forwarded-For`.
- Every response carries `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: no-referrer`
  and `Cache-Control: no-store`, so a disabled link stops working at once.
- Unknown, disabled and malformed tokens get the same `404 NOT_FOUND`. Tokens are 128-bit
  random, base64url (22 characters).

## Internal engine API (not exposed)

Served by `engine-http` on the compose internal network; called only by `api`.

| Method | Path | Purpose |
|--------|------|---------|
| POST | /internal/render/typst | `{content}` → `{typst, diagnostics[]}`; `413` over 256 KB |
| POST | /internal/validate | `{content}` → `{valid, diagnostics[], engine_version}` |
| GET | /internal/assets/manifest | Vendored Typst packages and bundled fonts by family |
| GET | /internal/assets/{path} | One file from the manifest; anything else `404` |
| POST | /internal/sample | `{name, locale}` → `{content}`: starter YAML in that language (CLI-only settings removed) |
| GET | /internal/schema | rendercv JSON schema |
| GET | /healthz | `{status, engine_version}` |

## Task payloads (`tasks.payload`)

```jsonc
// kind = "export"
{ "user_id": "…", "content_sha256": "<hex>", "content_ref": {"version_id": "…", "locale": "es"} | {"draft": {"cv_id": "…", "locale": "es"}}, "format": "pdf", "filename": "Backend-v3-es.pdf" }
// kind = "translate"
{ "cv_id": "…", "version_id": "…", "source_locale": "en", "target_locale": "es" }
// kind = "tailor"
{ "cv_id": "…", "version_id": "…", "job_description_id": "…", "confirmed": ["…"], "requirements": ["…"] }
// kind = "tailor", to an instruction
{ "cv_id": "…", "version_id": "…", "locale": "es", "instruction": "…" }
// kind = "import"; engine-worker drops `file` once the task ends
{ "file": "<base64>", "media_type": "application/pdf", "locale": "es" }
```

Task results (`tasks.result`): export `{"artifact_id": "…"}`; translate
`{"chars", "tokens", "texts", "untranslated"}`, where `chars` are the characters sent to
the provider, `tokens` the model tokens used (what the monthly AI quota sums over every
AI task, ADR-014), `texts` the distinct texts translated, and `untranslated` how many
kept their source text because the provider broke their markup. A translate task that
fails leaves the content row `failed`; its `tasks.error` starts with `AI_QUOTA_EXCEEDED:`
when the quota stopped it.

Import `{"tokens", "yaml", "valid", "locale", "pages", "scanned", "repaired"}`: `yaml` is
the whole CV document (the model's `cv` in the starter document of `locale`, the CV's
language as the model saw it), returned even when the engine still finds errors in it
(`valid: false`) so the user can fix them; `scanned` tells whether the pages went to the
model as images; `repaired` whether the model had a second turn with the engine's errors.
engine-worker drops `yaml` a day after the task ends. A failed import's `tasks.error`
starts with `IMPORT_UNREADABLE:` (damaged, password-protected, empty or longer than 8
pages), `AI_UNAVAILABLE:` (the model refused the request, e.g. images on a text-only
model) or `AI_QUOTA_EXCEEDED:`.

Tailor `{"tokens", "yaml", "valid", "version", "locale", "locales", "base_locale",
"base_yaml", "job_description_id", "instruction", "repaired", "match", "confirmed"}`
(`job_description_id` or `instruction`, the other `null`): `locale` is the
language tailored (the application's, when the version has a finished translation in it,
else the base); when it is not `base_locale`, `base_yaml` is the base content with the
tailored headline and sections in the base language (texts the tailoring left alone keep
their base wording; only changed ones are machine-translated), else `null`; `yaml` is the version's base content with the headline
and sections the model rewrote (name, contact details, design and settings never go to
the model, and the rest of the document keeps its text as written); `match` is
`{"score", "requirements": [{"requirement", "met"}]}`, the job's key requirements (at most
15) as the model judged them against the CV and `score` the percentage met, computed by
the engine (`null` without requirements); what the user `confirmed` counts as met;
`version` and `locale` name the content tailored, `locales` the version's other languages
with content besides the base, which the client offers to translate the result into. A section the model
dropped comes back unchanged at the end. engine-worker drops `yaml` a day after the task
ends. A failed tailoring's `tasks.error` starts with `TAILOR_SOURCE_NOT_FOUND:`,
`AI_UNAVAILABLE:` (refused, or an answer that cannot be used twice) or
`AI_QUOTA_EXCEEDED:`.

## Error codes

| HTTP | error.code | Meaning |
|------|------------|---------|
| 400 | REQUEST_INVALID | Malformed body or parameters |
| 409 | AI_DISABLED | AI import on an instance with `TRANSLATION_PROVIDER=none` |
| 413 | FILE_TOO_LARGE | AI import file larger than 5 MB |
| 415 | FILE_UNSUPPORTED | AI import file is not a PDF, PNG, JPEG or WebP |
| 429 | IMPORT_IN_PROGRESS | The user already has an AI import queued or running |
| 409 | DRAFT_DIRTY | Saving a tailoring while the draft has unsaved changes |
| 409 | TAILORING_UNAVAILABLE | The tailoring failed, has errors or expired |
| 422 | INSTRUCTION_INVALID | Tailoring to an instruction under 3 or over 1000 characters |
| 422 | LIST_INVALID | Tailoring with over 20 confirmed skills, 15 requirements or an item over 200 characters |
| 422 | DESCRIPTION_REQUIRED | Tailoring to a job application whose description is under 80 characters |
| 429 | TAILOR_IN_PROGRESS | The user already has a tailoring queued or running |
| 403 | FORBIDDEN | Also: unsafe method without a matching `Origin` header |
| 401 | AUTH_REQUIRED | No valid session |
| 403 | SIGNUP_NOT_ALLOWED | Identity not allowed by instance signup mode |
| 404 | NOT_FOUND, CV_NOT_FOUND, DRAFT_NOT_FOUND, VERSION_NOT_FOUND, TRANSLATION_NOT_FOUND, JOB_DESCRIPTION_NOT_FOUND | Resource does not exist or belongs to another user (never 403, so IDs leak nothing) |
| 404 | IDENTITY_NOT_FOUND | That sign-in method is not connected |
| 409 | LAST_IDENTITY | Disconnecting the only sign-in method |
| 409 | DRAFT_CONFLICT | Draft changed since `if_revision` |
| 409 | VERSION_NOTHING_TO_SAVE | Draft identical to its base version, or to the version it would overwrite |
| 409 | NO_BASE_VERSION | Discard requested before the first version |
| 409 | CONTENT_PENDING | A machine translation has no content yet (pending or failed) |
| 409 | TRANSLATION_EXISTS, TRANSLATION_PENDING, TRANSLATION_CONFLICT, TRANSLATION_IN_USE | See Translations |
| 409 | VERSION_IN_USE | See `DELETE /cvs/{cvId}/versions/{n}` |
| 409 | TRANSLATION_DISABLED | Machine translation on an instance with `TRANSLATION_PROVIDER=none` |
| 413 | CONTENT_TOO_LARGE | YAML exceeds 256 KB |
| 422 | CV_INVALID | rendercv validation failed; `details.diagnostics[]` |
| 422 | TITLE_INVALID, LOCALE_INVALID, MESSAGE_INVALID | Field out of range |
| 422 | CONFIRMATION_INVALID | Account deletion without the account's email as `confirm` |
| 422 | FORMAT_INVALID | Export format not one of pdf, png, typst, markdown, html |
| 422 | LOCALE_UNSUPPORTED | Language not one of `en`, `es`, `de`, `fr`, `pt`, `it` (for the interface, `PATCH /me`: `en`, `es`); `details.supported` |
| 422 | THEME_INVALID | The engine has no such theme |
| 429 | RATE_LIMITED | Too many requests |
| 429 | TOO_MANY_TASKS | The user already has 5 exports queued or running |
| 429 | AI_QUOTA_EXCEEDED | Monthly per-user AI quota reached (`details.limit`, `details.used`, in tokens) |
| 502 | ENGINE_UNAVAILABLE | Engine did not respond |
