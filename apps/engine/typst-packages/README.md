# Vendored Typst packages

Typst packages needed to compile rendercv output, served from this directory so neither
the engine nor the browser ever downloads packages at runtime (ADR-004).

| Package | Version | License | Source |
|---------|---------|---------|--------|
| `@preview/rendercv` | 0.3.0 | MIT | bundled in the `rendercv` Python package (2.8) |
| `@preview/fontawesome` | 0.6.0 | MIT | Typst package registry, imported by `rendercv` |

When upgrading rendercv, refresh these files and run the engine tests: they fail if the
bundled package version changes or if compilation would need any package not listed here.
