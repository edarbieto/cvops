# ADR-009: License — AGPL-3.0

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

CVOps is free software meant to be self-hosted by anyone. Its main dependency, rendercv,
is MIT-licensed, as are its Typst templates. Which license should CVOps use?

### Decision drivers

- Keep CVOps and its improvements free for everyone
- Compatibility with dependencies (MIT, Apache-2.0, BSD)
- Low friction for self-hosters

## Considered Options

| Option | Description |
|--------|-------------|
| A | AGPL-3.0-only |
| B | MIT |
| C | GPL-3.0 |

## Decision Outcome

Chosen option: **A — AGPL-3.0-only**, because CVOps is a network service: AGPL ensures
that anyone offering a modified CVOps as a hosted service must publish their changes,
which GPL does not cover and MIT does not require.

Obligations we take on:
- `LICENSE` with the AGPL-3.0 text at the repo root; SPDX headers in source files.
- `THIRD_PARTY_LICENSES.md` listing dependencies, including rendercv's MIT copyright and
  permission notice, plus fonts' licenses bundled for preview/export.
- A "Source code" link in the app footer (AGPL §13), configurable by operators who fork.
- Project name and logo are original; no third-party marks are used.

### Positive consequences

- Improvements by hosted forks flow back to users.
- Compatible with all planned dependencies.

### Negative consequences

- Some companies avoid AGPL software (acceptable: not a commercial product).

### Revisit trigger

A dependency with an AGPL-incompatible license becomes necessary.

## Pros and Cons of the Options

### A — AGPL-3.0

- Good, because it closes the SaaS loophole.
- Bad, because of corporate reluctance.

### B — MIT

- Good, because maximum adoption.
- Bad, because closed hosted forks are allowed.

### C — GPL-3.0

- Good, because copyleft for distributed copies.
- Bad, because network use does not trigger source sharing.

## Links

- [ADR-010](010-self-hosted-deployment.md)
