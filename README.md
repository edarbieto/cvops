# CVOps

Self-hosted CV editor with git-like version history, translations of each version and
job-application tracking, with optional AI help to import, translate and tailor a CV.
Built on the open-source [rendercv](https://github.com/rendercv/rendercv) engine.

> Status: release candidate (`v1.0.0-rc`). Images on GHCR; see the
> [roadmap](docs/roadmap/ROADMAP.md) for what is left before 1.0.

![The editor: YAML on the left, the live preview on the right](docs/images/editor.webp)

## Features

- **Editor with live preview**: YAML with completion and checks, or a form, rendered as
  you type in the browser
- **Versions** with messages, side-by-side or one-column diffs, restore, delete, and an
  auto-saved draft
- **Translations** of each saved version, by machine on request or by hand, edited freely
  and kept apart from the base
- **Applications**: each job linked to the exact CV version and language you sent, with
  its status
- **AI help** (optional, any OpenAI-compatible provider):
  - import a CV from a PDF or an image
  - tailor a version to a job offer, with a match score and the requirements your CV
    does not show yet
  - tailor it to your own instruction ("shorter", "focus on leadership")
  - every change is a diff you review before it becomes a new version
- **Export** to PDF, PNG, Typst, Markdown and HTML; **public share links** that follow a
  version or the latest one
- **Your data**: download all of it, or delete your account
- English and Spanish interface; works on phones and installs as an app
- **One-command self-hosting** with docker compose

| | |
|---|---|
| ![Comparing two versions](docs/images/history.webp) | ![A Spanish translation of a version](docs/images/translation.webp) |
| Comparing two versions | A translation, side by side with its preview |
| ![Tailoring a CV to a job offer](docs/images/tailor.webp) | ![Applications and the CV version each one got](docs/images/applications.webp) |
| Tailoring to a job offer: the match and the changes to review | Applications and the version each one got |

<p align="center"><img src="docs/images/phone.webp" alt="The form editor and the preview on a phone" width="520"></p>

The CV in these screenshots belongs to a fictional person.

## Running an instance

Docker compose with two images from GHCR, behind your reverse proxy: see
[docs/OPERATING.md](docs/OPERATING.md).

## Repository layout

```
apps/api      Go API (auth, data, realtime, serves the web app)
apps/web      React single-page app
apps/engine   Python rendering and background worker
deploy/       docker compose and configuration examples
docs/         architecture, decisions, contracts, roadmap
```

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [docs/roadmap/ROADMAP.md](docs/roadmap/ROADMAP.md).

## Development

Requirements: Docker. For running checks outside containers: Go 1.26+, Node 24+ with
pnpm, Python 3.12+ with uv.

```sh
make dev        # web http://localhost:5173 · api :18080 · postgres :55432, hot reload
make dev-down   # stop (make dev-reset also deletes the database)
make lint test  # checks for all apps
```

Optional settings for the dev stack go in `deploy/.env` (not committed), e.g.
`DEV_ALLOWED_HOSTS=myhost` to open the web app from another machine by host name, or
`DEV_DATABASE=name` to run the stack against another database in the same Postgres.

## License

[AGPL-3.0](LICENSE). Third-party notices in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
