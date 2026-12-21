"""Export task handler and artifact storage.

Artifacts are content-addressed: one row per (YAML sha256, format, engine version), its
file at ``<root>/<sha[:2]>/<sha>-<artifact id>.<ext>``, written atomically. Each artifact expires
``ttl`` after its last export; ``purge_expired`` deletes the row and the file.

Payload (api.md "Task payloads", kind ``export``)::

    {"user_id": "…", "content_sha256": "<hex>", "format": "pdf",
     "content_ref": {"version_id": "…", "locale": "es"} | {"draft": {"cv_id": "…", "locale": "es"}}}
"""

from __future__ import annotations

import hashlib
import logging
import os
import pathlib
import re
import tempfile
import uuid
from datetime import timedelta
from typing import Any

import psycopg

from cvops_engine import engine_version, export
from cvops_engine.queue import Task
from cvops_engine.worker import PermanentError

logger = logging.getLogger(__name__)

DEFAULT_TTL = timedelta(days=7)
_DURATION = re.compile(r"(\d+)(h|m|s)")


def parse_ttl(value: str | None) -> timedelta:
    """Parse ARTIFACT_TTL in Go duration style (``168h``, ``90m``, ``1h30m``)."""
    if not value:
        return DEFAULT_TTL
    parts = _DURATION.findall(value)
    if not parts or "".join(n + u for n, u in parts) != value:
        raise ValueError(f"ARTIFACT_TTL must look like 168h or 90m, got {value!r}")
    unit = {"h": "hours", "m": "minutes", "s": "seconds"}
    ttl = sum((timedelta(**{unit[u]: int(n)}) for n, u in parts), timedelta())
    if ttl <= timedelta(0):
        raise ValueError("ARTIFACT_TTL must be positive")
    return ttl


def _load_content(conn: psycopg.Connection, ref: dict[str, Any]) -> str | None:
    if "version_id" in ref:
        row = conn.execute(
            "SELECT content FROM cv_version_contents WHERE version_id = %s AND locale = %s",
            (ref["version_id"], ref["locale"]),
        ).fetchone()
    elif "draft" in ref:
        draft = ref["draft"]
        row = conn.execute(
            # The draft is in the CV's base language only.
            "SELECT d.content FROM cv_drafts d JOIN cvs c ON c.id = d.cv_id"
            " WHERE d.cv_id = %s AND d.locale = c.primary_locale AND c.primary_locale = %s",
            (draft["cv_id"], draft["locale"]),
        ).fetchone()
    else:
        raise PermanentError("content_ref must name a version or a draft")
    return row[0] if row else None


ARTIFACT_MODE = 0o644


def _write_atomic(path: pathlib.Path, data: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix=".tmp-")
    try:
        # mkstemp makes the file 0600, but the API serves it as another user (distroless
        # nonroot). The volume is mounted only here and read-only in the API.
        os.fchmod(fd, ARTIFACT_MODE)
        with os.fdopen(fd, "wb") as f:
            f.write(data)
        os.replace(tmp, path)
    except BaseException:
        pathlib.Path(tmp).unlink(missing_ok=True)
        raise


class ExportHandler:
    def __init__(self, root: pathlib.Path, ttl: timedelta = DEFAULT_TTL) -> None:
        self.root = root
        self.ttl = ttl

    def __call__(self, conn: psycopg.Connection, task: Task) -> dict[str, Any]:
        p = task.payload
        try:
            fmt, want, ref = p["format"], p["content_sha256"], p["content_ref"]
        except (KeyError, TypeError) as exc:
            raise PermanentError(f"invalid export payload: missing {exc}") from exc
        if fmt not in export.FORMATS:
            raise PermanentError(f"unknown export format {fmt!r}")

        content = _load_content(conn, ref)
        if content is None:
            raise PermanentError("the CV content no longer exists")
        digest = hashlib.sha256(content.encode("utf-8")).digest()
        if digest.hex() != want:
            raise PermanentError("the draft changed after the export was requested; export again")

        version = engine_version()
        key = {"sha": digest, "format": fmt, "engine": version, "ttl": self.ttl}
        if (existing := self._reuse(conn, key)) is not None:
            return {"artifact_id": str(existing)}

        try:
            out = export.export(content, fmt)
        except export.ExportError as exc:
            raise PermanentError(f"the CV is not valid: {exc}") from exc
        except export.ExportLimitError as exc:
            raise PermanentError(str(exc)) from exc

        artifact_id = uuid.uuid4()
        rel = f"{want[:2]}/{want}-{artifact_id}.{out.extension}"
        _write_atomic(self.root / rel, out.data)
        try:
            row = self._insert(conn, key, artifact_id, rel, out, task)
        except psycopg.errors.ForeignKeyViolation as exc:
            # The task went while compiling (its account was deleted): keep no orphan file.
            (self.root / rel).unlink(missing_ok=True)
            raise PermanentError("the task was deleted during the export") from exc
        if row is None:
            # A concurrent export of the same content won the race: use its artifact.
            (self.root / rel).unlink(missing_ok=True)
            if (existing := self._reuse(conn, key)) is None:
                raise RuntimeError("artifact vanished during a concurrent export")
            return {"artifact_id": str(existing)}
        return {"artifact_id": str(artifact_id)}

    def _insert(
        self,
        conn: psycopg.Connection,
        key: dict[str, Any],
        artifact_id: uuid.UUID,
        rel: str,
        out: export.ExportFile,
        task: Task,
    ) -> tuple[Any, ...] | None:
        """Record the artifact; None when one for the same content already exists."""
        return conn.execute(
            """
            INSERT INTO artifacts (id, content_sha256, format, engine_version, path, media_type,
                                   size_bytes, task_id, expires_at)
            VALUES (%(id)s, %(sha)s, %(format)s, %(engine)s, %(path)s, %(media)s, %(size)s,
                    %(task)s, now() + %(ttl)s)
            ON CONFLICT (content_sha256, format, engine_version) DO NOTHING
            RETURNING id
            """,
            key
            | {
                "id": artifact_id,
                "path": rel,
                "media": out.media_type,
                "size": len(out.data),
                "task": task.id,
            },
        ).fetchone()

    def _reuse(self, conn: psycopg.Connection, key: dict[str, Any]) -> uuid.UUID | None:
        """Extend and return an existing artifact for ``key`` whose file is present.

        Each file belongs to exactly one row (its path contains the row id), and the
        expiry bump is atomic with the purge's DELETE, so a reused file is never unlinked
        under us."""
        row = conn.execute(
            """
            UPDATE artifacts
            SET expires_at = CASE WHEN expires_at IS NULL THEN NULL ELSE now() + %(ttl)s END
            WHERE content_sha256 = %(sha)s AND format = %(format)s AND engine_version = %(engine)s
            RETURNING id, path
            """,
            key,
        ).fetchone()
        if row is None:
            return None
        artifact_id, rel = row
        if (self.root / rel).is_file():
            return artifact_id
        logger.warning("artifact %s lost its file %s; regenerating", artifact_id, rel)
        conn.execute("DELETE FROM artifacts WHERE id = %s", (artifact_id,))
        return None

    def purge_expired(self, conn: psycopg.Connection) -> None:
        """Delete expired artifacts: the row first (so the API stops serving it), then
        the file."""
        rows = conn.execute(
            "DELETE FROM artifacts WHERE expires_at < now() RETURNING path"
        ).fetchall()
        for (rel,) in rows:
            (self.root / rel).unlink(missing_ok=True)
        if rows:
            logger.info("deleted %d expired artifacts", len(rows))
