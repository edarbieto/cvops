# ADR-008: Pluggable translation providers, external OpenAI-compatible LLM first

- Status: **Accepted**
- Date: 2026-12-08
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
- No extra service in the cvops stack (ADR-010: a small box must run it)

## Considered Options

| Option | Description |
|--------|-------------|
| A | Provider interface in the engine; an OpenAI-compatible LLM endpoint run outside cvops implemented first |
| B | DeepL first |
| C | Bundle a small model or LibreTranslate as a compose service |
| D | No machine translation; translations are written by hand |

## Decision Outcome

Chosen option: **A**, with D always available (`TRANSLATION_PROVIDER=none`, the default).

```python
class TranslationProvider(Protocol):
    name: str
    def supports(self, locale: str) -> bool: ...
    def translate(self, texts: list[str], source: str, target: str) -> list[str]: ...
```

- Selected with `TRANSLATION_PROVIDER=none|openai`. `none` disables machine translation
  (translations can still be started as a copy and written by hand, ADR-007).
- **openai**: any OpenAI-compatible chat-completions server (llama.cpp, Ollama, vLLM,
  LM Studio, or a hosted API). cvops does not ship or run the model: the inference server
  is a general-purpose service the operator already runs, and `engine-worker` only gets
  `TRANSLATION_API_URL`, an optional `TRANSLATION_API_KEY` and `TRANSLATION_MODEL`.
  The same setup serves a self-hoster with their own GPU/Mac and a hosted instance
  pointing at shared inference.
- A per-user monthly quota protects the shared inference server. Usage is derived from
  task results by calendar month. It counted characters sent at first; since ADR-014 it
  counts model tokens shared by every AI operation (`AI_MONTHLY_TOKENS_PER_USER`).

**Implementation notes (M4).** Markup protection (`translation/markup.py`): bold, italic
and link text become `<b>`, `<i>` and `<a i="n">`; link targets, code spans and bare URLs
never leave the engine (`<x i="n"/>`). Multi-line values are translated line by line with
indentation and nested-list markers kept. A text whose tags come back missing, duplicated
or invented, or with Markdown the model added itself, is sent once more in a batch of
only the failed texts; if it fails again it keeps its source text and is counted in the
task result (`untranslated`).

The provider (`translation/providers.py`, standard library only) sends
`TRANSLATION_BATCH_SIZE` texts (default 10) per request as a JSON array, with a CV
translation prompt (translate titles, degrees, labels; keep proper nouns, technologies
and tags; one fixed form for achievement bullets per language, e.g. first-person
preterite in Spanish, so separate batches agree) and `temperature: 0`. It asks for structured
output (`response_format` with a JSON schema of exactly N strings); a server that answers
400 to that is asked again without it, and the answer is parsed leniently (code fences,
bare arrays). An answer with the wrong number of texts is split in halves down to single
texts. HTTP 408/429/503 (rate limits and overloads of hosted APIs) are sent again in
place after 5, 15 and 30 seconds, or the wait the server asks for (`Retry-After`, or
Gemini's `retryDelay`); a wait over a minute (a free tier's daily quota) fails the task
at once.
`TRANSLATION_EXTRA_BODY` (a JSON object) is merged into every request for fields some
servers need, such as a router's provider preferences or turning reasoning off (ADR-014);
it cannot override the model, messages, temperature or response format.
Past that, HTTP 408/429/5xx, timeouts (`TRANSLATION_TIMEOUT_SECONDS`, default 300) and
network errors are retried by the queue; other HTTP errors (auth, unknown model) fail the
task. The translate task's lock timeout is 30 minutes (ADR-003) for slow CPU inference.

### Trial (2026-12-08)

The sample CV (67 leaves, 3 440 characters) translated English → Spanish, batches of 10:

| Model | Where | Time | Broken markup | Quality |
|-------|-------|------|---------------|---------|
| Nemotron 3.5 Bolt E4B (~7.5B, Q5) | llama.cpp on a separate Apple-silicon machine | ~60 s | 2 (link-only texts) | Good: correct titles, degrees, awards; some mixed verb person |
| Qwen2.5 3B (Q4) | Ollama, 4 CPU cores | 171 s, ~2.4 GB RAM | 0 | Poor: "foundation model" → "database model", added `**` |
| Qwen2.5 1.5B (Q4) | Ollama, 4 CPU cores | 87 s, ~3.7 GB RAM peak | 1 | Unusable: invented titles, lost content |

Models below ~7B are not good enough for CVs, and a 7B model does not fit next to the
stack on the reference 6 GB box. Hence the model stays outside cvops. The link-only and
added-Markdown failures led to the retry and the added-Markdown check above.

### Positive consequences

- No inference service, model download or GPU concern in the cvops stack.
- Free and fully self-hosted when the operator runs a local model; any hosted API works
  with the same code.
- An LLM handles terminology and context ("Lead" as a title) better than phrase-based MT.
- Translation runs only when the user asks for it (ADR-007), each distinct text once.

### Negative consequences

- The operator must run (or rent) a capable inference server for good results.
- LLM output is less predictable than dedicated MT: mitigated by the JSON schema, markup
  validation, retries and free editing of the result.
- With a hosted API, CV text goes to a third party; documented in the operator guide.

### Revisit trigger

Operators predominantly lack an inference server and ask for a bundled option, or a small
dedicated MT model reaches acceptable CV quality on CPU.

## Pros and Cons of the Options

### A — External OpenAI-compatible LLM

- Good, because free with a local model, private, and context-aware.
- Good, because one adapter covers local servers and hosted APIs.
- Bad, because quality depends on the model the operator picks.

### B — DeepL first

- Good, because high, predictable quality and native XML tag handling.
- Bad, because a third-party API with a limited free tier; no self-hosted path.

### C — Bundled small model or LibreTranslate

- Good, because works out of the box.
- Bad, because small models translate CVs poorly (trial) and compete for RAM with the stack.

### D — Manual only

- Good, because no setup.
- Bad, because translating a CV by hand is the work this feature should save.

## Links

- [ADR-003](003-postgres-task-queue.md)
- [ADR-007](007-translations-of-saved-versions.md)
- [ADR-011](011-sandboxed-typst-compilation.md) (engine-worker network access)
