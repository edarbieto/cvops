"""The ``translate`` task (ADR-007): machine-translate the base content of a saved version.

Payload: ``{cv_id, version_id, source_locale, target_locale}``. The API creates or resets
the target content row as ``pending`` in the same transaction as the task.

1. The translatable leaves of the base content (``locales.leaf_items``) go to the
   provider in one batch, after the per-user monthly quota check. Each distinct text is
   sent once.
2. The target YAML is the base document with those leaves replaced (section titles
   renamed) and ``locale`` set to the target language; everything else is kept.
3. A text whose markup the provider broke keeps its source text; the task result counts
   them (``untranslated``) so the user knows to look.
4. The row becomes ``done`` with a new revision. The user then edits it freely.
"""

from __future__ import annotations

import contextlib
import hashlib
import io
import uuid
from typing import Any

import psycopg
import ruamel.yaml

from cvops_engine import locales, sample
from cvops_engine.queue import Task
from cvops_engine.translation import batch
from cvops_engine.translation.providers import ProviderError, TranslationProvider
from cvops_engine.worker import PermanentError

QUOTA_EXCEEDED = "TRANSLATION_QUOTA_EXCEEDED"


def _yaml() -> ruamel.yaml.YAML:
    y = ruamel.yaml.YAML()  # round-trip: keeps comments, order and scalar styles
    y.preserve_quotes = True
    y.width = 4096  # never re-wrap long lines
    y.indent(mapping=2, sequence=4, offset=2)  # rendercv's own layout
    return y


class TranslateHandler:
    def __init__(self, provider: TranslationProvider | None, monthly_chars: int) -> None:
        self.provider = provider
        self.monthly_chars = monthly_chars  # 0 disables the quota

    def __call__(self, conn: psycopg.Connection, task: Task) -> dict[str, Any]:
        try:
            return self._run(conn, task)
        except PermanentError:
            self._fail(conn, task)
            raise
        except Exception:
            if task.attempts >= task.max_attempts:
                self._fail(conn, task)  # the queue gives up after this run
            raise

    def _run(self, conn: psycopg.Connection, task: Task) -> dict[str, Any]:
        p = task.payload
        try:
            cv_id, version_id = uuid.UUID(p["cv_id"]), uuid.UUID(p["version_id"])
            source, target = str(p["source_locale"]), str(p["target_locale"])
        except (KeyError, TypeError, ValueError) as exc:
            raise PermanentError(f"invalid translate payload: {exc}") from exc
        if self.provider is None:
            raise PermanentError("translation is disabled on this instance")
        if not self.provider.supports(target):
            raise PermanentError(f"the translation provider does not support {target!r}")

        row = conn.execute(
            """
            SELECT src.content, dst.translation_status
            FROM cv_versions v
            JOIN cv_version_contents src ON src.version_id = v.id AND src.locale = %(source)s
            JOIN cv_version_contents dst ON dst.version_id = v.id AND dst.locale = %(target)s
            WHERE v.id = %(version)s AND v.cv_id = %(cv)s
            """,
            {"version": version_id, "cv": cv_id, "source": source, "target": target},
        ).fetchone()
        if row is None or row[0] is None:
            raise PermanentError("the version or its translation no longer exists")
        base, status = row
        if status != "pending":
            return {"chars": 0, "skipped": f"translation is {status}"}

        document = _yaml().load(base)
        items = locales.leaf_items(document)
        texts = list(dict.fromkeys(text for _, text in items))  # distinct, in order

        chars = batch.characters(texts)
        self._check_quota(conn, task, chars)
        translated: dict[str, str | None] = {}
        if texts:
            try:
                result = batch.translate(self.provider, texts, source, target)
            except ProviderError as exc:
                if exc.retryable:
                    raise
                raise PermanentError(str(exc)) from exc
            translated = dict(zip(texts, result.texts, strict=True))
            chars = result.chars

        replacements: dict[tuple, str] = {}
        untranslated = 0
        for path, text in items:
            out = translated.get(text)
            if out is None:  # the provider broke this text's markup: keep the source
                untranslated += 1
                out = text
            replacements[path] = out

        untranslated += self._apply(document, replacements, target)
        out = io.StringIO()
        _yaml().dump(document, out)
        self._store(conn, version_id, target, out.getvalue())
        return {"chars": chars, "texts": len(texts), "untranslated": untranslated}

    def _check_quota(self, conn: psycopg.Connection, task: Task, chars: int) -> None:
        if self.monthly_chars <= 0 or chars == 0 or task.user_id is None:
            return
        (used,) = conn.execute(
            """
            SELECT coalesce(sum((result ->> 'chars')::int), 0)
            FROM tasks
            WHERE user_id = %s AND kind = 'translate' AND status = 'done'
              AND created_at >= date_trunc('month', now())
            """,
            (task.user_id,),
        ).fetchone()
        if used + chars > self.monthly_chars:
            raise PermanentError(
                f"{QUOTA_EXCEEDED}: this translation needs {chars} characters and "
                f"{max(self.monthly_chars - used, 0)} of {self.monthly_chars} are left this month"
            )

    @staticmethod
    def _apply(document, replacements: dict[tuple, str], target: str) -> int:
        """Write the translated leaves into ``document`` and set its language. Returns how
        many section titles kept their source text because two would collide."""
        cv = document["cv"]
        sections = cv.get("sections")
        keys = list(sections.keys()) if isinstance(sections, dict) else []
        renames: dict[int, str] = {}
        for path, text in replacements.items():
            match path:
                case ("cv", field_name):
                    cv[field_name] = text
                case ("cv", "sections", int(i), "title"):
                    renames[i] = text
                case ("cv", "sections", int(i), "entries", int(j)):
                    sections[keys[i]][j] = text
                case ("cv", "sections", int(i), "entries", int(j), *rest):
                    node = sections[keys[i]][j]
                    for part in rest[:-1]:
                        node = node[part]
                    node[rest[-1]] = text
        collisions = 0
        for i, title in sorted(renames.items()):
            if title == keys[i]:
                continue
            if title in sections:  # two sections would share a title: keep the source one
                collisions += 1
                continue
            value = sections.pop(keys[i])
            sections.insert(i, title, value)
            keys[i] = title
        # rendercv's built-in strings (month names, "present") follow the target language;
        # phrases customised for the source language do not carry over.
        document["locale"] = {"language": sample.rendercv_language(target)}
        return collisions

    def _store(
        self, conn: psycopg.Connection, version_id: uuid.UUID, target: str, content: str
    ) -> None:
        conn.execute(
            """
            UPDATE cv_version_contents
            SET content = %(content)s, content_sha256 = %(sha)s, translation_status = 'done',
                provider = %(provider)s, revision = revision + 1, updated_at = now()
            WHERE version_id = %(version)s AND locale = %(target)s
              AND translation_status = 'pending'
            """,
            {
                "content": content,
                "sha": hashlib.sha256(content.encode("utf-8")).digest(),
                "provider": self.provider.name if self.provider else None,
                "version": version_id,
                "target": target,
            },
        )

    def _fail(self, conn: psycopg.Connection, task: Task) -> None:
        with contextlib.suppress(KeyError, TypeError, ValueError):
            conn.execute(
                """
                UPDATE cv_version_contents SET translation_status = 'failed', updated_at = now()
                WHERE version_id = %s AND locale = %s AND translation_status = 'pending'
                """,
                (uuid.UUID(task.payload["version_id"]), str(task.payload["target_locale"])),
            )
