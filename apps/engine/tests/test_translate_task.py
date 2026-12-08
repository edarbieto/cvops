from __future__ import annotations

import uuid

import psycopg
import pytest
from psycopg.types.json import Jsonb

from cvops_engine import locales, queue, render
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

    def translate(self, texts, source, target):
        if self.error:
            raise self.error
        self.calls.append(list(texts))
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
        for locale in ("en", "es"):
            conn.execute(
                "INSERT INTO cv_locales (cv_id, locale) VALUES (%s, %s)", (self.cv, locale)
            )
            conn.execute(
                "INSERT INTO cv_drafts (cv_id, locale, content) VALUES (%s, %s, %s)",
                (self.cv, locale, PRIMARY),
            )

    def version(self, number: int, primary: str) -> uuid.UUID:
        """Version ``number`` with ``primary`` and a pending Spanish row."""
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
            """SELECT content, translation_status, leaf_origins, needs_review, provider
               FROM cv_version_contents WHERE version_id = %s AND locale = 'es'""",
            (vid,),
        ).fetchone()
        return dict(zip(["content", "status", "origins", "review", "provider"], row, strict=True))

    def draft(self) -> tuple[str, uuid.UUID | None]:
        return self.conn.execute(
            "SELECT content, base_version_id FROM cv_drafts WHERE cv_id = %s AND locale = 'es'",
            (self.cv,),
        ).fetchone()


@pytest.fixture
def fx(conn: psycopg.Connection) -> Fixture:
    return Fixture(conn)


def test_first_translation_builds_a_valid_mirrored_locale(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    provider = Spanish()

    result = fx.run(TranslateHandler(provider, 0), v1)

    c = fx.content(v1)
    assert c["status"] == "done" and c["provider"] == "fake" and c["review"] == []
    es = c["content"]
    assert "experiencia:" in es and "position: Ingeniera sénior" in es
    assert "Reduje la latencia con **caché**" in es
    assert "[el artículo](https://example.com/post)" in es
    assert "company: Acme" in es and "language: spanish" in es
    assert render.validate(es).valid
    assert locales.check_structure(es, PRIMARY).valid
    assert set(c["origins"].values()) == {"machine"}
    assert len(provider.calls) == 1 and result["chars"] > 0 and result["misses"] == 5
    # The untouched draft follows the new content.
    assert fx.draft() == (es, v1)


def test_memory_hits_skip_the_provider_and_keep_manual_fixes(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    fx.run(TranslateHandler(Spanish(), 0), v1)
    fx.conn.execute(
        """UPDATE translation_memory SET target_text = 'Jefa de ingeniería', origin = 'manual'
           WHERE cv_id = %s AND source_text = 'Senior engineer'""",
        (fx.cv,),
    )

    v2 = fx.version(2, PRIMARY.replace("Cut latency", "Cut cost"))
    provider = Spanish()
    result = fx.run(TranslateHandler(provider, 0), v2)

    c = fx.content(v2)
    assert "position: Jefa de ingeniería" in c["content"]
    assert c["origins"]["cv.sections[0].entries[0].position"] == "manual"
    assert provider.calls == [["Cut cost with <b>caching</b>"]]
    assert result["misses"] == 1


def test_changed_source_of_a_manual_translation_needs_review(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    fx.run(TranslateHandler(Spanish(), 0), v1)
    fx.conn.execute(
        "UPDATE translation_memory SET origin = 'manual'"
        " WHERE cv_id = %s AND source_text = 'Senior engineer'",
        (fx.cv,),
    )

    v2 = fx.version(2, PRIMARY.replace("Senior engineer", "Staff engineer"))
    fx.run(TranslateHandler(Spanish(), 0), v2)

    c = fx.content(v2)
    assert c["review"] == ["cv.sections[0].entries[0].position"]
    assert "position: Ingeniera staff" in c["content"]


def test_broken_markup_keeps_the_source_and_flags_it(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)

    fx.run(TranslateHandler(Spanish(broken={'See <a i="0">the post</a>'}), 0), v1)

    c = fx.content(v1)
    path = "cv.sections[0].entries[0].highlights[1]"
    assert c["review"] == [path] and c["origins"][path] == "copied"
    assert "See [the post](https://example.com/post)" in c["content"]
    remembered = fx.conn.execute(
        "SELECT count(*) FROM translation_memory WHERE cv_id = %s AND source_text LIKE 'See%%'",
        (fx.cv,),
    ).fetchone()[0]
    assert remembered == 0


def test_draft_with_unsaved_changes_is_left_alone(fx: Fixture) -> None:
    fx.conn.execute(
        "UPDATE cv_drafts SET content = 'my edit', revision = 2 WHERE cv_id = %s AND locale = 'es'",
        (fx.cv,),
    )
    v1 = fx.version(1, PRIMARY)

    fx.run(TranslateHandler(Spanish(), 0), v1)

    assert fx.draft() == ("my edit", None)


def test_quota_is_enforced_per_user_and_month(fx: Fixture) -> None:
    v1 = fx.version(1, PRIMARY)
    used = fx.run(TranslateHandler(Spanish(), 0), v1)["chars"]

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
