"""The ``tailor`` task (ADR-014): adapt a saved version of a CV to a job description, or
to the user's own instruction.

Payload: ``{cv_id, version_id, job_description_id, confirmed?, requirements?}`` for a job
application: the source is the version's content in the application's language (its base
when that translation is not finished) and the request the application's company, title
and description. Or ``{cv_id, version_id, locale, instruction}`` for an instruction ("make
it shorter"): the source is the version's content in ``locale``; there is no match, and
sections may go when the instruction asks for it.

1. The per-user monthly AI quota is checked (``ai_quota``).
2. The model gets the CV's headline and sections as JSON and returns them in the same
   shape (JSON schema output: the trial's tailorings were all valid this way). Name,
   contact details, design and settings never go to the model and stay as they are.
3. CVOps writes the YAML: the base document with the headline and sections replaced. The
   engine validates it; on errors the model gets one repair turn.
4. The result carries the YAML for the user to review as a change against the version,
   and the version's other languages, which the user may translate the result into. The
   API saves it as a new version when the user accepts (``POST .../tailorings/.../apply``).
   The YAML is dropped from the result a day later (``forget``).
"""

from __future__ import annotations

import io
import json
import re
import uuid
from typing import Any

import psycopg
import ruamel.yaml

from cvops_engine import ai_quota, locales, render
from cvops_engine.queue import Task
from cvops_engine.translation import batch
from cvops_engine.translation.providers import Meter, ProviderError
from cvops_engine.translation.task import TranslateHandler
from cvops_engine.worker import PermanentError

AI_UNAVAILABLE = "AI_UNAVAILABLE"
NOT_FOUND = "TAILOR_SOURCE_NOT_FOUND"
MAX_ANSWER_TOKENS = 16384
MAX_REQUEST_CHARS = 20_000  # of the job description; longer ones are cut

LANGUAGE_NAMES = {
    "en": "English",
    "es": "Spanish",
    "de": "German",
    "fr": "French",
    "pt": "Portuguese",
    "it": "Italian",
}

SYSTEM = """You edit résumés (CVs). You receive the headline and sections of a CV as JSON \
and a job description to tailor the CV to. Return JSON with the job's requirements and the \
edited headline and sections in the same shape, and nothing else.

First, requirements: the job's key requirements (skills, tools, experience, languages, \
education), at most 15, each in a few words in the CV's language, with met: true when the \
CV shows it (counting what the person confirms below) and false otherwise. Judge \
strictly: a related skill is not the same skill.

Then edit the CV. Do all of these, so a recruiter for this job sees the fit at once:
1. Headline: name the person's own role and the skills from the CV that this job asks for \
(never the ones the person confirms below: those go only where that note says).
2. Summary (if the CV has one): rewrite it to open with what this job asks for that the \
CV shows, using the job's own terms.
3. In every entry with highlights, order the bullets from most to least relevant to this \
job, and reword the relevant ones with the job's terms where the CV supports them.
4. Skills and similar lists: put first what the job asks for.
5. Sections: order them from most to least relevant, keeping the summary first.

Rules:
- Never invent facts: no new employers, job titles, dates, degrees, numbers, tools or \
achievements. Rewording, reordering and shortening are fine.
- Keep every section and every entry (you may drop single bullets that do not matter).
- Never change, merge or add date fields (date, start_date, end_date).
- The headline may only use a role the person holds or held in the CV, plus skills the CV \
shows. Never use the job description's job title as the headline.
- A summary may only use facts already in the CV.
- Keep the CV's language ({language}), even when the job description is in another \
language.
- Keep dates, entry fields and Markdown (**bold**, *italic*, [links](url)) as they are; \
section titles may be renamed or reordered."""

REPAIR = """The CV you returned has problems that the rendercv engine reported:

{errors}

Return the whole corrected JSON in the same shape. Fix only these problems; keep all \
other content as is."""

