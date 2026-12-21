# ADR-006: Versioning — full snapshots, drafts and client-side diff

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

Users want git-like history for each CV: explicit versions they save on purpose, a place
where unsaved work survives (a "stash"), and a git-style diff between any two points.
Everything lives in the database — no git repositories on disk. How are versions stored
and diffed?

### Decision drivers

- CV YAML is small (typically 5-20 KB)
- Diffs must be readable as YAML text, like `git diff`
- Unsaved work must never be lost
- Simplicity over storage efficiency

## Considered Options

| Option | Description |
|--------|-------------|
| A | Full YAML snapshot per version + one mutable draft per CV; diff computed in the browser |
| B | Store deltas/patches between versions; reconstruct on read |
| C | Embedded git (libgit2/go-git) on disk or in a blob store |

## Decision Outcome

Chosen option: **A**.

- `cv_drafts` (one row per CV, in its base language): the stash. Upserted on the
  editor's debounce; records `base_version_id` so the UI can show "N unsaved changes
  since vN". (Until 2026-12-09 there was one draft per CV and locale; see ADR-007.)
- **Save version** commits the draft: creates `cv_versions` row N (monotonic per CV,
  with message and `committed_locale`, the base language) and its base
  `cv_version_contents` row. Translations are added to a version later, on request
  (ADR-007). The draft is then reset to match version N.
- Content is stored as **YAML text**, comments and ordering preserved; saved texts are in
  one canonical layout, applied by the server (see "Canonical YAML layout" below). The
  form view never rewrites the file: each edit splices only the value, entry or list
  item it changed (using the `yaml` library's source ranges), and every other character
  stays byte for byte.
- Each version records the `engine_version` (pinned rendercv version) that validated it,
  to handle upstream schema changes. Versions were immutable until 2026-12-21; now a
  version can be **overwritten** with the draft: its base content and message change, its
  number stays, and so do its translations (marked outdated until translated again or
  saved by hand), job applications and share links, which show the new content. The use
  case is a CV already sent that must be polished between interviews; keeping a new number
  would break the link to the application. The previous content is not kept: to keep it,
  save a new version instead.
- A version can be deleted (2026-12-17). Its job applications keep their status and job description but
  lose the link (after the user confirms), share links pinned to it are deleted, and its
  number is never given again.
- **Diff** is computed client-side with `@codemirror/merge` (unified and side-by-side),
  between any two versions (base content or the same translation), or between the draft
  and its base version.
  The API only serves contents.
- **The draft is a workbench tied to one version** (2026-12-21): `base_version_id` is the
  version it holds and is compared with, and `new_version` says whether saving makes a new
  version. Restoring version N copies its content into the draft and ties the draft to N
  (no changes yet); saving then defaults to overwriting N, with "save as a new version" as
  the alternative. "New version" copies the latest version into the draft with
  `new_version` set: saving makes the next number. Saving either way ties the draft to the
  version saved. A draft whose version is deleted is tied to the newest version left as a
  new version. The editor shows which: "V3" (no changes), "Draft of V3", or "New version".
  History is never rewritten by a restore. Until 2026-12-21 a restore kept the latest
  version as the base and always saved a new version.
- Conflict on concurrent tabs: draft `PUT` carries the last seen `revision` (a counter, immune to clock precision); a mismatch
  returns `409 DRAFT_CONFLICT` and the UI offers to reload or overwrite.

### Positive consequences

- Trivial reads, no reconstruction; storage at 1000 users × ~50 versions × 2 locales
  × 15 KB ≈ 1.5 GB worst case, fine (and Postgres TOAST compresses text).
- Diff UI reuses the editor component.

### Canonical YAML layout (2026-12-15, server-side since 2026-12-17)

The draft is compared with its version byte for byte, so a draft edited back to the same
data must not look changed because of layout. There is one layout, and one formatter: the
engine's (`canonical.py`, ruamel round-trip: comments, order and quoting kept, no line
wrapping, two-space mappings, sequences indented under their key). The API applies it to
every text it saves (a version, and the draft with it; an edited translation; an import;
a CV created with content; an applied tailoring), in the same engine call that validates
it, and the engine writes machine translations, AI imports and tailorings in it. A draft
differing from its version only in layout is formatted instead of saved as a new version.

The browser never formats: the draft is stored as typed (formatting while typing would
move the cursor), the form splices only what it changes, and the YAML pane's Format
button asks the API (`POST /format`). After a save the editor takes the server's text as
an undoable edit. The formatter is idempotent; text with syntax errors is left as is.

Until 2026-12-17 the web app formatted with the `yaml` library (`lineWidth: 0`); its
output is the same as the engine's except for spaces inside flow lists (`[ "a" ]` became
`["a"]`), so a CV with such a list shows that one line changed in its next version.

### Negative consequences

- Redundant storage across versions (accepted, see above).
- No branching/merging (not a requirement).

### Revisit trigger

Database growth beyond a few GB from version contents, or a need for branches.

## Pros and Cons of the Options

### A — Snapshots

- Good, because simplest possible model and fast reads.
- Bad, because of redundant storage.

### B — Deltas

- Good, because compact.
- Bad, because reconstruction logic and corruption risk for negligible savings.

### C — Embedded git

- Good, because real git semantics.
- Bad, because explicitly unwanted: files on disk, backup complexity, a second source of truth.

## Links

- [ADR-007](007-translations-of-saved-versions.md)
- [api.md — Drafts and versions](../contracts/api.md#drafts-and-versions)
