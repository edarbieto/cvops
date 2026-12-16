# Running a CVOps instance

> Status: v1 — Last updated: 2026-12-16

This guide installs CVOps on a Linux server with Docker, behind a reverse proxy that
terminates HTTPS. Allow about ten minutes, plus the time to create the OAuth apps.

## What you need

- A Linux server with Docker Engine and the Compose plugin (`docker compose version`).
  Reference size: 4 cores and 6 GB of RAM for about a thousand users. CVOps itself idles
  at about 200 MB; each export in progress can use up to 1 GiB.
- A domain name pointing at the server, e.g. `cv.example.org`.
- A reverse proxy that serves HTTPS: [Caddy](https://caddyserver.com) does it with
  automatic certificates (example below). CVOps never binds ports 80 or 443.
- A Google and/or GitHub account to create the OAuth app people sign in with.

## Install

1. Make a folder and fetch the two files:

   ```sh
   mkdir -p /opt/cvops && cd /opt/cvops
   curl -fsSLO https://raw.githubusercontent.com/edarbieto/cvops/master/deploy/compose.yaml
   curl -fsSL -o .env https://raw.githubusercontent.com/edarbieto/cvops/master/deploy/.env.example
   chmod 600 .env
   ```

2. Edit `.env`. At least:

   | Variable | Value |
   |----------|-------|
   | `CVOPS_VERSION` | A release such as `1.0.0` (recommended) or `latest` |
   | `PUBLIC_URL` | `https://cv.example.org`, no trailing slash |
   | `POSTGRES_PASSWORD` | `openssl rand -hex 24` |
   | `SIGNUP_MODE`, `SIGNUP_ALLOWLIST` | Who may create an account (below) |
   | `GOOGLE_*` and/or `GITHUB_*` | From the OAuth apps (below) |

3. Start it: `docker compose up -d`. The first start creates the database. Check with
   `docker compose ps` (the `api` service turns `healthy`) and `docker compose logs api`.

4. Point your reverse proxy at `127.0.0.1:8080` (next section), open `PUBLIC_URL` and sign
   in.

### Reverse proxy

Caddy on the same machine (`/etc/caddy/Caddyfile`, then `systemctl reload caddy`):

```caddy
cv.example.org {
	encode zstd gzip
	reverse_proxy 127.0.0.1:8080
}
```

If Caddy runs in a container, `127.0.0.1` is the container itself. Either publish the API
on Docker's bridge (`CVOPS_BIND=172.17.0.1` in `.env`) and proxy to `172.17.0.1:8080`,
or attach Caddy's container to CVOps' network (`docker network connect cvops_egress
<caddy-container>`) and proxy to `api:8080`.

Any proxy works if it passes the `Host` header through, does not buffer responses (live
updates use server-sent events) and sets `X-Forwarded-For`. Put its address in
`TRUSTED_PROXIES` so per-visitor limits on public share links see visitors rather than the
proxy; the default, `172.16.0.0/12`, covers a proxy reaching CVOps through Docker.

### Sign-in (OAuth apps)

CVOps has no passwords: people sign in with Google or GitHub. Create an app with each
provider you want; the redirect URI is `PUBLIC_URL` followed by
`/api/v1/auth/<provider>/callback`.

**Google** ([Google Cloud console](https://console.cloud.google.com/)):

1. Create or pick a project. Under *Google Auth Platform*, set the app name and support
   email (*Branding*), and the audience: *External*.
2. *Clients* → *Create client* → *Web application*. Authorized redirect URI:
   `https://cv.example.org/api/v1/auth/google/callback`.
3. Copy the client ID and secret into `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`.
4. While the app is in *Testing*, only the test users you list can sign in (up to 100).
   *Publish app* to open it; CVOps asks only for the basic scopes (`openid email
   profile`), which need no verification by Google.

**GitHub** (*Settings* → *Developer settings* → *OAuth Apps* → *New OAuth App*):

1. Homepage URL: `https://cv.example.org`. Authorization callback URL:
   `https://cv.example.org/api/v1/auth/github/callback`.
2. Generate a client secret; copy both values into `GITHUB_CLIENT_ID` and
   `GITHUB_CLIENT_SECRET`.

After changing `.env`: `docker compose up -d` (it recreates what changed).

### Who can sign up

| `SIGNUP_MODE` | New accounts |
|---------------|--------------|
| `allowlist` (default) | Only emails in `SIGNUP_ALLOWLIST`: addresses and/or `@domain` entries, comma-separated |
| `open` | Anyone with a verified email at the provider |
| `closed` | Nobody; existing accounts keep signing in |

People can connect both providers to one account from their account page.

## Settings

Everything is set in `.env`; `docker compose up -d` applies changes.

| Variable | Default | Meaning |
|----------|---------|---------|
| `CVOPS_VERSION` | `latest` | Image tag of `ghcr.io/edarbieto/cvops-api` and `cvops-engine` |
| `PUBLIC_URL` | — | The address people open |
| `POSTGRES_PASSWORD` | — | Database password (only used inside the stack) |
| `SIGNUP_MODE`, `SIGNUP_ALLOWLIST` | `allowlist`, empty | See above |
| `GOOGLE_CLIENT_ID/SECRET`, `GITHUB_CLIENT_ID/SECRET` | empty | OAuth apps; empty disables a provider |
| `CVOPS_BIND`, `CVOPS_PORT` | `127.0.0.1`, `8080` | Where the API listens on the server |
| `TRUSTED_PROXIES` | `172.16.0.0/12` | Proxies whose `X-Forwarded-For` is believed |
| `OPERATOR_CONTACT` | empty | An email address or URL people can reach you at, shown on the privacy and terms pages |
| `ALLOW_INDEXING` | `false` | `true` lets search engines index the landing, About, privacy and terms pages (`robots.txt`, `sitemap.xml`); the app and share links are never indexed. Link previews (WhatsApp, Telegram…) work either way |
| `SOURCE_URL` | upstream repository | Linked on every page (AGPL-3.0 §13): if you run modified code, point it at your source |
| `ENGINE_HTTP_WORKERS` | `2` | Engine processes serving live previews; each uses up to one CPU core and ~70 MB |
| `WORKER_CONCURRENCY` | `2` | Exports rendered at the same time |
| `ENGINE_WORKER_MEMORY` | `2560m` | Memory cap of the export worker: at least `WORKER_CONCURRENCY` × 1 GiB + 512 MiB |
| `ENGINE_HTTP_MEMORY`, `API_MEMORY` | `1g`, `512m` | Memory caps of the other services |
| `ARTIFACT_TTL` | `168h` | How long an export file is kept after its last download |
| `TRANSLATION_PROVIDER` | `none` | `openai` enables machine translation and AI import through any OpenAI-compatible server. Reading scanned CVs and images needs a model that accepts images |
| `TRANSLATION_API_URL`, `TRANSLATION_API_KEY`, `TRANSLATION_MODEL` | empty | That server's base URL, key and model |
| `TRANSLATION_EXTRA_BODY` | empty | JSON object merged into every request, in single quotes: e.g. a router's provider preferences or turning reasoning off ([ADR-014](adr/014-hosted-model-for-ai-assistance.md)) |
| `AI_MONTHLY_TOKENS_PER_USER` | `200000` | Model tokens each user may spend per calendar month on every AI operation together; `0` disables the quota ([ADR-014](adr/014-hosted-model-for-ai-assistance.md)) |
| `CVOPS_LOG_LEVEL`, `ENGINE_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |

## Upgrade

```sh
cd /opt/cvops
# Set CVOPS_VERSION in .env to the new release, then:
docker compose pull && docker compose up -d
```

Database migrations run on start. Read the release notes first; take a backup before a
new major version. To go back, restore the backup taken before the upgrade and set the
previous version.

## Backups

The database holds everything that matters. Exported files are a cache and are not backed
up: they are made again on request.

Back up (a daily cron line, keeping two weeks):

```sh
0 3 * * * cd /opt/cvops && docker compose exec -T postgres pg_dump -U cvops -Fc cvops > backups/cvops-$(date +\%F).dump && find backups -name 'cvops-*.dump' -mtime +14 -delete
```

Create `backups/` first, and copy the files off the server: a backup on the same disk
does not survive the disk.

Restore (replaces the current data):

```sh
cd /opt/cvops
docker compose stop api engine-worker
docker compose exec -T postgres pg_restore -U cvops -d cvops --clean --if-exists --no-owner < backups/cvops-2026-12-16.dump
docker compose start api engine-worker
```

To move to another server, install there, restore the latest backup, then switch DNS.

## Day to day

- Logs: `docker compose logs -f api` (also `engine-worker`, `engine-http`). They rotate at
  10 MB × 3 per service.
- Health: `docker compose ps`; the API answers `GET /healthz`.
- Resource use: `docker stats`.
- People can download all their data or delete their account from their account page.
- The privacy policy (`/privacy`) and terms of use (`/terms`) are generic texts for an
  instance run as CVOps ships; set `OPERATOR_CONTACT` so they say how to reach you. If you
  run the instance differently (other data, other providers), adapt them in your fork.

## Security notes

- Only the API is reachable, on the address in `CVOPS_BIND`. The database and the
  rendering engine sit on an internal network without internet access; the export worker
  also reaches the internet, for machine translation only.
- Every CVOps container runs as a non-root user, on a read-only filesystem, without Linux
  capabilities, under a memory limit.
- Keep `.env` readable by root only: it holds the OAuth secrets and the database password.
- CVOps sends its own security headers: a Content Security Policy (no third-party
  scripts, styles or connections; never framed), `nosniff`, a strict referrer policy and,
  when `PUBLIC_URL` is `https`, HSTS for its own host only (no `includeSubDomains`, as the
  parent domain may host other sites). The reverse proxy does not need to add any.
- The browser never contacts third parties: fonts, Typst packages and the compiler come
  from the instance. Only sign-in providers' avatars are loaded from their servers.
- Each signed-in user's writes are rate-limited, and one user can have at most 5 exports
  waiting at a time.

## Uninstall

`docker compose down` stops CVOps and keeps the data; `docker compose down -v` also deletes
the database and exports.
