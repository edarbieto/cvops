# Dependencies

> Status: v2 — Last updated: 2026-12-16

## Routine updates

Dependabot (`.github/dependabot.yml`) opens one pull request a week per ecosystem: the web
app (npm), the API (Go modules), the engine (uv) and the CI actions. Merge one when CI
passes; for a major version, read its changelog first.

Base images (`python:3.12-slim`, `golang:1.26`, `node:24-slim`, `postgres:17-alpine`)
name a minor version and get its patches on every build. Moving to a new minor version
is a deliberate change, made by hand.

## Licenses

The web build (`apps/web/scripts/licenses.ts`) follows the production dependencies of
`apps/web/package.json` and writes `third-party-licenses.json`, which the About page
lists with each license text. It fails, and with it CI, when a package's license is not
in its allowlist (MIT, ISC, Apache-2.0, BSD-2/3-Clause, 0BSD, OFL-1.1) or a package ships
no license file. A package under a standard license without its own file gets the text
from `apps/web/scripts/license-texts/`; any other license needs a decision before the
dependency comes in. Typst packages and fonts reach the About page through the asset
manifest; server components are listed in `THIRD_PARTY_LICENSES.md`.

## Rendering stack, by hand

These packages decide how a CV looks, so they are left out of Dependabot and moved
together:

| Where | Package | Pinned in |
|-------|---------|-----------|
| Engine | `rendercv[full]` (brings `typst` and `rendercv-fonts`) | `apps/engine/pyproject.toml`, exactly |
| Engine | Typst packages `@preview/rendercv`, `@preview/fontawesome` | `apps/engine/typst-packages/` (vendored) |
| Browser | `@myriaddreamin/typst.ts` and its compiler and renderer | `apps/web/package.json`, exactly |

The typst.ts compiler must target the same Typst version as rendercv (ADR-004), or the
live preview and the exported PDF differ.

### Upgrade checklist

1. Read rendercv's changelog between the two versions: schema changes (renamed or
   removed fields), new themes, the Typst version it targets.
2. Bump `rendercv[full]==X.Y` in `apps/engine/pyproject.toml` and run `uv lock`.
3. Refresh `apps/engine/typst-packages/` from the new rendercv (see its README); the
   engine tests fail if a bundled package changed and was not refreshed.
4. If rendercv targets a new Typst version, bump the three `@myriaddreamin/*` packages to
   the release that compiles it.
5. Run every test suite (`make test`), then by hand:
   - every theme's sample renders the same in the live preview and in the exported PDF;
   - a CV saved under the old version still opens, previews and exports;
   - the editor suggests the new fields (the schema follows the engine by itself).
6. If the schema changed, note what users must edit in their CVs in the release notes.
   Saved versions keep the `engine_version` they were validated with (ADR-006).
