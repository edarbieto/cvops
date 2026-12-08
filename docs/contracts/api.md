# API Contract — CVOps

> Source of truth for the public API surface. During the MVP this file is the spec;
> an OpenAPI 3.1 document is planned post-MVP.
> Status: v1 (M0) — Last updated: 2026-12-01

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
- Rate limits: `429 RATE_LIMITED` with `Retry-After`.

## Endpoints

### Instance

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/instance | `{providers[], signup_mode, version, translation: {enabled}}`; later also the source URL | public |
| GET | /api/v1/schema | rendercv JSON schema (proxied from engine, cached) | user |
| GET | /healthz | Liveness/readiness | public |

### Auth

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/auth/{provider}/login | Start login (`google`, `github`); redirects to IdP | public |
| GET | /api/v1/auth/{provider}/callback | IdP callback; creates session; redirects to SPA | public |
| POST | /api/v1/auth/{provider}/link | Link another provider to the current user (not implemented yet) | user |
| POST | /api/v1/auth/logout | Delete current session | user |
| GET | /api/v1/me | Current user + linked identities | user |
| DELETE | /api/v1/me | Delete account and all data | user |
| GET | /api/v1/me/export | Download all user data (ZIP of YAML + JSON metadata) | user |

### CVs

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/cvs | `{items: Cv[]}`; active first, then archived; most recently edited first | owner |
| POST | /api/v1/cvs | Create CV `{title, primary_locale, content?}` → `201 Cv`; without `content` the draft starts from the engine's sample in that language | owner |
| POST | /api/v1/cvs/import | Create CV from an uploaded rendercv YAML `{title, primary_locale, content}` → `201 {cv, valid, diagnostics[]}`; a leading BOM is dropped and line endings become LF; the engine validates it, and invalid content is still imported as the draft so it can be fixed in the editor (`502 ENGINE_UNAVAILABLE` creates nothing) | owner |
| GET | /api/v1/cvs/{cvId} | CV detail | owner |
| PATCH | /api/v1/cvs/{cvId} | `{title?, archived?}` → `Cv` | owner |
| DELETE | /api/v1/cvs/{cvId} | Delete CV with all versions, links, JDs | owner |
| POST | /api/v1/cvs/{cvId}/locales | Add locale `{locale}` → `201 {cv, tasks[]}`; its draft starts as a copy of the latest version's primary content (or of the primary draft before the first version); with translation enabled and a version saved, that version is translated (`tasks`: `[{id, locale}]`) and the untouched draft follows it. `409 LOCALE_EXISTS`, `422 LOCALE_INVALID`, `429 TRANSLATION_QUOTA_EXCEEDED` | owner |
| DELETE | /api/v1/cvs/{cvId}/locales/{locale} | Remove a secondary locale and its draft → `204`; saved versions keep their content in it. The primary locale is `422 LOCALE_INVALID`, an unknown one `404 LOCALE_NOT_FOUND` | owner |

`Cv`: `{id, title, primary_locale, locales[] (primary first), archived_at, created_at, updated_at, latest_version}`.
Titles are 1-200 characters (`422 TITLE_INVALID`); locales are BCP 47 tags of the form
`xx`, `xx-YY` or `xx-999` (`422 LOCALE_INVALID`). A CV owned by another user, or a
malformed ID, is `404 CV_NOT_FOUND`.

### Drafts and versions

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| GET | /api/v1/cvs/{cvId}/drafts/{locale} | `Draft` | owner |
| PUT | /api/v1/cvs/{cvId}/drafts/{locale} | Autosave `{content, if_revision}` → `Draft`; `409 DRAFT_CONFLICT` with `details.revision` when stale | owner |
| DELETE | /api/v1/cvs/{cvId}/drafts/{locale}?if_revision=N | Discard draft: reset to its base version → `Draft` | owner |
| GET | /api/v1/cvs/{cvId}/versions | List versions (number, message, committed_locale, per locale: `translation_status` and `same_as_draft`, true when the saved draft equals that content; `applications`: job descriptions sent with that version) | owner |
| POST | /api/v1/cvs/{cvId}/versions | Save version from draft `{locale, message, if_revision}` → `201 {number, tasks[]}`; the draft must be valid (`422 CV_INVALID`) and changed (`409 VERSION_NOTHING_TO_SAVE`). From a secondary locale (ADR-007): a primary version must exist (`409 NO_BASE_VERSION`), the draft must keep the structure of the latest version's primary content (`422 LOCALE_STRUCTURE_MISMATCH` with `details.diagnostics`), the other locales' finished content is carried over, and changed translations are recorded as manual in the translation memory; `409 VERSION_CONFLICT` when another version was saved meanwhile. From the primary locale with translation enabled, every secondary locale of the new version starts `pending` and gets a translate task in the same transaction (`tasks`: `[{id, locale}]`); with translation disabled the new version holds only the primary | owner |
| GET | /api/v1/cvs/{cvId}/versions/{n} | Version metadata + per-locale status, `needs_review` | owner |
| GET | /api/v1/cvs/{cvId}/versions/{n}/content/{locale} | `{content}` of one locale | owner |
| POST | /api/v1/cvs/{cvId}/versions/{n}/restore | Copy version content into the draft `{locale, if_revision}` → `Draft`; the base stays the latest version, so the restore is an unsaved change | owner |
| POST | /api/v1/cvs/{cvId}/versions/{n}/translations/{locale}/retry | Re-enqueue a `failed` translation → `202 {task: {id, locale}}`; `409 TRANSLATION_NOT_FAILED` otherwise, `409 TRANSLATION_DISABLED`, `429 TRANSLATION_QUOTA_EXCEEDED` | owner |
| POST | /api/v1/cvs/{cvId}/versions/{n}/translations/{locale}/review | Mark `needs_review` paths as reviewed `{paths[]}` → `{needs_review}` (the paths still flagged) | owner |

