from __future__ import annotations

import base64
import io
import uuid

import psycopg
import pytest
from psycopg.types.json import Jsonb

from cvops_engine import ai_quota, export, render
from cvops_engine.importing import extract
from cvops_engine.importing import task as imp
from cvops_engine.queue import Task
from cvops_engine.translation.providers import ProviderError
from cvops_engine.worker import PermanentError

SOURCE = """\
cv:
  name: Jane Doe
  headline: Backend engineer
  email: jane@example.com
  sections:
    experience:
      - company: Acme
        position: Senior engineer
        start_date: 2021-01
        end_date: present
        highlights:
          - Cut p99 latency from 1.8 s to 240 ms with caching in Redis and queues in Kafka
          - Designed the daily reconciliation with four payment gateways
design:
  theme: classic
"""

GOOD = """Language: en

```yaml
cv:
  name: Jane Doe
  headline: Backend engineer
  email: jane@example.com
  website: example.com
  sections:
    Experience:
      - company: Acme
        position: Senior engineer
        start_date: 2021-01
        end_date: present
        summary: Stack: Go, Kafka
        highlights:
          - Cut p99 (payments API): 1.8 s to 240 ms
```
"""

BAD = """```yaml
cv:
  name: Jane Doe
  sections:
    Experience:
      - company: Acme
        position: Senior engineer
        start_date: someday
```"""


class Model:
    """Answers in turn with ``answers``; records the messages it got."""

    def __init__(self, *answers: str, error: ProviderError | None = None) -> None:
        self.answers = list(answers)
        self.error = error
        self.calls: list[list[dict]] = []

    def complete(self, messages, meter, max_tokens=0):
        if self.error:
            raise self.error
        self.calls.append(list(messages))
        meter.tokens += 1000
        return self.answers.pop(0)


def _pdf() -> bytes:
    return export.export(SOURCE, "pdf").data


def _task(data: bytes, media_type: str = "application/pdf", user: uuid.UUID | None = None):
    payload = {"file": base64.b64encode(data).decode(), "media_type": media_type, "locale": "es"}
    return Task(uuid.uuid4(), user, "import", payload, 1, 2)


class _NoDB:
    def execute(self, *args, **kwargs):
        return self


def test_extract_answer_takes_the_block_and_the_language() -> None:
    text, lang = imp.extract_answer(GOOD)
    assert text.startswith("cv:\n  name: Jane Doe") and lang == "en"
    # No fence and no language: the whole answer, dedented.
    text, lang = imp.extract_answer("  cv:\n    name: X\n")
    assert text == "cv:\n  name: X\n" and lang is None


def test_quote_colons_and_website_make_the_yaml_readable() -> None:
    assert imp.fix_website("  website: example.com/me\n") == "  website: https://example.com/me\n"
    assert imp.fix_website("  website: https://x.dev\n") == "  website: https://x.dev\n"
    fixed = imp.quote_colons("  - Cut (API): it's 40 %\n  summary: Role: lead\n  - company: Acme\n")
    assert fixed == "  - 'Cut (API): it''s 40 %'\n  summary: 'Role: lead'\n  - company: Acme\n"


def test_build_document_uses_the_starter_of_the_cv_language() -> None:
    content, problem = imp.build_document(imp.extract_answer(GOOD)[0], "es")
    assert problem is None and content is not None
    assert "language: spanish" in content and "theme: classic" in content
    assert "website: https://example.com" in content and "'Stack: Go, Kafka'" in content
    assert "'Cut p99 (payments API): 1.8 s to 240 ms'" in content
    assert not [d for d in render.validate(content).diagnostics if d.severity == "error"]
    # The model left out the `cv:` line.
    content, _ = imp.build_document("name: Jane\nsections: {}\n", "en")
    assert content is not None and content.startswith("cv:\n  name: Jane")
    assert imp.build_document("- just\n- a list\n", "en")[0] is None


def test_reads_a_pdf_and_returns_valid_yaml() -> None:
    model = Model(GOOD)
    result = imp.ImportHandler(model, 0)(_NoDB(), _task(_pdf()))
    assert result["valid"] and not result["repaired"] and not result["scanned"]
    assert result["locale"] == "en" and result["tokens"] == 1000 and result["pages"] == 1
    sent = model.calls[0][1]["content"][0]["text"]
    assert "Cut p99 latency from 1.8 s to 240 ms" in sent


def test_scans_and_images_go_as_page_images() -> None:
    from PIL import Image

    image = Image.new("RGB", (800, 1100), "white")
    for name, fmt, media_type in (("png", "PNG", "image/png"), ("pdf", "PDF", "application/pdf")):
        buf = io.BytesIO()
        image.save(buf, fmt)
        model = Model(GOOD)
        result = imp.ImportHandler(model, 0)(_NoDB(), _task(buf.getvalue(), media_type))
        assert result["scanned"], name
        parts = model.calls[0][1]["content"]
        assert parts[1]["image_url"]["url"].startswith("data:image/jpeg;base64,"), name


def test_one_repair_turn_with_the_engine_messages() -> None:
    model = Model(BAD, GOOD)
    result = imp.ImportHandler(model, 0)(_NoDB(), _task(_pdf()))
    assert result["valid"] and result["repaired"] and result["tokens"] == 2000
    repair = model.calls[1][-1]["content"]
    assert "start_date" in repair and model.calls[1][-2] == {"role": "assistant", "content": BAD}


