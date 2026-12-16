from __future__ import annotations

import uuid

import psycopg
import pytest
from psycopg.types.json import Jsonb

from cvops_engine import queue, render
from cvops_engine.translation.providers import ProviderError
from cvops_engine.translation.task import QUOTA_EXCEEDED, TranslateHandler
from cvops_engine.worker import PermanentError

PRIMARY = """\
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
          - Cut latency with **caching**
          - See [the post](https://example.com/post)
design:
  theme: classic
"""

GLOSSARY = {
    "Backend engineer": "Ingeniera backend",
    "experience": "experiencia",
    "Senior engineer": "Ingeniera sénior",
    "Staff engineer": "Ingeniera staff",
    "Cut latency with <b>caching</b>": "Reduje la latencia con <b>caché</b>",
    'See <a i="0">the post</a>': 'Ver <a i="0">el artículo</a>',
}


class Spanish:
    name = "fake"

    def __init__(self, broken: set[str] | None = None, error: ProviderError | None = None):
        self.calls: list[list[str]] = []
        self.broken = broken or set()
        self.error = error

    def supports(self, locale: str) -> bool:
        return locale == "es"

    def translate(self, texts, source, target, meter=None):
        if self.error:
            raise self.error
        self.calls.append(list(texts))
        if meter is not None:
            meter.tokens += 100 + sum(len(t) for t in texts)
        return ["perdido" if t in self.broken else GLOSSARY.get(t, "ES " + t) for t in texts]


class Fixture:
    def __init__(self, conn: psycopg.Connection) -> None:
        self.conn = conn
        self.user, self.cv = uuid.uuid4(), uuid.uuid4()
        conn.execute("INSERT INTO users (id, email) VALUES (%s, 't@example.test')", (self.user,))
        conn.execute(
            "INSERT INTO cvs (id, user_id, title, primary_locale) VALUES (%s, %s, 'CV', 'en')",
            (self.cv, self.user),
        )
        conn.execute("INSERT INTO cv_locales (cv_id, locale) VALUES (%s, 'en')", (self.cv,))
        conn.execute(
            "INSERT INTO cv_drafts (cv_id, locale, content) VALUES (%s, 'en', %s)",
            (self.cv, PRIMARY),
        )

    def version(self, number: int, primary: str) -> uuid.UUID:
        """Version ``number`` with base content ``primary`` and a pending Spanish row."""
        vid = uuid.uuid4()
        self.conn.execute(
            """INSERT INTO cv_versions
                (id, cv_id, number, message, committed_locale, engine_version)
               VALUES (%s, %s, %s, 'm', 'en', '2.8')""",
            (vid, self.cv, number),
        )
        self.conn.execute(
            """INSERT INTO cv_version_contents
                (version_id, locale, content, origin, translation_status)
               VALUES (%s, 'en', %s, 'manual', 'none'), (%s, 'es', NULL, 'machine', 'pending')""",
            (vid, primary, vid),
        )
        return vid

    def run(self, handler: TranslateHandler, vid: uuid.UUID, *, last_attempt: bool = False):
        self.conn.execute(
            "INSERT INTO tasks (id, user_id, kind, payload, max_attempts)"
            " VALUES (%s, %s, 'translate', %s, %s)",
            (
                uuid.uuid4(),
                self.user,
                Jsonb(
                    {
                        "cv_id": str(self.cv),
                        "version_id": str(vid),
                        "source_locale": "en",
                        "target_locale": "es",
                    }
                ),
                1 if last_attempt else 3,
            ),
        )
        task = queue.claim(self.conn, "w1")
        assert task is not None
        result = handler(self.conn, task)
        queue.complete(self.conn, task, "w1", result)
        return result

    def content(self, vid: uuid.UUID) -> dict:
        row = self.conn.execute(
            """SELECT content, translation_status, provider, revision
               FROM cv_version_contents WHERE version_id = %s AND locale = 'es'""",
            (vid,),
        ).fetchone()
        return dict(zip(["content", "status", "provider", "revision"], row, strict=True))

    def draft(self) -> str:
        return self.conn.execute(
            "SELECT content FROM cv_drafts WHERE cv_id = %s", (self.cv,)
        ).fetchone()[0]


@pytest.fixture
def fx(conn: psycopg.Connection) -> Fixture:
    return Fixture(conn)


