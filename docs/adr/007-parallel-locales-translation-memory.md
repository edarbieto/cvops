# ADR-007: Parallel locales with a translation memory

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

A CV can exist in several languages (e.g. EN and ES). Users want them to move forward
together: when the English CV gets a new version, the Spanish one should follow through
assisted translation — without losing corrections the user made by hand in Spanish.
How are locales modeled and how are manual corrections preserved?

### Decision drivers

- One history per CV, not one per language
- Manual corrections in secondary locales must survive re-translation
- Minimize translation provider usage (free-tier quotas)
- Detecting "what was edited by hand" must be cheap and reliable

## Considered Options

| Option | Description |
|--------|-------------|
| A | Versions span all locales; primary locale is the source of truth; secondary locales may only change text leaves; a per-CV translation memory keyed by source-text hash |
| B | Independent CVs per locale linked by a group id, translated wholesale on demand |
| C | Versions span all locales; re-translate the whole document every time |

## Decision Outcome

Chosen option: **A**.

**Model**
- `cvs.primary_locale` + `cv_locales` list. A version N has one content row per locale.
- **Structural invariant:** secondary locales mirror the primary's structure (sections,
  entries, order, non-text fields). Only *translatable text leaves* may differ. The engine
  defines translatable leaves from rendercv's schema (e.g. summaries, highlights, positions,
  degrees, labels) and excludes dates, URLs, emails, phones and identifiers. Structural
  edits are only possible in the primary locale; the editor locks them in secondary locales
  and the engine rejects violating saves (`422 LOCALE_STRUCTURE_MISMATCH`).
- Because structure is identical, every secondary leaf maps 1:1 to the primary leaf at the
  same YAML path.
- **Leaf map (engine `locales.py`, rendercv 2.8).** Translatable: `cv.headline`, section
  titles, text entries, and the entry fields `position`, `degree`, `area`, `name`,
  `summary`, `highlights[]`, `bullet`, `number`, `reversed_number`, `label`, `details`.
  Copied from the primary: everything else in `cv` (name, location, contact details,
  social networks, company, institution, publication title/authors/journal, dates, URLs)
  and `design`. The top-level `locale` and `settings` keys are per language and never
  compared. Paths address sections by position (`cv.sections[1].entries[0].highlights[2]`),
  because a rendercv section key is its visible title and may be translated.

**Translation memory** (`translation_memory`, unique on `cv_id, locale, source_hash`):
`source_hash = sha256(normalized primary text)` → `target_text`, `origin` (`machine|manual`).

**Saving a version in the primary locale** (version N):
1. Primary content stored as `origin=manual`.
2. For each secondary locale, a content row is created with `translation_status=pending`
   and a `translate` task is enqueued in the same transaction.
3. The worker walks the primary document's translatable leaves:
   - memory hit → reuse `target_text` (this is where manual corrections survive);
   - memory miss → collected and sent to the provider in one batch;
   - non-translatable leaves are copied from the primary;
   - rendercv's locale settings (month names, phrases) are set for the target language.
4. If a leaf's source changed **and** the previous version's leaf at that path had
   `origin=manual`, its path is added to `needs_review` so the UI highlights it.
5. Content row becomes `translation_status=done` (`origin=machine` for the row, with
   per-path origins in `leaf_origins`).

**Adding a locale** creates its draft as a copy of the latest primary content and, when a
version exists, translates that version. A translation updates the locale's draft only
while the draft holds no unsaved work (untouched since the locale was added, or equal to
an older version's content), so machine output never overwrites hand edits.

**Saving a version in a secondary locale** (version N+1):
- Engine validates the structural invariant against the primary content of the latest
  version (version N), which is the primary content version N+1 carries.
- For every translatable leaf whose text differs from the primary source, the memory entry
  for the source hash is upserted with `origin=manual` when its stored text differs. A
  machine translation saved unchanged therefore stays `machine`; a leaf left identical to
  the source is not recorded.
- Other locales are carried over unchanged (`origin=carried`). No back-translation.

Detecting manual edits therefore never requires tracking keystrokes: it is a comparison
of the saved text against the memory, made possible by the structural invariant.

### Positive consequences

- Only changed text reaches the provider (low cost, quota-friendly).
- Manual corrections persist across versions, even when entries are reordered (keyed by
  source hash, not by path).
- Users see exactly which translated fields need a human look.

### Negative consequences

- Users cannot add a locale-specific section in a secondary locale (accepted: such content
  belongs in the primary or in a separate CV).
- The translatable-leaf map is coupled to rendercv's schema; covered by fixtures per
  rendercv upgrade.
- Same source sentence used in two places gets the same translation (acceptable for CVs).

### Revisit trigger

Users repeatedly need locale-specific structure, or rendercv schema churn makes the leaf
map costly to maintain.

## Pros and Cons of the Options

### A — Parallel versions + translation memory

- Good, because it matches "languages advance together" and preserves manual work.
- Bad, because of the structural restriction on secondary locales.

### B — Independent CVs per locale

- Good, because total freedom per language.
- Bad, because histories diverge, and "translate again" overwrites manual fixes.

### C — Whole-document re-translation

- Good, because simplest worker.
- Bad, because it destroys manual corrections and burns provider quota.

## Links

- [ADR-008](008-translation-providers.md)
- [db-schema.md — cv_version_contents, translation_memory](../contracts/db-schema.md)
