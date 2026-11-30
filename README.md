# CVOps

Self-hosted CV editor with git-like version history, parallel multilingual CVs and
job-application tracking. Built on the open-source [rendercv](https://github.com/rendercv/rendercv) engine.

> Status: early development (pre-MVP). Not ready for use.

## Features (planned for MVP)

- Form and YAML editor with live preview
- Versions with messages, git-style diffs and auto-saved drafts
- Parallel locales with assisted translation that preserves manual corrections
- Job descriptions linked to the exact CV version and language you sent
- Export to PDF, PNG, Typst, Markdown and HTML
- Public share links
- One-command self-hosting with docker compose

## Repository layout

```
apps/api      Go API (auth, data, realtime, serves the web app)
apps/web      React single-page app
apps/engine   Python rendering and background worker
db/migrations SQL migrations
deploy/       docker compose and configuration examples
docs/         architecture, decisions, contracts, roadmap
```

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [docs/roadmap/ROADMAP.md](docs/roadmap/ROADMAP.md).

## Development

Requirements: Go 1.25+, Node 24+ with pnpm, Python 3.12+ with uv, Docker.

```sh
make lint
make test
make build
```

## License

[AGPL-3.0](LICENSE). Third-party notices in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