def test_translation_rewrites_prose_and_keeps_the_rest(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    provider = Spanish()

    result = fx.run(TranslateHandler(provider, 0), v1)

    c = fx.content(v1)
    assert c["status"] == "done" and c["provider"] == "fake" and c["revision"] == 2
    es = c["content"]
    assert "experiencia:" in es and "position: Ingeniera sénior" in es
    assert "Reduje la latencia con **caché**" in es
    assert "[el artículo](https://example.com/post)" in es
    assert "company: Acme" in es and "name: Jane Doe" in es and "language: spanish" in es
    assert render.validate(es).valid
    assert len(provider.calls) == 1 and result["chars"] > 0
    assert result["tokens"] == 100 + sum(len(t) for t in provider.calls[0])
    assert result["texts"] == 5 and result["untranslated"] == 0
    # The draft (base language) is never touched.
    assert fx.draft() == PRIMARY


def test_repeated_text_is_sent_once(fx: Fixture) -> None:
    twice = PRIMARY.replace("  - See [the post]", "  - Senior engineer\n          - See [the post]")
    v1 = fx.version(1, twice)
    provider = Spanish()

    fx.run(TranslateHandler(provider, 0), v1)

    assert provider.calls[0].count("Senior engineer") == 1
    assert fx.content(v1)["content"].count("Ingeniera sénior") == 2


def test_translating_again_starts_from_the_base(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    fx.run(TranslateHandler(Spanish(), 0), v1)
    # The user edits the translation, then asks for a new machine translation.
    fx.conn.execute(
        """UPDATE cv_version_contents
           SET content = NULL, translation_status = 'pending', revision = revision + 2
           WHERE version_id = %s AND locale = 'es'""",
        (v1,),
    )
    provider = Spanish()

    fx.run(TranslateHandler(provider, 0), v1)

    c = fx.content(v1)
    assert c["status"] == "done" and c["revision"] == 5 and "Ingeniera sénior" in c["content"]
    assert len(provider.calls[0]) == 5  # everything, no memory


def test_custom_source_phrases_do_not_carry_over(fx: Fixture) -> None:
    custom = PRIMARY.replace("design:", "locale:\n  language: english\n  present: now\ndesign:")
    v1 = fx.version(1, custom)

    fx.run(TranslateHandler(Spanish(), 0), v1)

    es = fx.content(v1)["content"]
    assert "language: spanish" in es and "present: now" not in es


def test_broken_markup_keeps_the_source_and_is_counted(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)

    result = fx.run(TranslateHandler(Spanish(broken={'See <a i="0">the post</a>'}), 0), v1)

    assert "See [the post](https://example.com/post)" in fx.content(v1)["content"]
    assert result["untranslated"] == 1


def test_finished_or_deleted_translations_are_left_alone(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    fx.conn.execute(
        """UPDATE cv_version_contents SET content = 'mine', translation_status = 'none',
           origin = 'manual' WHERE version_id = %s AND locale = 'es'""",
        (v1,),
    )
    assert fx.run(TranslateHandler(Spanish(), 0), v1)["tokens"] == 0
    assert fx.content(v1)["content"] == "mine"

    fx.conn.execute(
        "DELETE FROM cv_version_contents WHERE version_id = %s AND locale = 'es'", (v1,)
    )
    with pytest.raises(PermanentError, match="no longer exists"):
        fx.run(TranslateHandler(Spanish(), 0), v1)


def test_quota_is_enforced_per_user_and_month(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    used = fx.run(TranslateHandler(Spanish(), 0), v1)["tokens"]
    assert used > 0

    v2 = fx.version(2, PRIMARY.replace("Cut latency", "Cut cost"))
    with pytest.raises(PermanentError, match=QUOTA_EXCEEDED):
        fx.run(TranslateHandler(Spanish(), used + 5), v2)

    assert fx.content(v2)["status"] == "failed"


def test_provider_errors(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    temporary = Spanish(error=ProviderError("busy", retryable=True))

    with pytest.raises(ProviderError):
        fx.run(TranslateHandler(temporary, 0), v1)
    assert fx.content(v1)["status"] == "pending"  # retried by the queue

    with pytest.raises(ProviderError):
        fx.run(TranslateHandler(temporary, 0), v1, last_attempt=True)
    assert fx.content(v1)["status"] == "failed"


def test_disabled_provider_fails_the_content(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)

    with pytest.raises(PermanentError, match="disabled"):
        fx.run(TranslateHandler(None, 0), v1)

    assert fx.content(v1)["status"] == "failed"
