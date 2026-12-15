# ADR-012: Interface language of the web app (i18n)

- Status: **Accepted**
- Date: 2026-12-15
- Deciders: Project maintainer

## Context and Problem Statement

The web app's interface is English-only, with about 250 strings written inline in the
screens: labels, dialogs, toasts, empty states, errors. Plurals are built by hand
(`view${n === 1 ? '' : 's'}`), and dates and relative times already follow the browser's
language (`Intl` with an `undefined` locale), so a Spanish browser shows "hace 2 horas"
inside an English interface. M4.1 adds Spanish next to English, with room for the other
CV languages (de, fr, pt, it) later. How are interface strings stored, looked up,
pluralized and checked, and how is the language chosen?

This is about the interface only. CV content and its translations are ADR-007.

### Decision drivers

- A missing or misspelled message must fail the build, not show a raw key at runtime
- Correct plurals for each language (Spanish has `one`, `many` and `other`)
- Switch the language without a reload
- Few dependencies and no build step of its own: the web build is plain Vite with the
  React plugin (ADR-002)
- One maintainer, two languages now, six at most: no translation platform
- API errors shown in the user's language without changing the API

## Considered Options

| Option | Description |
|--------|-------------|
| A | A small in-house layer: catalogues are TypeScript modules typed by the English one; messages with values are functions; plurals and formats through `Intl` |
| B | i18next + react-i18next: JSON catalogues, string keys, `_one`/`_other` plural suffixes |
| C | FormatJS (react-intl): ICU MessageFormat strings, extraction and compile CLI |
| D | Lingui: ICU messages written in place through macros, extraction CLI |

## Decision Outcome

Chosen option: **A**, because the TypeScript compiler then checks every key and every
message's parameters in every language at no runtime or dependency cost, which the
other options only approach with extra tooling.

**Catalogues** (`apps/web/src/i18n/`)
- `en.ts` is the source: a nested object grouped by screen (`cvList`, `editor`,
  `history`, `share`, `applications`, `account`, `login`, `viewer`, `dialogs`, `errors`,
  `common`). Plain messages are strings; a message with values is a function, e.g.
  `versions: (n: number) => plural(n, { one: '# version', other: '# versions' })`.
- `es.ts` is typed `Messages` (the shape of `en.ts`): a missing key, an extra key or a
  function with other parameters is a type error, so `make lint` fails.
- `plural(n, forms)` picks the form with `Intl.PluralRules` for the current language,
  falls back to `other`, and replaces `#` with the number formatted for that language.
- English is bundled; other languages are lazy chunks (`import('./es')`), loaded before
  the switch so the screen never shows a mix.

**Lookup**
- An `I18nProvider` holds the language and its catalogue; `useT()` returns the
  catalogue, read as `t.history.restore` or `t.cvList.count(n)`. Code outside React
  (e.g. `editor/diagnostics.ts`) receives `t` as an argument.
- Interpolated parts that need markup (a bold name, a link) are messages that return
  pieces the screen places, not HTML strings.

**Formats**
- Dates, relative times, numbers and language names go through `Intl` with the
  interface language (`ui/time.ts` takes it instead of `undefined`); language names come
  from `Intl.DisplayNames`, so `fr` reads "Francés" in Spanish. Formatters are cached per
  language.
- `<html lang>` follows the interface language.

**API errors**
- The API keeps returning `error.code` and an English `message` (for logs, curl and
  tests). The web app shows `t.errors[code]` when the catalogue has it, else a generic
  message in the user's language with the code. The error codes in
  `docs/contracts/api.md` are the list to cover.
- Login errors are already codes in `/login?error=<code>`: same mapping.
- rendercv diagnostics (validation messages from the engine) stay as they come, in
  English: they quote rendercv fields and are matched to YAML paths.

**Choosing the language**
- Supported: `en`, `es`. The first match of `navigator.languages` wins on a first visit;
  otherwise English.
- Signed in: a picker on the account page stores the choice in a new nullable column
  `users.ui_locale` (additive migration; `null` follows the browser), exposed by
  `GET /me` and set with `PATCH /me {ui_locale}`. Contracts change with that commit.
- The login page and the public share viewer follow the browser (no account there).

**Checks**
- Missing keys and parameter mismatches: the type check (`make lint`).
- Unused keys: a small script lists every catalogue path not referenced in `src/`
  and fails CI (`make lint-web`).
- Strings left in English: a dev-only pseudo-language (`?lang=xx`, not shipped) that
  wraps every message as `⟦…⟧`, so any unwrapped text on screen is a literal still to
  extract.

### Positive consequences

- No new runtime dependency; the English catalogue is a few kilobytes and `es` loads
  only when used.
- Renaming or removing a message is a compile error everywhere it is used, in every
  language.
- Plurals and dates are right for each language, and dates stop mixing languages.

### Negative consequences

- Catalogues are code, not JSON or `.po` files: a translator needs to edit TypeScript,
  and translation platforms cannot import them without a converter.
- Grammar beyond plurals (gender, select) is written as code inside the message
  function instead of ICU syntax.
- The unused-key script and the pseudo-language are ours to maintain.

### Revisit trigger

Outside translators or a translation platform join, or the app grows past six
languages: move the catalogues to ICU (FormatJS or Lingui), keeping the keys.

## Pros and Cons of the Options

### A — In-house typed catalogues

- Good, because the compiler checks keys and parameters in every language.
- Good, because no dependency, no build plugin, lazy languages are a dynamic import.
- Bad, because catalogues are TypeScript and the checks beyond types are our own.

### B — i18next + react-i18next

- Good, because widely used, JSON catalogues, plugins for detection and loading.
- Bad, because keys are strings: typing them needs declaration merging, and parameters
  are not checked per language; about 20 KB gzipped of runtime.

### C — FormatJS (react-intl)

- Good, because ICU MessageFormat is the standard, translators and platforms know it.
- Bad, because messages are parsed at runtime unless precompiled with its CLI, and
  parameters are not type-checked; about 18 KB gzipped.

### D — Lingui

- Good, because messages stay in place in the code, ICU, small runtime.
- Bad, because it needs a macro transform (a Babel or SWC plugin) added to the build,
  and an extraction step joins every change.

## Links

- [ADR-002](002-stack.md)
- [ADR-007](007-translations-of-saved-versions.md) (CV content, not the interface)
- [api.md — Error codes](../contracts/api.md#error-codes)
- [ROADMAP — M4.1](../roadmap/ROADMAP.md)
