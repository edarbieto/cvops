# ADR-005: Authentication — direct OIDC/OAuth2 with Google and GitHub, Postgres sessions

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

CVOps has no passwords. Users sign in with an external identity provider. Self-hosters
must register OAuth apps themselves, so every provider adds setup friction. Which
providers, how is login implemented, and how are sessions kept?

### Decision drivers

- Zero password handling
- Easy setup for self-hosters (few providers, clear docs)
- No extra identity service container
- Target audience: developers and technical people

## Considered Options

| Option | Description |
|--------|-------------|
| A | Direct integration in Go: Google (OIDC) + GitHub (OAuth2), server-side sessions in Postgres |
| B | Self-hosted identity server (Keycloak / Zitadel / Authentik) in front |
| C | Stateless JWT sessions |

## Decision Outcome

Chosen option: **A**.

- **Google**: standard OIDC (authorization code + PKCE, `id_token` verified with `go-oidc`).
- **GitHub**: GitHub does not offer OIDC for user sign-in; it is plain OAuth2 + the
  `/user` and `/user/emails` APIs (primary verified email). Wrapped behind the same
  internal `Provider` interface as OIDC providers.
- Providers are enabled per instance by the presence of their env vars.
- **Signup modes** (`SIGNUP_MODE`): `open`, `allowlist` (emails/domains in
  `SIGNUP_ALLOWLIST`), `closed` (existing users only).
- **Account linking**: identities are keyed by `(provider, subject)`. Another provider
  account is connected only from an authenticated session (the account page); its email
  need not match the account's. No automatic linking by email on sign-in: a sign-in
  whose verified email belongs to an existing user is refused (`email_in_use`) and points
  to the account page. One account per provider per user; the last sign-in method cannot
  be disconnected.
- **Sessions**: random 256-bit token in an `HttpOnly; Secure; SameSite=Lax` cookie; only
  its SHA-256 is stored in `sessions`. 30-day sliding expiry. Logout deletes the row.
- **CSRF**: `SameSite=Lax` plus `Origin` header check on unsafe methods.
- Microsoft (OIDC) is the next provider; Apple and Facebook are out of scope.

### Positive consequences

- Instant session revocation; no token-refresh logic in the SPA.
- No identity service to operate.

### Negative consequences

- One DB lookup per request (cheap; can be cached in-process later).
- Each new provider is code + docs we own.

### Revisit trigger

Requests for more than ~4 providers, SAML/enterprise SSO, or multi-instance deployments.

## Pros and Cons of the Options

### A — Direct integration

- Good, because minimal moving parts and full control of UX.
- Bad, because provider quirks (GitHub not being OIDC) are handled by us.

### B — Identity server

- Good, because any provider by configuration.
- Bad, because a heavy JVM/Go service plus its database for a 2-provider need.

### C — JWT

- Good, because stateless.
- Bad, because revocation is hard and the SPA must manage refresh tokens.

## Links

- [api.md — Auth](../contracts/api.md#auth)
- [db-schema.md — users, identities, sessions](../contracts/db-schema.md)