def test_still_invalid_after_the_repair_is_returned_for_the_user_to_fix() -> None:
    result = imp.ImportHandler(Model(BAD, BAD), 0)(_NoDB(), _task(_pdf()))
    assert not result["valid"] and "start_date: someday" in result["yaml"]
    # Unreadable YAML twice: the model's own text comes back.
    result = imp.ImportHandler(Model("cv: [", "cv: ["), 0)(_NoDB(), _task(_pdf()))
    assert not result["valid"] and result["yaml"] == "cv: [\n"


def test_unreadable_files_and_disabled_ai_fail_at_once() -> None:
    handler = imp.ImportHandler(Model(), 0)
    for data, media_type in ((b"%PDF-1.4 nope", "application/pdf"), (b"x", "text/plain")):
        with pytest.raises(PermanentError, match=imp.UNREADABLE):
            handler(_NoDB(), _task(data, media_type))
    with pytest.raises(PermanentError, match=imp.AI_UNAVAILABLE):
        imp.ImportHandler(None, 0)(_NoDB(), _task(_pdf()))
    with pytest.raises(PermanentError, match="invalid import payload"):
        handler(_NoDB(), Task(uuid.uuid4(), None, "import", {"file": "%%%"}, 1, 2))


def test_long_and_large_files_are_unreadable() -> None:
    from PIL import Image

    pages = [Image.new("RGB", (60, 80), "white") for _ in range(extract.MAX_PAGES + 1)]
    buf = io.BytesIO()
    pages[0].save(buf, "PDF", save_all=True, append_images=pages[1:])
    with pytest.raises(extract.Unreadable, match="more than"):
        extract.read(buf.getvalue(), "application/pdf")
    with pytest.raises(extract.Unreadable, match="larger than 5 MB"):
        extract.read(b"0" * (extract.MAX_FILE_BYTES + 1), "application/pdf")


def test_provider_errors_retry_or_fail() -> None:
    temporary = imp.ImportHandler(Model(error=ProviderError("HTTP 503", retryable=True)), 0)
    with pytest.raises(ProviderError):
        temporary(_NoDB(), _task(_pdf()))
    refused = imp.ImportHandler(Model(error=ProviderError("HTTP 400", retryable=False)), 0)
    with pytest.raises(PermanentError, match=imp.AI_UNAVAILABLE):
        refused(_NoDB(), _task(_pdf()))


# --------------------------------------------------------------------------- database


def _user(conn: psycopg.Connection) -> uuid.UUID:
    user = uuid.uuid4()
    conn.execute("INSERT INTO users (id, email) VALUES (%s, %s)", (user, f"{user}@example.test"))
    return user


def _insert(conn: psycopg.Connection, task: Task, status: str = "queued", result=None) -> None:
    conn.execute(
        "INSERT INTO tasks (id, user_id, kind, payload, status, result)"
        " VALUES (%s, %s, 'import', %s, %s, %s)",
        (task.id, task.user_id, Jsonb(task.payload), status, Jsonb(result) if result else None),
    )


def test_the_file_leaves_the_payload_once_the_task_ends(conn: psycopg.Connection) -> None:
    user = _user(conn)
    ok, broken = _task(_pdf(), user=user), _task(b"%PDF nope", user=user)
    for t in (ok, broken):
        _insert(conn, t)
    imp.ImportHandler(Model(GOOD), 0)(conn, ok)
    with pytest.raises(PermanentError):
        imp.ImportHandler(Model(), 0)(conn, broken)
    rows = conn.execute("SELECT payload ? 'file', payload ->> 'locale' FROM tasks").fetchall()
    assert rows == [(False, "es"), (False, "es")]


def test_the_ai_quota_stops_an_import(conn: psycopg.Connection) -> None:
    user = _user(conn)
    used = Task(uuid.uuid4(), user, "translate", {}, 1, 3)
    conn.execute(
        "INSERT INTO tasks (id, user_id, kind, payload, status, result)"
        " VALUES (%s, %s, 'translate', '{}', 'done', %s)",
        (used.id, user, Jsonb({"tokens": 900})),
    )
    t = _task(_pdf(), user=user)
    _insert(conn, t)
    model = Model(GOOD)
    with pytest.raises(PermanentError, match=ai_quota.QUOTA_EXCEEDED):
        imp.ImportHandler(model, 1000)(conn, t)
    assert model.calls == []
    assert imp.ImportHandler(Model(GOOD), 100_000)(conn, _task(_pdf(), user=user))["valid"]


def test_forget_drops_leftover_files_and_old_yaml(conn: psycopg.Connection) -> None:
    user = _user(conn)
    stale, fresh, died = (_task(b"x", user=user) for _ in range(3))
    _insert(conn, stale, "done", {"tokens": 5, "yaml": "cv: {}"})
    _insert(conn, fresh, "done", {"tokens": 5, "yaml": "cv: {}"})
    _insert(conn, died, "failed")
    conn.execute(
        "UPDATE tasks SET updated_at = now() - interval '2 days' WHERE id = %s", (stale.id,)
    )
    imp.forget(conn)
    rows = {
        r[0]: r[1:]
        for r in conn.execute(
            "SELECT id, payload ? 'file', result ? 'yaml', result ->> 'tokens' FROM tasks"
        )
    }
    # Files left by a worker that died go; the YAML only once a day has passed.
    assert rows[stale.id] == (False, False, "5")
    assert rows[fresh.id] == (False, True, "5")
    assert rows[died.id] == (False, None, None)
