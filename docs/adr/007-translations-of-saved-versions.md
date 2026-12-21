# ADR-007: Translations of saved versions

- Status: **Accepted**
- Date: 2026-12-09
- Deciders: Project maintainer

## Context and Problem Statement

A CV is often needed in several languages (e.g. EN and ES). Machine translation with a
language model takes about a minute per CV and is never real-time, and users want to
fix translations freely, by hand. How are languages modeled, and when is a CV
translated?

### Decision drivers

- One history per CV, not one per language
- Translation is an explicit service the user asks for, never a side effect of saving
- A translation is the user's document: free to edit, no locked parts
- Simple to explain and to maintain for a solo maintainer

## Considered Options

| Option | Description |
|--------|-------------|
| A | Translations hang off saved versions: `cv -< cv_version -< cv_version_contents`; each made on request (machine or by hand), then edited freely and saved explicitly |
| B | Parallel languages that move together: every save of the base translates every other language; translations may only change text, and a translation memory keeps manual fixes |
| C | Independent CVs per language linked by a group id |

## Decision Outcome

Chosen option: **A**.

**Model**
- A CV has one **base language** (`cvs.primary_locale`), one of the supported languages:
  `en`, `es`, `de`, `fr`, `pt`, `it` (a CHECK constraint, the API and the web app share
  the list). It has **one draft** (the stash, ADR-006), in that language.
- **Saving a version** stores the draft as the version's base content (the
  `cv_version_contents` row in the base language, reported as `origin = 'base'`; it
  changes only when the version is overwritten, ADR-006). Nothing is translated.
- A version holds **zero or more translations**: further `cv_version_contents` rows, one
  per language other than the base. They are only made from saved versions, never from
  the draft.
- A translation is created on request, per version and language:
  - `machine`: the row starts `pending` and a `translate` task is enqueued (ADR-003); the
    worker translates the whole base content (ADR-008) and marks it `done` (or `failed`).
    It counts against the per-user monthly quota.
  - `copy`: the row starts as a copy of the base content (`origin = 'manual'`), for the
    user to translate by hand. Free.
  An existing translation is only overwritten when the request says `replace: true`.
- **Editing**: the user opens a version, picks a language and edits its translation
  freely (any structure, any field). There is no draft for translations: the user must
  save, and saving replaces the content in place after the engine validates it as a CV.
  A `revision` counter gives optimistic concurrency (`409 TRANSLATION_CONFLICT`).
- A translation sent with a job application can still be edited (2026-12-21; it was
  frozen before): a CV is often polished between interviews, and the application shows
  the new text. One used by an application or by a share link pinned to that version
  cannot be deleted.
- When the version is overwritten (ADR-006), its translations stay and are marked
  `outdated`; translating again, starting over as a copy or saving by hand clears it.
- Exports, share links and job descriptions keep addressing (version, language), which
  now means the base content or one translation. `content_sha256` follows each edit, so
  cached artifacts of an older text are not reused.

**What the machine translation touches** (engine `locales.py`, rendercv 2.8):
`cv.headline`, section titles, text entries, and the entry fields `position`, `degree`,
`area`, `name`, `summary`, `highlights[]`, `bullet`, `number`, `reversed_number`,
`label`, `details`. Everything else (name, contact details, company, institution,
publication titles, dates, URLs, `design`, `settings`) is kept as is, and `locale` is
set to the target language. This map only decides what is sent to the provider; it
locks nothing.

### Positive consequences

- Saving is fast and free; translation cost and time are spent only when asked for.
- No hidden rules: a translation is a normal CV document the user owns.
- Little machinery: no translation memory, no structural rules, no review flags, no
  per-language drafts.

### Negative consequences

- A new version starts without translations; carrying a translation forward means
  translating the new version again (machine) or redoing the edits (manual).
- Manual corrections are not reused across versions.
- Editing a translation changes what an existing share link shows (by design, like a
  correction); applications are protected by the freeze.

### Revisit trigger

Users repeatedly retranslate unchanged text across versions (consider copying the
previous version's translation as a starting point, or a cache of machine output), or
ask for drafts of translations.

## Pros and Cons of the Options

### A — Translations of saved versions

- Good, because explicit, simple and free to edit.
- Bad, because nothing carries over between versions.

### B — Parallel languages with a translation memory

- Good, because languages move together and manual fixes survive.
- Bad, because structural locks, hidden memory and automatic cost on every save.

### C — Independent CVs per language

- Good, because total freedom.
- Bad, because histories diverge and job applications lose the link between languages.

## Links

- [ADR-003](003-postgres-task-queue.md)
- [ADR-006](006-versioning-drafts-and-snapshots.md)
- [ADR-008](008-translation-providers.md)
- [db-schema.md — cv_version_contents](../contracts/db-schema.md)