# The user's own instruction instead of a job offer.
SYSTEM_INSTRUCTION = """You edit résumés (CVs). You receive the headline and sections of a \
CV as JSON and the person's instruction about how to change it. Return the edited headline \
and sections as JSON in the same shape, and nothing else.

Follow the instruction as closely as these rules allow:
- Never invent facts: no new employers, job titles, dates, degrees, numbers, tools or \
achievements. Rewording, reordering, shortening and removing are fine.
- Keep every section and entry the instruction does not ask to remove.
- Never change, merge or add date fields (date, start_date, end_date).
- Keep the CV's language ({language}) unless the instruction says otherwise about wording; \
never translate the CV.
- Keep entry fields and Markdown (**bold**, *italic*, [links](url)) as they are; section \
titles may be renamed or reordered.
- If the instruction asks for something these rules forbid, do only the allowed part."""
MAX_INSTRUCTION_CHARS = 1000

_STR = {"type": "string"}
_LIST = {"type": "array", "items": _STR}
# Entries keep whatever fields they have (experience, education, publication…): an entry
# is a text or an object of text and text-list fields.
_ENTRY = {"anyOf": [_STR, {"type": "object", "additionalProperties": {"anyOf": [_STR, _LIST]}}]}
SCHEMA: dict[str, Any] = {
    "type": "object",
    "properties": {
        "requirements": {
            "type": "array",
            "items": {
                "type": "object",
                "properties": {"requirement": _STR, "met": {"type": "boolean"}},
                "required": ["requirement", "met"],
                "additionalProperties": False,
            },
        },
        "headline": _STR,
        "sections": {
            "type": "array",
            "items": {
                "type": "object",
                "properties": {"title": _STR, "entries": {"type": "array", "items": _ENTRY}},
                "required": ["title", "entries"],
                "additionalProperties": False,
            },
        },
    },
    "required": ["requirements", "sections"],
    "additionalProperties": False,
}
# An instruction has no job to match: the same shape without requirements.
SCHEMA_INSTRUCTION: dict[str, Any] = {
    **SCHEMA,
    "properties": {k: v for k, v in SCHEMA["properties"].items() if k != "requirements"},
    "required": ["sections"],
}

# What the person confirms they have beyond the CV (the review's "add the ones I have").
CONFIRMED = """The person confirms they also have these, which the CV does not show yet:
{items}
Add each one where it fits: in a skills-like list (a "Skills" section in the CV's \
language if there is none) or in the summary, not in the headline. Mention them only; \
never write achievements, numbers, employers or experience about them."""

# The requirements of an earlier run, kept on a re-run so the match stays comparable.
SAME_REQUIREMENTS = """Use exactly these requirements, in this order, judging met again:
{items}"""
MAX_CONFIRMED = 20
MAX_REQUIREMENTS = 15


def match(
    answer: dict[str, Any], fixed: list[str] | None = None, confirmed: list[str] | None = None
) -> dict[str, Any]:
    """The job's requirements as the model judged them, and the share the CV meets,
    computed here rather than taken from the model. ``fixed`` keeps an earlier run's list
    (a requirement the model left out counts as not met); what the person ``confirmed``
    counts as met."""
    items = []
    for r in answer.get("requirements") or []:
        if isinstance(r, dict) and str(r.get("requirement") or "").strip():
            items.append(
                {"requirement": str(r["requirement"]).strip()[:200], "met": r.get("met") is True}
            )
    if fixed:
        judged = {r["requirement"].casefold(): r["met"] for r in items}
        items = [{"requirement": f, "met": judged.get(f.casefold(), False)} for f in fixed]
    yes = {c.casefold() for c in confirmed or []}
    for r in items:
        r["met"] = r["met"] or r["requirement"].casefold() in yes
    items = items[:MAX_REQUIREMENTS]
    met = sum(1 for r in items if r["met"])
    return {"score": round(100 * met / len(items)) if items else None, "requirements": items}


_FENCE = re.compile(r"```(?:json)?\s*\n(.*?)```", re.DOTALL)


def _yaml() -> ruamel.yaml.YAML:
    y = ruamel.yaml.YAML()  # round-trip: the rest of the document keeps its comments
    y.preserve_quotes = True
    y.width = 4096
    y.indent(mapping=2, sequence=4, offset=2)  # rendercv's own layout
    return y


