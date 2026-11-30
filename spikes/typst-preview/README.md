# Spike: hybrid live preview (ADR-004)

Question: can the browser compile the Typst source that the engine generates with
rendercv, using typst.ts, with packages and fonts served locally — and what does each
stage cost?

Throwaway code. Not part of any build. Date: 2026-11-30.

## Versions

| Component | Version |
|-----------|---------|
| rendercv | 2.8 (Typst package `@preview/rendercv:0.3.0`, declares compiler ≥ 0.14.0) |
| typst (Python binding pulled by `rendercv[full]`) | 0.15.2 |
| typst.ts (`typst.ts`, `typst-ts-web-compiler`, `typst-ts-renderer`) | 0.7.0 (Apache-2.0) |

## How to run

```sh
# 1. Engine side: timings + writes cv.typ and the vendored rendercv package
cd apps/engine && uv run python ../../spikes/typst-preview/bench_engine.py /tmp/spike-out
# 2. Vendor transitive packages (see findings) into /tmp/spike-out/package/preview/
# 3. Browser side
cd spikes/typst-preview/web && pnpm install
node compile-node.mjs /tmp/spike-out <path to rendercv_fonts>      # headless compile check
node prepare-assets.mjs /tmp/spike-out <path to rendercv_fonts>    # copy assets for the page
pnpm dev                                                            # open http://localhost:5173
```

## Results

### Engine (Python, native Typst), sample CV, 2 pages, content changed each run

| Stage | Median |
|-------|--------|
| YAML → validated model (pydantic) | 30 ms |
| Model → Typst source (Jinja2) | 36 ms |
| Typst → SVG | 40 ms |
| Typst → PDF | 36 ms |
| Compiler cold start (font scan, once per process) | 510 ms |

Generating Typst costs ~65 ms; generating SVG on the server would cost ~105 ms
(~1.6×). Typst source is ~10 KB per CV.

### typst.ts in Node (same WASM the browser uses)

| Metric | Value |
|--------|-------|
| Init (WASM + 7 font files) | ~125 ms |
| First compile | ~360 ms |
| Warm compile to PDF, content changed | ~73 ms median |
| Output vs Python | same page count, identical text, identical embedded fonts; page 1 pixel diff 0.3 % (inter-word spacing of one justified line) |

### Browser (Chrome, dev server)

Validated by the maintainer from another machine on the LAN: the page loads, renders the
two-page CV correctly and recompiles live while typing. Browser timings were not recorded;
measure them again during M2 when the preview pane is built (target: edit-to-paint well
under the 400 ms debounce).

### Download size

| Asset | Raw | gzip |
|-------|-----|------|
| Compiler WASM | 28.3 MB | 10.8 MB |
| Renderer WASM | 0.95 MB | — |
| Fonts per theme (classic: Source Sans 3 + Font Awesome 7) | ~1.9 MB | — |
| rendercv + fontawesome Typst packages | ~100 KB | — |

## Findings

1. **Works.** typst.ts 0.7.0 compiles rendercv 2.8 output with locally served packages
   and fonts, via `withPackageRegistry` + `mapShadow` (no network access needed).
2. **Transitive Typst package download at runtime.** rendercv's Typst package imports
   `@preview/fontawesome:0.6.0` (MIT). rendercv vendors only its own package; the Python
   compiler silently downloaded fontawesome from the Typst package registry into
   `~/.cache/typst/packages`. Production engine and browser must use a vendored package
   directory, and the worker must run without outbound network to the registry.
3. **Minor rendering divergence** between the Python compiler and typst.ts (one justified
   line spaced differently). Same line breaks and pages in this sample, but preview and
   export are not guaranteed byte-identical. Exports remain the source of truth.
4. **Security notes for the engine:** rendercv's Jinja2 loader searches the input file's
   directory (or the current working directory) for user template overrides, and it
   downloads `cv.photo` when given a URL. The engine must run from an empty working
   directory with no input file path, and reject or pre-fetch photo URLs itself.
5. **Compiler WASM is large** (10.8 MB gzipped). Acceptable only with immutable caching
   and lazy loading on editor/share pages; it is the main cost of the hybrid approach.
6. typst.ts `format` must be `CompileFormatEnum.*` (numeric); passing a string silently
   returns the vector artifact.
