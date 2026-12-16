"""The ``import`` task (ADR-014): turn an uploaded CV (PDF or image) into rendercv YAML.

Payload: ``{file: base64, media_type, locale}``; ``locale`` is the base language the user
picked, used when the model does not say which language the CV is in.

1. The file is read in a sandbox (``extract``): a PDF's text layer, or page images for
   scans and image files. Then the per-user monthly AI quota is checked (``ai_quota``).
2. The model writes the ``cv:`` mapping as free YAML (a strict schema made every model in
   the trial lose content). CVOps adds ``https://`` to a bare website, quotes plain values
   that contain ``": "`` when the YAML does not parse, and puts the ``cv`` into the
   starter document of the CV's language (theme, locale and settings).
3. The engine validates it; on errors the model gets one repair turn with the engine's
   messages.
4. The result carries the YAML for the user to review and import (``POST /cvs/import``),
   even when it is still invalid: the editor shows what to fix. The uploaded file is
   dropped from the payload once the task ends, and the YAML from the result a day later
   (``forget``); ``tokens`` stays for the quota.
"""

from __future__ import annotations

import base64
import binascii
import io
import re
import textwrap
from typing import Any

import psycopg
import ruamel.yaml

from cvops_engine import ai_quota, render, sample
from cvops_engine.importing import extract
from cvops_engine.queue import Task
from cvops_engine.translation.providers import IMAGE_TOKENS, Meter, ProviderError
from cvops_engine.worker import PermanentError

UNREADABLE = "IMPORT_UNREADABLE"
AI_UNAVAILABLE = "AI_UNAVAILABLE"
MAX_ANSWER_TOKENS = 16384

SYSTEM = """You convert a résumé (CV) into rendercv YAML. First write one line \
`Language: <ISO 639-1 code of the CV's language>`, then the `cv:` mapping in one ```yaml \
block, then nothing else.

Format:
cv:
  name: Full Name
  headline: optional one-line title
  location: City, Country
  email: name@example.com
  phone: +1 555 555 5555   # international format, or omit
  website: https://...
  social_networks:          # network as rendercv names it: GitHub, GitLab, X, Mastodon, ...
    - network: GitHub
      username: the-handle
  sections:                 # each key is a section title as written in the CV
    <Section title>:        # a list of entries, ALL of the same type:
      - plain text paragraph                    # text entry
      - company: Org                            # experience entry
        position: Title
        start_date: 2020-01                     # YYYY-MM, YYYY or YYYY-MM-DD
        end_date: present                       # or a date
        location: City, Country
        summary: optional sentence
        highlights:
          - achievement
      - institution: University                 # education entry
        area: Field
        degree: BSc
        start_date: 2014-09
        end_date: 2018-06
        location: City
        highlights: [...]
      - name: Project or item                   # normal entry
        date: '2021'                            # free date, or start_date/end_date
        summary: ...
        highlights: [...]
      - title: Paper title                      # publication entry
        authors: [First Author, Second Author]
        journal: Venue
        date: 2023-07
        doi: 10.1234/...
      - label: Languages                        # one-line entry
        details: Python, Go
      - bullet: a single line                   # bullet entry
      - number: numbered line                   # numbered entry
      - reversed_number: reverse-numbered line  # reverse numbered entry

Rules:
- Copy the text exactly as written, in its original language. Do not summarize, translate,
  invent or fix anything. Keep every section, entry and bullet, in order.
- Use **bold** / *italic* / [text](url) Markdown only where the CV shows it.
- Omit fields that the CV does not have. Quote strings that contain ': '."""

REPAIR = """The YAML you returned has problems that the rendercv engine reported:

{errors}

Return the whole corrected `cv:` mapping in one ```yaml block. Fix only these problems \
(for example, quote values that contain ': '); keep all other content exactly as is."""

