# ADR-011: Sandboxed Typst compilation in the worker

- Status: **Accepted**
- Date: 2026-12-01
- Deciders: Project maintainer

## Context and Problem Statement

CV YAML is user input, and rendercv deliberately passes Typst markup through: any text
field can contain `#read(...)`, `#import "@preview/..."` or an endless loop. Exporting PDF
or PNG therefore runs untrusted code inside `engine-worker`, which holds `DATABASE_URL`
and writes the artifacts volume.

Probes against rendercv 2.8 and typst-py 0.15:

- **Files:** Typst confines every path to the project root. With an empty root,
  `#read("/etc/passwd")` and `../` paths fail ("file not found", "would escape the
  project root").
- **Network:** a package missing from the vendored set is downloaded from
  `packages.typst.org` at compile time.
- **CPU and memory:** a nested loop kept the compiler busy for 20+ s, without bound.
  Allocations grow until the process dies. Compilation ran in the worker's own process
  under a shared lock, so one hostile CV stalled every export.

How do we compile untrusted Typst safely on a single small VPS (ADR-010)?

### Decision drivers

- No new services or privileged containers; works with plain docker compose
- Bounded CPU, memory and time per export; one bad CV must not affect others
- No secrets or network reachable from the compiler
- Cheap enough to run on every export

## Considered Options

| Option | Description |
|--------|-------------|
| A | Fresh child process per compile with rlimits, wall-clock timeout, clean environment and empty root; worker on an internal-only network |
| B | A as well as seccomp/namespaces (`unshare`, nsjail, bubblewrap) around the child |
| C | gVisor (`runsc`) runtime or a separate compile container per job |

## Decision Outcome

Chosen option: **A**, as layered defenses:

1. **Typst's own confinement:** the project root is an empty temporary directory, there
   are no system fonts (only `rendercv_fonts`), and the package path is the vendored set.
   The package cache is a per-compile empty directory.
2. **Child process** (`cvops_engine.sandbox`): `python -I` with a clean environment that
   contains only `HOME`, `TMPDIR`, `LANG` and `PATH`, so there is no `DATABASE_URL`. Every
   proxy variable points at a closed local port, so package downloads fail fast even where
   the network is reachable. The child also sets these limits before it reads the source:
   - `RLIMIT_AS` 1 GiB;
   - `RLIMIT_CPU` timeout + 2 s;
   - `RLIMIT_NOFILE` 256;
   - no core dumps.

   The parent kills the child after a 30 s wall-clock timeout. It also caps the source at
   2 MB, and the child caps the output at 50 MB.
3. **Errors:**
   - Typst errors and limit hits fail the task permanently with a readable message
     ("the CV took too long to compile").
   - A crashing child is retryable.
4. **Network:** in compose, `engine-http` sits only on an `internal: true` network
   shared with `postgres` and `api`, so it has no route to the internet. `api` and
   `postgres` also join the default network, for OAuth and published ports.
   `engine-worker` started on the internal network only; see the amendment below.

### Amendment (2026-12-08): outbound access for `engine-worker`

Translation tasks (ADR-008) call the inference server (on the LAN or a hosted API) from
`engine-worker`. Instead
of a separate translation service, `engine-worker` also joins the default network:
it can reach the internet but publishes no ports, so nothing outside reaches it. The
compiler child keeps its other defenses (clean environment, proxy variables pointing at
a closed port, vendored packages, rlimits, empty root), but a Typst escape could now
open outbound connections. The provider token is the only secret in the worker's
environment and is not passed to the child.

### Positive consequences

- A hostile CV costs at most 30 s of one worker slot and 1 GiB. Other exports run in
  parallel, since the shared compiler lock is gone.
- The compiler cannot see secrets or files outside its empty root, and Typst itself has
  no network use (packages vendored, proxies dead).
- Overhead is about 0.15 to 0.2 s per PDF (interpreter start and font loading), which is
  negligible for a queued export.

### Negative consequences

- Font loading is repeated on every compile instead of once per process.
- rlimits do not limit total memory across `WORKER_CONCURRENCY` children. The compose
  memory limit for `engine-worker` must cover `WORKER_CONCURRENCY × 1 GiB` (M4 deploy
  files).
- The child still shares the worker's container filesystem (read-only root filesystem is
  pending in M4) and kernel. A Typst or kernel escape would reach what the worker can
  reach.

### Follow-ups

- **M4 production compose:** `engine-http` on the internal network only, `engine-worker`
  on it plus outbound access (amendment above), non-root user, read-only root
  filesystem, and a memory limit sized as above.
- **Share links (M3):** the public viewer must not compile another user's Typst in a
  visitor's browser, because the same loop would hang the tab. Serve the worker-generated
  PDF/PNG instead.
- **Live preview:** compiles the user's own Typst in their own browser, so only the user is
  affected and the user can fix the CV. No change.

### Revisit trigger

A Typst/typst-py vulnerability that escapes the project root, or hosting untrusted
templates (not only CV text): then add option B (seccomp + namespaces) around the child.

## Pros and Cons of the Options

### A — Child process with rlimits plus an internal network

- Good, because it uses the standard library and compose features only.
- Good, because the limits apply per export.
- Bad, because there is no syscall filtering, so it relies on Typst's own file
  confinement.

### B — A with seccomp/namespaces

- Good, because it adds defense in depth against compiler escapes.
- Bad, because it needs extra binaries or capabilities (`unshare` needs `CAP_SYS_ADMIN`
  or user namespaces, which are often disabled on VPS kernels), which complicates
  self-hosting.

### C — gVisor or a container per job

- Good, because it gives the strongest isolation.
- Bad, because it needs a runtime the operator must install or access to the Docker
  socket, which is a far bigger risk than the one removed.

## Links

- [ADR-004](004-live-preview-hybrid-rendering.md), [ADR-010](010-self-hosted-deployment.md)
- Risk R4 in [RISKS.md](../roadmap/RISKS.md)
