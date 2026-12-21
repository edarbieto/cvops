from __future__ import annotations

import hashlib
import stat
import uuid
from datetime import timedelta

import psycopg
import pytest

from cvops_engine import export, queue
from cvops_engine.artifacts import ExportHandler, parse_ttl
from cvops_engine.sample import sample_yaml
from cvops_engine.worker import PermanentError

CONTENT = sample_yaml("Jane Doe", "en")


def sha(text: str) -> str:
    return hashlib.sha256(text.encode()).hexdigest()


@pytest.fixture
def cv(conn: psycopg.Connection) -> dict:
    """A user with one CV whose draft and version 1 both hold CONTENT."""
    user, cv_id, version = uuid.uuid4(), uuid.uuid4(), uuid.uuid4()
    conn.execute("INSERT INTO users (id, email) VALUES (%s, 'a@example.test')", (user,))
    conn.execute(
        "INSERT INTO cvs (id, user_id, title, primary_locale) VALUES (%s, %s, 'CV', 'en')",
        (cv_id, user),
    )
    conn.execute("INSERT INTO cv_locales (cv_id, locale) VALUES (%s, 'en')", (cv_id,))
    conn.execute(
        "INSERT INTO cv_drafts (cv_id, locale, content) VALUES (%s, 'en', %s)", (cv_id, CONTENT)
    )
    conn.execute(
        """INSERT INTO cv_versions (id, cv_id, number, message, committed_locale, engine_version)
           VALUES (%s, %s, 1, 'v1', 'en', '2.8')""",
        (version, cv_id),
    )
    conn.execute(
        """INSERT INTO cv_version_contents
           (version_id, locale, content, content_sha256, origin, translation_status)
           VALUES (%s, 'en', %s, %s, 'manual', 'none')""",
        (version, CONTENT, bytes.fromhex(sha(CONTENT))),
    )
    return {"user": user, "cv": cv_id, "version": version}


def claimed_task(conn: psycopg.Connection, payload: dict) -> queue.Task:
    conn.execute(
        "INSERT INTO tasks (id, kind, payload) VALUES (%s, 'export', %s)",
        (uuid.uuid4(), psycopg.types.json.Jsonb(payload)),
    )
    task = queue.claim(conn, "w1")
    assert task is not None
    return task


def payload(cv: dict, fmt: str = "pdf", *, draft: bool = False, digest: str | None = None):
    ref = (
        {"draft": {"cv_id": str(cv["cv"]), "locale": "en"}}
        if draft
        else {"version_id": str(cv["version"]), "locale": "en"}
    )
    return {
        "user_id": str(cv["user"]),
        "content_sha256": digest or sha(CONTENT),
        "content_ref": ref,
        "format": fmt,
    }


def artifact(conn: psycopg.Connection, artifact_id: str) -> dict:
    cur = conn.cursor(row_factory=psycopg.rows.dict_row)
    return cur.execute("SELECT * FROM artifacts WHERE id = %s", (artifact_id,)).fetchone()


def test_parse_ttl() -> None:
    assert parse_ttl(None) == timedelta(days=7)
    assert parse_ttl("168h") == timedelta(days=7)
    assert parse_ttl("1h30m") == timedelta(minutes=90)
    for bad in ("7d", "abc", "0h", "1h junk"):
        with pytest.raises(ValueError):
            parse_ttl(bad)


def test_exports_a_version_to_a_stored_artifact(conn, cv, tmp_path) -> None:
    handler = ExportHandler(tmp_path, timedelta(hours=1))
    task = claimed_task(conn, payload(cv))

    result = handler(conn, task)

    a = artifact(conn, result["artifact_id"])
    assert a["format"] == "pdf" and a["media_type"] == "application/pdf"
    assert a["content_sha256"] == bytes.fromhex(sha(CONTENT)) and a["task_id"] == task.id
    data = (tmp_path / a["path"]).read_bytes()
    assert data.startswith(b"%PDF-") and len(data) == a["size_bytes"]
    assert not list(tmp_path.rglob(".tmp-*"))
    # The API reads it as another user.
    assert stat.S_IMODE((tmp_path / a["path"]).stat().st_mode) == 0o644


def test_exports_the_draft(conn, cv, tmp_path) -> None:
    result = ExportHandler(tmp_path)(conn, claimed_task(conn, payload(cv, "markdown", draft=True)))
    a = artifact(conn, result["artifact_id"])
    assert "Jane Doe" in (tmp_path / a["path"]).read_text()


def test_task_deleted_during_the_export_leaves_no_file(conn, cv, tmp_path, monkeypatch) -> None:
    task = claimed_task(conn, payload(cv, "markdown"))
    real = export.export

    def export_then_delete_account(content: str, fmt: str):
        out = real(content, fmt)
        conn.execute("DELETE FROM tasks WHERE id = %s", (task.id,))
        return out

    monkeypatch.setattr(export, "export", export_then_delete_account)
    with pytest.raises(PermanentError, match="deleted"):
        ExportHandler(tmp_path)(conn, task)
    assert not [p for p in tmp_path.rglob("*") if p.is_file()]


def test_changed_draft_fails_permanently(conn, cv, tmp_path) -> None:
    task = claimed_task(conn, payload(cv, draft=True, digest=sha("something else")))
    with pytest.raises(PermanentError, match="changed"):
        ExportHandler(tmp_path)(conn, task)


def test_invalid_payload_fails_permanently(conn, cv, tmp_path) -> None:
    task = claimed_task(conn, {"format": "pdf"})
    with pytest.raises(PermanentError, match="invalid export payload"):
        ExportHandler(tmp_path)(conn, task)


def test_identical_export_reuses_the_artifact(conn, cv, tmp_path) -> None:
    handler = ExportHandler(tmp_path)
    first = handler(conn, claimed_task(conn, payload(cv)))
    conn.execute("UPDATE artifacts SET expires_at = now() + interval '1 minute'")

    second = handler(conn, claimed_task(conn, payload(cv, draft=True)))

    assert second == first
    a = artifact(conn, first["artifact_id"])
    assert a["expires_at"] > a["created_at"] + timedelta(days=6)
    assert len(list(tmp_path.rglob("*.pdf"))) == 1


def test_missing_file_is_regenerated(conn, cv, tmp_path) -> None:
    handler = ExportHandler(tmp_path)
    first = handler(conn, claimed_task(conn, payload(cv)))
    (tmp_path / artifact(conn, first["artifact_id"])["path"]).unlink()

    second = handler(conn, claimed_task(conn, payload(cv)))

    assert second != first
    assert (tmp_path / artifact(conn, second["artifact_id"])["path"]).is_file()


def test_purge_deletes_expired_rows_and_files(conn, cv, tmp_path) -> None:
    handler = ExportHandler(tmp_path)
    old = handler(conn, claimed_task(conn, payload(cv, "pdf")))["artifact_id"]
    kept = handler(conn, claimed_task(conn, payload(cv, "html")))["artifact_id"]
    old_path = tmp_path / artifact(conn, old)["path"]
    conn.execute("UPDATE artifacts SET expires_at = now() - interval '1 s' WHERE id = %s", (old,))

    handler.purge_expired(conn)

    assert artifact(conn, old) is None and not old_path.exists()
    assert (tmp_path / artifact(conn, kept)["path"]).is_file()