_FENCE = re.compile(r"```(?:ya?ml)?[ \t]*\n(.*?)(?:```|\Z)", re.DOTALL)
_LANGUAGE = re.compile(r"(?im)^\W*language\W*:?\s*([a-z]{2,3}(?:-[a-z0-9]{2,8})?)\b")
_WEBSITE = re.compile(r"(?m)^(\s*website:\s*)(?!https?://)(['\"]?)([\w.-]+\.\w+\S*)")
# A plain (unquoted) value that contains ": " is not valid YAML; quoting it fixes the line.
_KEY_VALUE = re.compile(r"^(\s*(?:- )?[A-Za-z_][\w ]*:\s)(?!['\"|>\[{&*!])(.*:\s.*)$")
_ITEM = re.compile(r"^(\s*- )(?!['\"|>\[{&*!])([^:\n]*[^\s:][^\n]*:\s.*)$")
_ITEM_KEY = re.compile(r"^\s*- [A-Za-z_][\w ]*:\s")


def _yaml() -> ruamel.yaml.YAML:
    y = ruamel.yaml.YAML()
    y.width = 4096
    y.indent(mapping=2, sequence=4, offset=2)  # rendercv's own layout
    return y


def extract_answer(answer: str) -> tuple[str, str | None]:
    """The YAML of the model's answer (its fenced block, or the whole answer) and the
    language it named, if any."""
    m = _FENCE.search(answer)
    body = m.group(1) if m else answer
    lang = _LANGUAGE.search(answer[: m.start()] if m else answer[:200])
    return textwrap.dedent(body).strip("\n") + "\n", lang.group(1).lower() if lang else None


def fix_website(text: str) -> str:
    """A bare domain as the website gets ``https://``."""
    return _WEBSITE.sub(r"\1\2https://\3", text)


def quote_colons(text: str) -> str:
    """Quote plain values that contain ``": "``, which YAML reads as a nested mapping."""
    out = []
    for line in text.splitlines():
        m = _KEY_VALUE.match(line)
        if m:
            line = m.group(1) + "'" + m.group(2).replace("'", "''") + "'"
        else:
            m = _ITEM.match(line)
            if m and not _ITEM_KEY.match(line):
                line = m.group(1) + "'" + m.group(2).replace("'", "''") + "'"
        out.append(line)
    return "\n".join(out) + "\n"


def _parse_cv(text: str) -> Any:
    got = _yaml().load(text)
    if isinstance(got, dict) and "cv" not in got and ("name" in got or "sections" in got):
        return got  # the model left out the `cv:` line
    if not isinstance(got, dict) or not isinstance(got.get("cv"), dict):
        raise ValueError("the answer has no `cv:` mapping")
    return got["cv"]


def build_document(text: str, locale: str) -> tuple[str | None, str | None]:
    """The full CV document: the model's ``cv`` in the starter document of ``locale``.
    Returns (content, None), or (None, why the YAML cannot be read)."""
    text = fix_website(text)
    try:
        cv = _parse_cv(text)
    except Exception:  # noqa: BLE001 - any YAML error: try the colon fix once
        try:
            cv = _parse_cv(quote_colons(text))
        except Exception as exc:  # noqa: BLE001
            return None, f"the YAML cannot be read: {str(exc).splitlines()[0]}"
    name = str(cv.get("name") or "")
    doc = _yaml().load(sample.sample_yaml(name, locale))
    doc["cv"] = cv
    out = io.StringIO()
    _yaml().dump(doc, out)
    return out.getvalue(), None


def _errors(content: str) -> list[str]:
    result = render.validate(content)
    return [
        f"{d.path or ''} {d.message}".strip() for d in result.diagnostics if d.severity == "error"
    ]


def estimate_tokens(source: extract.Source) -> int:
    """A generous guess of the tokens one import uses, for the quota check."""
    prompt = len(SYSTEM) // 3
    if source.scanned:
        return prompt + len(source.images) * (IMAGE_TOKENS + 1500)
    return prompt + len(source.text) // 3 + len(source.text) // 2 + 500