def _plain(node: Any) -> Any:
    """ruamel nodes and dates as plain JSON values."""
    return json.loads(json.dumps(node, default=str, ensure_ascii=False))


def _filled(entry: Any) -> Any:
    """An entry without its empty fields (an empty ``date:`` next to start and end dates
    made the model merge them into one free-text date)."""
    if isinstance(entry, dict):
        return {k: v for k, v in entry.items() if v not in (None, "", [])}
    return entry


def to_model(cv: Any) -> dict[str, Any]:
    """The part of a ``cv`` mapping the model edits: headline and sections as a list."""
    out: dict[str, Any] = {}
    if cv.get("headline"):
        out["headline"] = str(cv["headline"])
    sections = cv.get("sections") or {}
    out["sections"] = [
        {"title": str(t), "entries": [_filled(e) for e in _plain(entries)]}
        for t, entries in sections.items()
    ]
    return out


DATE_FIELDS = ("date", "start_date", "end_date")
# Fields that tell entries apart, most specific first.
_IDENTITY = (("company", "position"), ("institution", "area"), ("company",), ("institution",),
             ("name",), ("title",), ("label",))  # fmt: skip


def _identity(entry: dict[str, Any], fields: tuple[str, ...]) -> tuple[str, ...] | None:
    values = tuple(str(entry.get(f) or "").strip().casefold() for f in fields)
    return values if all(values) else None


def restore_dates(sections: dict[str, Any], source: Any) -> None:
    """Give every entry the model kept its source dates back, exactly: dates are facts, and
    the model sometimes merged or reformatted them. Entries are matched by company and
    position, institution and area, or name, title or label."""
    originals = [e for entries in (source or {}).values() for e in entries if isinstance(e, dict)]
    for entries in sections.values():
        for i, entry in enumerate(entries):
            if not isinstance(entry, dict):
                continue
            match = None
            for fields in _IDENTITY:
                key = _identity(entry, fields)
                found = [o for o in originals if key and _identity(o, fields) == key]
                if len(found) == 1:
                    match = found[0]
                    break
            if match is None:
                continue
            # The source's fields in the source's order (its dates, even empty ones, as
            # they were), so the diff shows only what the model changed.
            restored = {
                k: match[k] if k in DATE_FIELDS else entry[k]
                for k in match
                if k in DATE_FIELDS or k in entry
            }
            restored |= {
                k: v for k, v in entry.items() if k not in restored and k not in DATE_FIELDS
            }
            entries[i] = restored


def apply_answer(content: str, answer: dict[str, Any], keep_sections: bool = True) -> str:
    """``content`` with its headline and sections replaced by the model's ``answer``.
    With ``keep_sections`` a section the model dropped comes back (a job offer never
    removes one; an instruction may)."""
    doc = _yaml().load(content)
    cv = doc["cv"]
    headline = answer.get("headline")
    if isinstance(headline, str) and headline.strip():
        cv["headline"] = headline.strip()
    sections: dict[str, Any] = {}
    for s in answer.get("sections") or []:
        if not isinstance(s, dict) or not isinstance(s.get("entries"), list):
            raise ValueError("a section has no entries list")
        base = str(s.get("title") or "").strip() or "Section"
        title, n = base, 2
        while title in sections:
            title, n = f"{base} ({n})", n + 1
        entries = []
        for e in s["entries"]:
            if isinstance(e, dict):
                e = {k: v for k, v in e.items() if v not in (None, "", [])}
            if e not in (None, "", {}):
                entries.append(e)
        if entries:
            sections[title] = entries
    if not sections:
        raise ValueError("the answer has no sections")
    source = cv.get("sections") or {}
    restore_dates(sections, source)
    # Every section stays (ADR-014): one the model dropped comes back, unchanged, at the
    # end. Titles may be renamed, so only as many as are missing, by title.
    missing = len(source) - len(sections) if keep_sections else 0
    for title, entries in source.items():
        if missing <= 0:
            break
        if str(title).casefold() not in {t.casefold() for t in sections}:
            sections[str(title)] = entries
            missing -= 1
    cv["sections"] = sections
    out = io.StringIO()
    _yaml().dump({"cv": cv}, out)
    return replace_cv_block(content, out.getvalue())