`Draft`: `{locale, content, revision, base_version, dirty, updated_at}`. `revision` starts at
1 and grows on every save; it is the optimistic-concurrency token. Drafts are stored as
typed, valid or not (max 256 KB).

Saving a version keeps the draft content and makes the new version its base (`dirty` becomes
false). `Version`: `{number, message, committed_locale, engine_version, created_at, locales[]}`.

Diffs are computed client-side from two content responses (ADR-006).

### Rendering

| Method | Path | Purpose | Auth |
|--------|------|---------|------|
| POST | /api/v1/render/typst | `{content, seq}` → `{typst, diagnostics[], seq}`; proxied to engine; rate-limited | user |
| POST | /api/v1/render/validate | `{content}` → `{valid, diagnostics[]}` | user |
| GET | /api/v1/assets/typst/manifest | `{engine_version, packages[], fonts{family: files[]}, icon_family, base_url}` (`no-cache`) | public |
| GET | /api/v1/assets/typst/{engine_version}/{packages\|fonts}/… | Typst package files and font files listed in the manifest (`immutable`, 1 year); other versions `404` | public |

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
| POST | /api/v1/exports | `{cv_id, version: n\|"draft", locale, format: pdf\|png\|typst\|markdown\|html}` → `200 {task_id, artifact}` if an identical export is cached, else `202 {task_id}`; the CV is validated first (`422 CV_INVALID`) | owner |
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
| POST | /internal/validate | `{content, primary_content?}` → `{valid, diagnostics[], engine_version, structure?}`; when `primary_content` is given and `content` is valid, `structure` is `{valid, diagnostics[], translations[]}`: the locale structural invariant (ADR-007) and, when it holds, every translatable leaf whose text differs from the primary as `{path, source_text, source_hash, text}` (`source_hash`: hex SHA-256 of the NFC, whitespace-collapsed source); `413` when either content is over 256 KB |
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
```

Task results (`tasks.result`): export `{"artifact_id": "…"}`; translate
`{"chars", "hits", "misses"}`, where `chars` (characters sent to the provider) is what the
monthly quota sums. A translate task that fails leaves the content row `failed`; its
`tasks.error` starts with `TRANSLATION_QUOTA_EXCEEDED:` when the quota stopped it.

## Error codes

| HTTP | error.code | Meaning |
|------|------------|---------|
| 400 | REQUEST_INVALID | Malformed body or parameters |
| 403 | FORBIDDEN | Also: unsafe method without a matching `Origin` header |
| 401 | AUTH_REQUIRED | No valid session |
| 403 | SIGNUP_NOT_ALLOWED | Identity not allowed by instance signup mode |
| 404 | NOT_FOUND, CV_NOT_FOUND, DRAFT_NOT_FOUND, VERSION_NOT_FOUND, LOCALE_NOT_FOUND, JOB_DESCRIPTION_NOT_FOUND | Resource does not exist or belongs to another user (never 403, so IDs leak nothing) |
| 409 | DRAFT_CONFLICT | Draft changed since `if_revision` |
| 409 | VERSION_NOTHING_TO_SAVE | Draft identical to base version |
| 409 | NO_BASE_VERSION | Discard requested before the first version, or a secondary-locale save before the first primary version |
| 409 | VERSION_CONFLICT | Another version was saved while a secondary-locale save was checked; retry |
| 409 | CONTENT_PENDING | Version content of a locale still being translated |
| 409 | LOCALE_EXISTS | The CV already has that locale |
| 409 | TRANSLATION_NOT_FAILED, TRANSLATION_DISABLED | Retry of a translation that has not failed, or on an instance with `TRANSLATION_PROVIDER=none` |
| 413 | CONTENT_TOO_LARGE | YAML exceeds 256 KB |
| 422 | CV_INVALID | rendercv validation failed; `details.diagnostics[]` |
| 422 | TITLE_INVALID, LOCALE_INVALID, MESSAGE_INVALID | Field out of range |
| 422 | FORMAT_INVALID | Export format not one of pdf, png, typst, markdown, html |
| 422 | LOCALE_STRUCTURE_MISMATCH | Secondary-locale save changes structure |
| 422 | LOCALE_UNSUPPORTED | Reserved. A locale the provider does not support is accepted and its translate task fails with that reason |
| 429 | RATE_LIMITED | Too many requests |
| 429 | TRANSLATION_QUOTA_EXCEEDED | Monthly per-user translation quota reached |
| 502 | ENGINE_UNAVAILABLE | Engine did not respond |