class ImportHandler:
    def __init__(self, provider: Any, monthly_tokens: int) -> None:
        self.provider = provider  # needs complete(); None when AI is off
        self.monthly_tokens = monthly_tokens  # 0 disables the quota

    def __call__(self, conn: psycopg.Connection, task: Task) -> dict[str, Any]:
        try:
            result = self._run(conn, task)
        except PermanentError:
            _drop_file(conn, task)
            raise
        except Exception:
            if task.attempts >= task.max_attempts:
                _drop_file(conn, task)  # the queue gives up after this run
            raise
        _drop_file(conn, task)
        return result

    def _run(self, conn: psycopg.Connection, task: Task) -> dict[str, Any]:
        p = task.payload
        try:
            data = base64.b64decode(p["file"], validate=True)
            media_type, locale = str(p["media_type"]), str(p.get("locale") or "en")
        except (KeyError, TypeError, ValueError, binascii.Error) as exc:
            raise PermanentError(f"invalid import payload: {exc}") from exc
        if self.provider is None or not hasattr(self.provider, "complete"):
            raise PermanentError(f"{AI_UNAVAILABLE}: AI assistance is off on this instance")
        try:
            source = extract.read(data, media_type)
        except extract.Unreadable as exc:
            raise PermanentError(f"{UNREADABLE}: {exc}") from exc
        if source.scanned:
            user: list[dict[str, Any]] = [
                {"type": "text", "text": f"The CV, {source.pages} page image(s):"}
            ] + [_image_part(i) for i in source.images]
        else:
            user = [{"type": "text", "text": "CV text extracted from a PDF:\n\n" + source.text}]
        if task.user_id is not None:
            try:
                ai_quota.check(conn, task.user_id, self.monthly_tokens, estimate_tokens(source))
            except ai_quota.QuotaExceeded as exc:
                raise PermanentError(str(exc)) from exc

        meter = Meter()
        messages: list[dict[str, Any]] = [
            {"role": "system", "content": SYSTEM},
            {"role": "user", "content": user},
        ]
        answer = self._complete(messages, meter)
        text, language = extract_answer(answer)
        locale = language if language in sample.LANGUAGES else locale
        content, problem = build_document(text, locale)
        errors = [problem] if problem else _errors(content or "")
        repaired = False
        if errors:
            repaired = True
            listed = "\n".join(f"- {e}" for e in errors[:10])
            messages += [
                {"role": "assistant", "content": answer},
                {"role": "user", "content": REPAIR.format(errors=listed)},
            ]
            fixed_text, _ = extract_answer(self._complete(messages, meter))
            fixed, problem = build_document(fixed_text, locale)
            if fixed is not None:
                content, text = fixed, fixed_text
                errors = _errors(fixed)
            elif content is None:
                errors = [problem or "the YAML cannot be read"]
        return {
            "tokens": meter.tokens,
            # Still invalid YAML: the model's own text, for the user to fix by hand.
            "yaml": content if content is not None else text,
            "valid": not errors,
            "locale": locale,
            "pages": source.pages,
            "scanned": source.scanned,
            "repaired": repaired,
        }

    def _complete(self, messages: list[dict[str, Any]], meter: Meter) -> str:
        try:
            return self.provider.complete(messages, meter, max_tokens=MAX_ANSWER_TOKENS)
        except ProviderError as exc:
            if exc.retryable:
                raise
            raise PermanentError(f"{AI_UNAVAILABLE}: {exc}") from exc


def _image_part(jpeg: bytes) -> dict[str, Any]:
    url = "data:image/jpeg;base64," + base64.b64encode(jpeg).decode()
    return {"type": "image_url", "image_url": {"url": url}}


def _drop_file(conn: psycopg.Connection, task: Task) -> None:
    conn.execute("UPDATE tasks SET payload = payload - 'file' WHERE id = %s", (task.id,))


def forget(conn: psycopg.Connection) -> None:
    """Maintenance: drop uploaded files from finished imports (a worker that died left
    them) and the imported YAML from results older than a day. ``tokens`` stays."""
    conn.execute(
        """
        UPDATE tasks SET payload = payload - 'file'
        WHERE kind = 'import' AND status IN ('done', 'failed') AND payload ? 'file'
        """
    )
    conn.execute(
        """
        UPDATE tasks SET result = result - 'yaml'
        WHERE kind = 'import' AND status = 'done' AND result ? 'yaml'
          AND updated_at < now() - interval '1 day'
        """
    )
