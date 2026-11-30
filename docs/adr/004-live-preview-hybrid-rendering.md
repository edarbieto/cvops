# ADR-004: Hybrid live preview — server Typst generation, browser WASM compilation

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

The editor must show the rendered CV while the user types. rendercv's pipeline is
YAML → pydantic validation → Jinja2 templates → Typst source → Typst compiler → PDF/PNG.
The first half is Python-only; the Typst compiler is Rust and has a WASM build usable in
browsers (typst.ts). Where does each stage run?

### Decision drivers

- Perceived latency while typing
- Server CPU on a 4-core box shared by ~1000 users
- Fidelity: preview must match the exported file exactly
- Python engine must not be publicly exposed

## Considered Options

| Option | Description |
|--------|-------------|
| A | Full server render: engine returns SVG/PNG pages per preview |
| B | Hybrid: engine returns Typst source; browser compiles it with typst.ts |
| C | Full client: rendercv in Pyodide + typst.ts |

## Decision Outcome

Chosen option: **B**.

1. Web debounces edits by 400 ms and sends `POST /api/v1/render/typst` with the YAML.
2. The Go API authenticates, rate-limits and forwards to `engine-http`
   `POST /internal/render/typst` over the internal network.
3. The engine validates with rendercv's models and returns the Typst source plus
   structured diagnostics (validation errors mapped to YAML paths for the editor).
4. The browser compiles the Typst source to SVG with typst.ts and swaps pages in place.
   The compiler WASM, rendercv's Typst package and fonts are served by the API as static,
   versioned, cacheable assets (no runtime fetch from external package registries).

Requests carry a client sequence number; stale responses are discarded. The same Typst
source endpoint feeds public share-link previews.

### Positive consequences

- Server work per keystroke is template rendering only (milliseconds); compilation cost
  moves to the client.
- Exact fidelity: same rendercv version produces the Typst the worker compiles for export.
- Engine stays internal.

### Negative consequences

- First load downloads the compiler WASM + fonts (several MB); mitigated with long-lived
  caching and lazy loading only on editor/share pages.
- The typst.ts compiler version must match the Typst version rendercv targets; pinned
  together and verified by a CI check that compiles a fixture in both.

### Revisit trigger

Typst/typst.ts version mismatches block a rendercv upgrade, or low-end devices compile
too slowly (fallback: option A, engine returns SVG).

## Pros and Cons of the Options

### A — Full server render

- Good, because simplest client and no WASM.
- Bad, because Typst compilation per keystroke for every user dominates server CPU.

### B — Hybrid

- Good, because cheap server, fast preview, exact fidelity.
- Bad, because of asset size and version coupling.

### C — Full client (Pyodide)

- Good, because zero server cost.
- Bad, because a ~20 MB+ download, slow cold start, and a fragile Python-in-browser
  dependency chain.

## Links

- [ARCHITECTURE.md — Live preview](../ARCHITECTURE.md#live-preview)
- [RISKS.md — R5](../roadmap/RISKS.md)