def to_base(tailored: str, base: str, translated: dict[str, str], target: str) -> str:
    """The base content with the headline and sections of ``tailored`` (a translation),
    whose texts are replaced by ``translated`` (source text → base-language text). Name,
    contact details, design and settings stay the base's own."""
    doc = _yaml().load(tailored)
    replacements = {
        path: translated.get(text, text)
        for path, text in locales.leaf_items(doc)
        if path[:2] in (("cv", "headline"), ("cv", "sections"))
    }
    TranslateHandler._apply(doc, replacements, target)
    base_doc = _yaml().load(base)
    cv = base_doc["cv"]
    for field in ("headline", "sections"):
        if field in doc["cv"]:
            cv[field] = doc["cv"][field]
        else:
            cv.pop(field, None)
    out = io.StringIO()
    _yaml().dump({"cv": cv}, out)
    return replace_cv_block(base, out.getvalue())


def known_translations(translation: str, base: str) -> dict[str, str]:
    """Each text of a translation mapped to the base text at the same place (a machine
    translation keeps the base's shape), so texts the tailoring left alone keep their
    base wording instead of being translated back."""
    base_at = dict(locales.leaf_items(_yaml().load(base)))
    known: dict[str, str] = {}
    for path, text in locales.leaf_items(_yaml().load(translation)):
        if path in base_at:
            known.setdefault(text, base_at[path])
    return known


def headline_and_section_texts(content: str) -> list[str]:
    """The distinct translatable texts of the headline and sections, in order."""
    items = locales.leaf_items(_yaml().load(content))
    return list(
        dict.fromkeys(t for p, t in items if p[:2] in (("cv", "headline"), ("cv", "sections")))
    )


_TOP_LEVEL = re.compile(r"^[^\s#]")


def replace_cv_block(content: str, cv_block: str) -> str:
    """``content`` with its top-level ``cv:`` block replaced by ``cv_block``; the rest of
    the document stays as written (dumping it again would, for one, fold a flow list
    written over many lines into one line). Comments and blank lines just above the next
    top-level key belong to that key and stay."""
    lines = content.splitlines(keepends=True)
    start = next((i for i, line in enumerate(lines) if re.match(r"^cv:(\s|$)", line)), None)
    if start is None:
        raise ValueError("the document has no top-level cv key")
    end = next((i for i in range(start + 1, len(lines)) if _TOP_LEVEL.match(lines[i])), len(lines))
    while end > start + 1 and (not lines[end - 1].strip() or lines[end - 1].startswith("#")):
        end -= 1
    block = cv_block if cv_block.endswith("\n") else cv_block + "\n"
    return "".join(lines[:start]) + block + "".join(lines[end:])


def parse_answer(text: str) -> dict[str, Any]:
    m = _FENCE.search(text)
    data = json.loads(m.group(1) if m else text)
    if not isinstance(data, dict):
        raise ValueError("the answer is not a JSON object")
    return data


def _errors(content: str) -> list[str]:
    result = render.validate(content)
    return [
        f"{d.path or ''} {d.message}".strip() for d in result.diagnostics if d.severity == "error"
    ]


def estimate_tokens(cv_json: str, request: str) -> int:
    """A generous guess of the tokens one tailoring uses, for the quota check."""
    return (len(SYSTEM) + len(cv_json) + len(request)) // 3 + len(cv_json) // 2 + 500


