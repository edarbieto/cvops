# ADR-014: Hosted model for AI assistance with zero data retention

- Status: **Accepted**
- Date: 2026-12-16
- Deciders: Project maintainer

## Context and Problem Statement

After the MVP, CVOps adds AI assistance: machine translation (ADR-007, ADR-008), importing
an existing CV from a PDF or an image into rendercv YAML, and tailoring a CV to a job
description or a user's request. The three features share one decision: which model
serves them on the main instance, where it runs, and what happens to the CV text sent to
it. CVs are personal data. Self-hosters keep choosing their own OpenAI-compatible
endpoint (ADR-008); this ADR is about the main instance and the defaults it documents.

### Decision drivers

- Quality on CV work: no invented facts, no meaning changes, rendercv YAML that validates
- Privacy: CV text must not be kept or used for training by the model host
- Cost: a few dollars a month for ~50 active users, prepaid, with no surprise bills
- Image input, for scanned CVs
- No inference hardware to run or keep online next to the instance

## Considered Options

| Option | Description |
|--------|-------------|
| A | Local model on a dedicated Apple-silicon machine (Gemma 4 12B or Qwen3.5 9B with llama.cpp) |
| B | Google Gemini Flash-Lite through Google's API |
| C | Cheap open-weight models through OpenRouter, restricted to zero-data-retention (ZDR) endpoints |
| D | Qwen3.7-Flash through its only provider (Alibaba) |

## Decision Outcome

Chosen option: **C**, with **DeepSeek V4.1 Flash** (`deepseek/deepseek-v4.1-flash-1214` on
OpenRouter) for all three features.

- The account enforces **zero data retention** for every request: OpenRouter only routes
  to endpoints whose host neither stores nor trains on the prompts. Requests also send
  `provider.data_collection: deny`.
- **Reasoning is turned off** (`reasoning.enabled: false`). Reasoning tokens are billed as
  output and would multiply the cost several times without helping these tasks.
- The credit is **prepaid**: when it runs out, requests fail; there is no open-ended bill.
- Prefer endpoints quantized at fp8 or better (OpenRouter provider preferences), so the
  quality does not change with the host a request lands on, and sort hosts by latency
  (`provider.sort: latency`): by default OpenRouter favours the cheapest host, and one
  tailoring that landed on a slow one took 41 s instead of 2–10 s.
- Every AI operation counts against one **per-user monthly quota in model tokens**
  (`AI_MONTHLY_TOKENS_PER_USER`, default 200 000, 0 disables it), replacing the character
  quota of ADR-008, so one account cannot use up the shared credit. Tokens fit every
  feature (a scanned page has no characters to count) and follow the bill. Each AI task
  records the tokens the server reports (an estimate when it reports none) as
  `result.tokens`; usage sums them over the user's finished tasks of the calendar month.
  The API refuses new requests once it is used up (`429 AI_QUOTA_EXCEEDED`), and the
  engine checks again with an estimate before calling the model. A busy month (one import,
  20 tailorings, two translations) is ~70 000 tokens; at the default, 50 users who all use
  their whole quota cost about $2 a month.
- Self-hosters still point CVOps at any OpenAI-compatible endpoint, local or hosted.

### How the features talk to the model

Learned in the trial below, and to be followed when the features are built:

- **Translate**: unchanged (ADR-008): JSON schema output, markup protection, retries.
- **Tailor**: the CV goes to the model as JSON and comes back as JSON with a schema;
  CVOps writes the YAML. The prompt forbids new facts, keeps dates and the CV's language,
  and only lets the headline use roles the CV already has (two of four models otherwise
  copied the job title of the offer into the headline). It should also keep every section
  unless the user asks to drop one: one model removed publications that the offer valued.
  The result is shown as a reviewable change before it reaches the draft.
  Built as the `tailor` task, started by a button on a job application linked to a
  version: only the headline and the sections go to the model (JSON schema whose entries
  keep any text fields), never the name, contact details or design. The prompt lists the
  steps to take (headline, summary, bullets by relevance, skills, section order): a
  neutral prompt sometimes returned the CV unchanged, and a vague
  "tailor actively" made different changes on each run. Code enforces what the prompt
  cannot: a dropped section comes back at the end, and every entry gets its source dates
  back in their place (the model merged an empty `date` with `start_date` and
  `end_date`), so empty fields are not sent at all. The same answer lists the job's key
  requirements, each met or not; the engine computes the match percentage from them. The
  missing ones can be added only after the user confirms having them (a warning asks to
  check before applying); the model then mentions them in skills or the summary, never as
  experience or achievements, and a re-run keeps the same requirements so the percentage
  is comparable. Saving the tailoring links the job application to the new version.
  An application in a translation's language tailors that translation, so the user
  reviews what they send; the base content of the new version is made from it (only the
  changed texts are translated back, the rest keep their base wording), since a version
  always needs its base, and the tailored translation is saved as it is.
  The same task tailors a version to the user's own instruction ("make it shorter"), from
  the CV view, which also tailors to an application or a pasted offer: a prompt without
  requirements, the same rules against inventing facts and touching dates, and sections
  may go when the instruction asks for it. The user reviews a diff against the
  version and saves it as a new version, through a draft without unsaved changes; the
  new version is then machine-translated into the languages the user keeps checked, by
  default all of the source version's other languages. 1 900–4 600 tokens and 2–6 s per
  tailoring in the trial CVs.
