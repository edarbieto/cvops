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
4. The browser compiles the Typst source with typst.ts in a Web Worker (typing never
   waits on the compiler), renders SVG on the main thread and shows it as an `<img>`
   from a blob URL, so nothing inside the SVG can run.
   - The compiler and renderer WASM ship with the web build (content-hashed files).
   - rendercv's Typst package **and its transitive Typst packages** (e.g.
     `@preview/fontawesome`) and the fonts are listed by the engine and proxied by the API
     under the engine version (`/api/v1/assets/typst/{engine_version}/…`, immutable).
     They are mounted into typst.ts through a custom package registry; no runtime fetch
     from external package registries, in the browser or in the worker.
   - Fonts load per family on demand: the worker reads the families the Typst source
     uses (plus the icon family) and swaps the compiler's font set when it changes. The
     bundled set is 59 MB (Noto Sans with CJK alone is 46 MB); a typical theme needs
     about 2 MB.

Requests carry a client sequence number; stale responses are discarded. The same Typst
source endpoint feeds public share-link previews.

### Positive consequences

- Server work per preview is validation + templating (~65 ms) instead of
  validation + templating + compilation (~105 ms), about 40 % less CPU.
- Near-exact fidelity: same rendercv version produces the Typst the worker compiles for
  export; the in-browser compiler may differ in minor spacing details (see Validation).
- Engine stays internal.

### Negative consequences

- First load downloads the compiler WASM (28 MB raw, 10.8 MB gzip) + renderer (1 MB) +
  fonts (~2 MB per theme); mitigated with long-lived immutable caching, precompressed
  assets and lazy loading only on editor/share pages.
- The typst.ts compiler version must match the Typst version rendercv targets; pinned
  together and verified by a CI check that compiles a fixture in both.

### Revisit trigger

Typst/typst.ts version mismatches block a rendercv upgrade, or low-end devices compile
too slowly (fallback: option A, engine returns SVG).

## Validation

Spike completed on 2026-11-30 (`spikes/typst-preview/`), approved by the maintainer.

- typst.ts 0.7.0 compiles rendercv 2.8 output (Typst package `rendercv:0.3.0`) offline,
  with packages mounted via `withPackageRegistry` + `mapShadow`.
- Python compiler (typst 0.15.2) vs typst.ts: same pages, identical text and embedded
  fonts; 0.3 % pixel difference on one page (spacing of one justified line). Exports stay
  the source of truth.
- Engine timings (median, content changed per run): validate 30 ms, templating 36 ms,
  Typst→SVG 40 ms, Typst→PDF 36 ms, compiler cold start 510 ms once per process.
- typst.ts in Node: init ~125 ms, warm compile ~73 ms.
- Browser: verified visually (live recompilation while typing).
- Browser timings (M2, 2026-12-01): headless Chromium from Playwright 1.57 (software
  rendering) on the 4-core dev server, dev build, the sample CV (2 pages), 20 edits with
  distinct content each:

  | Stage | Median | p95 |
  |-------|--------|-----|
  | API round trip (validate + Typst source) | 88 ms | 101 ms |
  | Font set change | 0 ms (fonts already loaded) | 0 ms |
  | Compile in the worker (typst.ts) | 76 ms | 85 ms |
  | Vector → SVG | 7 ms | 8 ms |
  | Image decode + paint | 112 ms | 143 ms |
  | **Pipeline total** (after the debounce) | **284 ms** | **314 ms** |
  | Last keystroke → paint (incl. 400 ms debounce) | 684 ms | 715 ms |

  Cold load to first preview (compiler WASM cached by the browser): ~2.3 s. The
  pipeline stays under the 400 ms debounce, so previews never queue. Painting is the
  largest stage; removing typst.ts's invisible text-selection layers from the SVG cut it
  from 127 to 112 ms (p95 185 → 143 ms).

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
