# CVOps

Self-hosted CV editor with git-like version history, translations of each version and
job-application tracking. Built on the open-source [rendercv](https://github.com/rendercv/rendercv) engine.

> Status: early development (pre-MVP). Not ready for use.

## Features (planned for MVP)

- Form and YAML editor with live preview
- Versions with messages, git-style diffs and auto-saved drafts
- Translations of saved versions, by machine on request or by hand, edited freely
- Job descriptions linked to the exact CV version and language you sent
- Export to PDF, PNG, Typst, Markdown and HTML
- Public share links
- Download all your data, or delete your account
- One-command self-hosting with docker compose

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