- **Import**: the model writes the `cv:` YAML freely (a strict JSON schema with one shape
  per entry type made every model lose dates and turn text into publication entries).
  CVOps then quotes plain values that contain `": "`, adds `https://` to a bare website,
  validates with the engine and, on errors, sends the engine's messages back for **one**
  repair. The user reviews the result. PDFs with text are sent as extracted text; scans
  as page images.
  Built as the `import` task: PDFium and Pillow read the upload (PDF, PNG, JPEG or WebP,
  up to 5 MB and 8 pages) in a resource-limited child process, like Typst compilation
  (ADR-011); a PDF with under 100 characters a page counts as a scan, rendered at 150
  dpi. The model also names the CV's language, which picks the starter document (theme,
  rendercv locale) the `cv` goes into. The upload lives in the task payload only until
  the task ends, and the YAML in its result for a day. In the same trial CVs it kept
  98.5–100 % of the values, at 1 500–10 000 tokens per CV (the most for a two-page scan
  that needed the repair turn).

### Trial (2026-12-16)

The same harness ran each model on the engine's own code: three CVs (the 2-page starter
CV in English, a Spanish backend CV, an English marketing CV), five tailoring requests
(three job descriptions, two free-form requests) and six imports (each CV as a PDF with
text and as page images). "Recall" is the share of the source CV's values found in the
imported one.

**Hosted, ZDR (OpenRouter, reasoning off):**

| Model | Translate | Tailor (valid) | Import (valid, recall) | Whole trial | Per operation |
|-------|-----------|----------------|------------------------|-------------|---------------|
| **DeepSeek V4.1 Flash** | 3/3, no meaning errors | 5/5 | 6/6 at the first try, 98.5–100 % | **$0.005** | 2–9 s |
| Gemma 4 26B-A4B | 3/3, many texts left in English | 5/5 | 6/6, 92–100 % | $0.006 | 3–18 s |
| Gemma 4 31B | 3/3 | 4/5 | 6/6 after repair, 94–100 % | $0.010 | 2–23 s |
| Qwen4 35B-A3B | 3/3 | 4/5 (broken JSON) | 4/6, 92–100 % | $0.011 | 2–22 s |

**Not ZDR, for reference:** Gemini 3.1 Flash-Lite (paid) did as well as DeepSeek
(5/5, 6/6 after one repair) for $0.034, about seven times more. Its free tier allows only
a few requests a day and may use the prompts to improve Google's products.

**Local, one Apple-silicon machine (M4, 16 GB, llama.cpp, tuned):**

| Model | Translate | Tailor | Import | Speed |
|-------|-----------|--------|--------|-------|
| Gemma 4 12B QAT + MTP head | 3 meaning errors ("from weekly to daily" became "reduced … frequency", a Peruvian bachelor's degree became a high school diploma) | 5/5 | 100 % for 1-page CVs; the 2-page CV stayed broken after repair | ~33 tok/s; 20–80 s per operation |
| Qwen3.5 9B | Mixed verb person, one wrong award name | 5/5 after fixing its missing `cv:` key | 79–100 %, guessed social networks it could not see | ~18 tok/s |

The multi-token-prediction head made Gemma about 2.5× faster with identical output. Still,
the machine reached 15 GB of 16 under load, served one request at a time (~90 operations
an hour) and would make the instance depend on one box being online.

DeepSeek V4.1 Flash translated as well as Gemini or better on the cases that broke the
local models, imported every CV without a repair, and is the cheapest.

### Cost estimate

Measured per operation with DeepSeek V4.1 Flash: ~$0.0002–0.0006 to translate or tailor,
~$0.0002–0.0012 to import. With ~50 users who each import one CV, tailor it to 20 job
offers and translate it twice in a month, that is well under $1 a month.

### Positive consequences

- Quality on par with a larger commercial model at a fraction of the cost.
- No inference hardware to keep online; operations take seconds, not a minute.
- CV text is not stored or used for training by the model host.
- Same OpenAI-compatible interface as ADR-008: switching models is a configuration change.

### Negative consequences

- CV text leaves the instance for a third party (OpenRouter and the host serving the
  request); this goes in the privacy policy.
- Depends on OpenRouter and on ZDR endpoints existing for the model.
- The trial is small (three CVs); quality on unusual CVs is not proven.

### Revisit trigger

ZDR endpoints for the model disappear or its price rises sharply, the per-user cost
outgrows the prepaid budget, or users report recurring errors the repair step does not fix.

## Pros and Cons of the Options

### A — Local model on a dedicated machine

- Good, because the CV text never leaves machines the operator controls.
- Good, because no per-token cost.
- Bad, because lower quality on translation and long CVs in the trial.
- Bad, because one request at a time and the instance depends on that machine being up.

### B — Gemini Flash-Lite

- Good, because good quality, image input and fast.
- Bad, because no ZDR endpoint; the free tier is too small and may use the prompts.
- Bad, because about seven times the cost of C.

### C — Open-weight models through OpenRouter, ZDR only

- Good, because ZDR is enforced per account, many hosts serve the same model, prepaid credit.
- Good, because the cheapest option with the best results in the trial.
- Bad, because quality can vary with the host's quantization unless pinned.

### D — Qwen3.7-Flash

- Good, because very cheap with image input.
- Bad, because its only host does not offer zero data retention.

## Links

- [ADR-007](007-translations-of-saved-versions.md)
- [ADR-008](008-translation-providers.md)
