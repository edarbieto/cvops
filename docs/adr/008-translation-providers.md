# ADR-008: Pluggable translation providers, DeepL first

- Status: **Accepted**
- Date: 2026-11-30
- Deciders: Project maintainer

## Context and Problem Statement

Assisted translation (ADR-007) needs a machine translation backend. Self-hosters differ:
some accept a third-party API, others want everything on their own server. CV text
contains inline Markdown (bold, links) that must survive translation. Which provider(s)?

### Decision drivers

- Quality for professional/technical text
- Free or cheap for a self-hosted instance
- Option to stay 100% self-hosted
- Markup preservation

## Considered Options

| Option | Description |
|--------|-------------|
| A | Provider interface in the engine; DeepL implemented first; LibreTranslate and an LLM provider later |
| B | DeepL only |
| C | LLM only |

## Decision Outcome

Chosen option: **A**.

```python
class TranslationProvider(Protocol):
    name: str
    def supported_locales(self) -> set[str]: ...
    def translate(self, texts: list[str], source: str, target: str) -> list[str]: ...
```

- Selected with `TRANSLATION_PROVIDER=deepl|libretranslate|llm|none`. `none` disables
  secondary-locale auto-translation (locales can still be edited manually).
- **DeepL** (first): batched requests, `tag_handling=xml`. Inline Markdown is converted to
  XML tags before sending and restored afterwards; URLs and code spans are protected as
  non-translatable tags.
- **LibreTranslate** (later): fully self-hostable, lower quality; same markup protection.
- **LLM** (later): OpenAI-compatible chat endpoint configured by URL + key + model, with a
  glossary-aware prompt and JSON-array input/output.
- Per-user monthly character quota (`TRANSLATION_MONTHLY_CHARS_PER_USER`, default 50 000,
  0 disables it) protects the instance's shared provider quota. Usage is derived from task
  results: the characters actually sent, counted by calendar month.

**Implementation notes (M4).** The engine's interface is `supports(locale)` plus
`translate(texts, source, target)`. Markup protection (`translation/markup.py`): bold,
italic and link text become `<b>`, `<i>` and `<a i="n">`; link targets, code spans and
bare URLs never leave the engine (`<x i="n"/>`, DeepL `ignore_tags`). Multi-line values
are translated line by line with indentation and nested-list markers kept. A text whose
tags come back missing, duplicated or invented keeps its source text and is flagged in
`needs_review`. DeepL is called with the standard library (no new dependency): 50 texts
per request, free endpoint for keys ending in `:fx`, `429`/`5xx`/network errors retried,
other errors (including `456`, the account quota) fail the task.

### Positive consequences

- Operators choose cost/privacy trade-offs; development starts with the best quality/effort ratio.
- Translation memory (ADR-007) makes every provider cheaper.

### Negative consequences

- Three adapters to maintain eventually (only one in MVP).
- DeepL sends CV text to a third party; documented in the operator guide.

### Revisit trigger

DeepL free-tier terms change, or operators predominantly request a different default.

## Pros and Cons of the Options

### A — Pluggable, DeepL first

- Good, because flexible without upfront cost.
- Bad, because the interface must stay provider-neutral.

### B — DeepL only

- Good, because simplest.
- Bad, because no fully self-hosted path.

### C — LLM only

- Good, because best handling of terminology and tone.
- Bad, because paid per token and less predictable output.

## Links

- [ADR-007](007-parallel-locales-translation-memory.md)
