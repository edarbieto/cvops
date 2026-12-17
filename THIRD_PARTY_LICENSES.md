# Third-Party Licenses

CVOps is licensed under the GNU Affero General Public License v3.0 (see `LICENSE`).
It builds on the third-party software listed below. Each entry keeps the original
copyright and permission notice as required by its license.

Direct dependencies of each app are declared in `apps/api/go.mod`,
`apps/engine/pyproject.toml` and `apps/web/package.json`. This file lists components
whose notices must be reproduced, plus any bundled assets (fonts, Typst packages).

## How the dependencies are checked

Every dependency each app ships is checked in CI against licenses compatible with the
AGPL-3.0 (MIT, ISC, Apache-2.0, BSD, MPL-2.0; LGPL-3.0, PSF-2.0, MIT-CMU/HPND and the
Unlicense for the engine's Python packages); a dependency outside them, or one whose
license cannot be told, fails the build. Run them with `make licenses`.

- **API** (`apps/api/cmd/licenses`): the Go modules compiled into `cvops-api`, from
  their license files. The API image ships their notices, and the Go standard
  library's, in `/usr/share/doc/cvops-api/THIRD_PARTY_NOTICES.txt`. Today: Apache-2.0
  (go-oidc, go-jose), BSD-3-Clause (google/uuid, golang.org/x/oauth2, sync, text, time)
  and MIT (pgx, pgpassfile, pgservicefile, puddle, goose, interpolate, multierr).
- **Engine** (`apps/engine/scripts/licenses.py`): the runtime Python packages
  (`pyproject.toml` dependencies and what they pull in, not dev tools), from their
  metadata. The engine image keeps each package's license files in its `*.dist-info`.
  Packages with notable terms are listed below (psycopg, pypdfium2, Pillow, rendercv and
  its fonts); the rest are MIT, BSD, Apache-2.0, ISC, PSF-2.0 or the Unlicense.
- **Web** (`apps/web/scripts/licenses.ts`): the packages bundled for the browser; the
  build fails on a license outside its list, and the About page shows every one with
  its full text.

## rendercv

- Source: https://github.com/rendercv/rendercv
- Used by: `apps/engine` (Python package) and the bundled rendercv Typst package
- License: MIT

```
MIT License

Copyright (c) 2023 to present Sina Atalay and individual contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## typst-fontawesome (`@preview/fontawesome` Typst package)

- Source: https://github.com/duskmoon314/typst-fontawesome
- Used by: vendored in `apps/engine/typst-packages/` (imported by the rendercv Typst package)
- License: MIT — full text in `apps/engine/typst-packages/preview/fontawesome/0.6.0/LICENSE`
- Copyright (c) 2023 duskmoon314 (Campbell He)

## typst.ts (`@myriaddreamin/typst.ts`, `typst-ts-web-compiler`, `typst-ts-renderer`)

- Source: https://github.com/Myriad-Dreamin/typst.ts
- Used by: `apps/web` (in-browser Typst compiler and renderer, shipped as WASM)
- License: Apache-2.0 — full text at https://www.apache.org/licenses/LICENSE-2.0 and in
  each package's `LICENSE` file
- Copyright 2023-2025 Myriad-Dreamin

## Fonts (`rendercv_fonts` Python package)

- Used by: `apps/engine` (PDF/PNG rendering) and served to browsers for the live preview
- License: SIL Open Font License 1.1 for most bundled families; each family folder in the
  installed package carries its own `OFL.txt` with the copyright notices of its authors.
  Exceptions: Font Awesome Free (`LICENSE.txt`: icons
  CC BY 4.0, fonts OFL 1.1), Roboto (Apache-2.0, `LICENSE.txt`), Ubuntu (Ubuntu Font
  Licence, `UFL.txt`), XCharter (notice in `README`), and Fontin, which the package ships
  without a license file. The web app serves these files next to the fonts and lists
  them on its About page

## Interface fonts: IBM Plex Sans and JetBrains Mono (`@fontsource/ibm-plex-sans`, `@fontsource/jetbrains-mono`)

- Source: https://github.com/IBM/plex and https://github.com/JetBrains/JetBrainsMono,
  packaged by https://github.com/fontsource/font-files
- Used by: `apps/web` (interface text and code; self-hosted, bundled with the web app)
- License: SIL Open Font License 1.1 — full text in each package's `LICENSE` file
- Copyright © 2017 IBM Corp., with Reserved Font Name "Plex"; Copyright 2020 The
  JetBrains Mono Project Authors

## Phosphor Icons (`@phosphor-icons/react`)

- Source: https://github.com/phosphor-icons/react
- Used by: `apps/web` (interface icons)
- License: MIT — full text in the package's `LICENSE` file
- Copyright (c) 2020 Phosphor Icons

## psycopg (`psycopg`, `psycopg-binary`)

- Source: https://github.com/psycopg/psycopg
- Used by: `apps/engine` (engine-worker connects to PostgreSQL), installed unmodified
- License: LGPL-3.0-only — full text in each installed package's `LICENSE.txt`
  (`site-packages/psycopg-*.dist-info/`, `site-packages/psycopg_binary-*.dist-info/`)
- Copyright (C) 2020 The Psycopg Team
- `psycopg-binary` bundles shared libraries under `site-packages/psycopg_binary.libs/`:
  libpq (PostgreSQL License), OpenSSL (Apache-2.0), MIT Kerberos (MIT), OpenLDAP
  (OpenLDAP Public License) and Cyrus SASL (BSD-style); their notices ship with the
  upstream sources of each library

## pypdfium2 and PDFium (`pypdfium2`)

- Source: https://github.com/pypdfium2-team/pypdfium2, https://pdfium.googlesource.com/pdfium/
- Used by: `apps/engine` (engine-worker reads uploaded PDFs for AI import), installed
  unmodified
- License: pypdfium2 is Apache-2.0 or BSD-3-Clause; the bundled PDFium binary is
  BSD-3-Clause and Apache-2.0 — texts in
  `site-packages/pypdfium2-*.dist-info/licenses/LICENSES/`
- PDFium bundles third-party libraries (FreeType, HarfBuzz, ICU, libjpeg-turbo,
  libpng, OpenJPEG, LittleCMS, zlib and others); their notices ship in
  `site-packages/pypdfium2-*.dist-info/licenses/BUILD_LICENSES/`

## Pillow (`pillow`)

- Source: https://github.com/python-pillow/Pillow
- Used by: `apps/engine` (engine-worker reads uploaded images and re-encodes page images
  for AI import), installed unmodified
- License: MIT-CMU (HPND) — full text in `site-packages/pillow-*.dist-info/licenses/LICENSE`
- Copyright © 1997-2011 by Secret Labs AB; © 1995-2011 by Fredrik Lundh and
  contributors; © 2010 by Jeffrey 'Alex' Clark and contributors
- The wheel bundles shared libraries under `site-packages/pillow.libs/` (libjpeg,
  libpng, libwebp, FreeType, HarfBuzz, LittleCMS, OpenJPEG, zlib and others); their
  notices are part of the same `LICENSE` file