class TailorHandler:
    def __init__(self, provider: Any, monthly_tokens: int) -> None:
        self.provider = provider  # needs complete(); None when AI is off
        self.monthly_tokens = monthly_tokens  # 0 disables the quota

    def __call__(self, conn: psycopg.Connection, task: Task) -> dict[str, Any]:
        p = task.payload
        try:
            cv_id, version_id = uuid.UUID(p["cv_id"]), uuid.UUID(p["version_id"])
            instruction = str(p.get("instruction") or "").strip()[:MAX_INSTRUCTION_CHARS]
            jd_id = None if instruction else uuid.UUID(p["job_description_id"])
            confirmed = [str(c).strip()[:200] for c in p.get("confirmed") or [] if str(c).strip()]
            fixed = [str(r).strip()[:200] for r in p.get("requirements") or [] if str(r).strip()]
        except (KeyError, TypeError, ValueError) as exc:
            raise PermanentError(f"invalid tailor payload: {exc}") from exc
        if self.provider is None or not hasattr(self.provider, "complete"):
            raise PermanentError(f"{AI_UNAVAILABLE}: AI assistance is off on this instance")

        if jd_id is not None:
            # The content tailored is the one the application uses: its language when the
            # version has a finished translation in it, else the base content.
            row = conn.execute(
                """
                SELECT vc.content, c.primary_locale, v.number, tr.content, j.locale,
                       j.company, j.title, j.description
                FROM cv_versions v
                JOIN cvs c ON c.id = v.cv_id
                JOIN cv_version_contents vc
                  ON vc.version_id = v.id AND vc.locale = c.primary_locale
                JOIN job_descriptions j
                  ON j.id = %(jd)s AND j.cv_id = c.id AND j.user_id = c.user_id
                LEFT JOIN cv_version_contents tr
                  ON tr.version_id = v.id AND tr.locale = j.locale AND j.locale <> c.primary_locale
                 AND tr.translation_status IN ('none', 'done') AND tr.content IS NOT NULL
                WHERE v.id = %(version)s AND c.id = %(cv)s
                  AND c.user_id IS NOT DISTINCT FROM %(user)s
                """,
                {"version": version_id, "cv": cv_id, "jd": jd_id, "user": task.user_id},
            ).fetchone()
        else:
            row = conn.execute(
                """
                SELECT vc.content, c.primary_locale, v.number, tr.content, tr.locale,
                       NULL, NULL, NULL
                FROM cv_versions v
                JOIN cvs c ON c.id = v.cv_id
                JOIN cv_version_contents vc
                  ON vc.version_id = v.id AND vc.locale = c.primary_locale
                LEFT JOIN cv_version_contents tr
                  ON tr.version_id = v.id AND tr.locale = %(locale)s
                 AND tr.locale <> c.primary_locale
                 AND tr.translation_status IN ('none', 'done') AND tr.content IS NOT NULL
                WHERE v.id = %(version)s AND c.id = %(cv)s
                  AND c.user_id IS NOT DISTINCT FROM %(user)s
                """,
                {
                    "version": version_id,
                    "cv": cv_id,
                    "locale": str(p.get("locale") or ""),
                    "user": task.user_id,
                },
            ).fetchone()
        if row is None or not row[0]:
            raise PermanentError(f"{NOT_FOUND}: the version or the job application is gone")
        base, base_locale, number, translation, tr_locale, company, title, description = row
        content, locale = (translation, tr_locale) if translation else (base, base_locale)
        others = [
            r[0]
            for r in conn.execute(
                """
                SELECT locale FROM cv_version_contents
                WHERE version_id = %s AND locale <> ALL(%s) AND content IS NOT NULL
                ORDER BY locale
                """,
                (version_id, [locale, base_locale]),
            )
        ]

        cv_json = json.dumps(to_model(_yaml().load(content)["cv"]), ensure_ascii=False, indent=1)
        language = LANGUAGE_NAMES.get(locale.split("-")[0], locale)
        if instruction:
            request = instruction
            system, schema = SYSTEM_INSTRUCTION, SCHEMA_INSTRUCTION
            user = f"CV:\n{cv_json}\n\nInstruction:\n{instruction}"
            confirmed, fixed = [], []
        else:
            request = f"{title} at {company}\n\n{(description or '').strip()[:MAX_REQUEST_CHARS]}"
            system, schema = SYSTEM, SCHEMA
            confirmed, fixed = confirmed[:MAX_CONFIRMED], fixed[:MAX_REQUIREMENTS]
            extra = ""
            if fixed:
                extra += "\n\n" + SAME_REQUIREMENTS.format(items="\n".join(f"- {r}" for r in fixed))
            if confirmed:
                extra += "\n\n" + CONFIRMED.format(items="\n".join(f"- {c}" for c in confirmed))
            user = f"CV:\n{cv_json}\n\nJob description:\n{request}{extra}"
        if task.user_id is not None:
            try:
                ai_quota.check(
                    conn,
                    task.user_id,
                    self.monthly_tokens,
                    estimate_tokens(cv_json, request) * (2 if locale != base_locale else 1),
                )
            except ai_quota.QuotaExceeded as exc:
                raise PermanentError(str(exc)) from exc

        meter = Meter()
        keep = not instruction
        messages: list[dict[str, Any]] = [
            {"role": "system", "content": system.format(language=language)},
            {"role": "user", "content": user},
        ]
        answer = self._complete(messages, meter, schema)
        tailored, errors, fit = self._build(content, answer, fixed, confirmed, keep)
        repaired = False
        if errors:
            repaired = True
            listed = "\n".join(f"- {e}" for e in errors[:10])
            messages += [
                {"role": "assistant", "content": answer},
                {"role": "user", "content": REPAIR.format(errors=listed)},
            ]
            again, again_errors, again_fit = self._build(
                content, self._complete(messages, meter, schema), fixed, confirmed, keep
            )
            if again is not None or tailored is None:
                tailored, errors = again, again_errors
                fit = again_fit if again_fit["requirements"] else fit
        if tailored is None:
            raise PermanentError(f"{AI_UNAVAILABLE}: the model's answer cannot be used")
        base_yaml = None
        if locale != base_locale:
            # A new version needs its base content: the tailored texts, translated back.
            base_yaml = self._to_base(tailored, content, base, locale, base_locale, meter)
            errors += [f"{base_locale}: {e}" for e in _errors(base_yaml)]
        return {
            "tokens": meter.tokens,
            "yaml": tailored,
            "valid": not errors,
            "version": number,
            "locale": locale,
            "locales": others,
            "base_locale": base_locale,
            "base_yaml": base_yaml,
            "job_description_id": str(jd_id) if jd_id else None,
            "instruction": instruction or None,
            "repaired": repaired,
            "match": fit,
            "confirmed": confirmed,
        }

    @staticmethod
    def _build(
        content: str, answer: str, fixed: list[str], confirmed: list[str], keep_sections: bool
    ) -> tuple[str | None, list[str], dict[str, Any]]:
        no_match: dict[str, Any] = {"score": None, "requirements": []}
        try:
            data = parse_answer(answer)
            tailored = apply_answer(content, data, keep_sections)
        except (ValueError, TypeError, ruamel.yaml.YAMLError) as exc:
            return None, [f"the answer cannot be used: {exc}"], no_match
        return tailored, _errors(tailored), match(data, fixed, confirmed)

    def _to_base(
        self, tailored: str, original: str, base: str, source: str, target: str, meter: Meter
    ) -> str:
        translated = known_translations(original, base)
        texts = [t for t in headline_and_section_texts(tailored) if t not in translated]
        if texts:
            try:
                result = batch.translate(self.provider, texts, source, target)
            except ProviderError as exc:
                if exc.retryable:
                    raise
                raise PermanentError(f"{AI_UNAVAILABLE}: {exc}") from exc
            meter.tokens += result.tokens
            translated |= {s: t for s, t in zip(texts, result.texts, strict=True) if t is not None}
        return to_base(tailored, base, translated, target)

    def _complete(
        self, messages: list[dict[str, Any]], meter: Meter, schema: dict[str, Any]
    ) -> str:
        try:
            return self.provider.complete(
                messages, meter, max_tokens=MAX_ANSWER_TOKENS, schema=schema
            )
        except ProviderError as exc:
            if exc.retryable:
                raise
            raise PermanentError(f"{AI_UNAVAILABLE}: {exc}") from exc


def forget(conn: psycopg.Connection) -> None:
    """Maintenance: drop the tailored YAML from results older than a day (``tokens``
    stays for the quota)."""
    conn.execute(
        """
        UPDATE tasks SET result = result - 'yaml'
        WHERE kind = 'tailor' AND status = 'done' AND result ? 'yaml'
          AND updated_at < now() - interval '1 day'
        """
    )
