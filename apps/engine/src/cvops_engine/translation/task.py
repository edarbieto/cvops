"""The ``translate`` task (ADR-007): fill one secondary locale of a version.

Payload: ``{cv_id, version_id, source_locale, target_locale}``. The API creates the
target content row as ``pending`` in the same transaction as the task.

1. Translatable leaves of the primary content are looked up in the translation memory
   by source hash; hits are reused (this is where manual corrections survive).
2. Misses go to the provider in one batch, after the per-user monthly quota check.
3. The target YAML is the primary with its leaves replaced (section titles renamed),
   and the previous target version's ``locale`` and ``settings`` blocks, or just the
   target language when there is none.
4. A leaf whose source changed while its previous translation was manual is flagged in
   ``needs_review``; so is a leaf the provider broke, which keeps the source text.
5. The content row becomes ``done``, new machine translations join the memory (never
   replacing a manual one), and the target draft follows when it has no unsaved changes.
"""

from __future__ import annotations

import contextlib
import hashlib
import io
import uuid
from dataclasses import dataclass, field
from typing import Any

import psycopg
import ruamel.yaml
from psycopg.types.json import Jsonb

from cvops_engine import locales, sample
from cvops_engine.queue import Task
from cvops_engine.translation import batch
from cvops_engine.translation.providers import ProviderError, TranslationProvider
from cvops_engine.worker import PermanentError

QUOTA_EXCEEDED = "TRANSLATION_QUOTA_EXCEEDED"


@dataclass
class _Memory:
    target: str
    origin: str  # "machine" | "manual"


@dataclass
class _Plan:
    """What the new target content is made of, leaf by leaf."""

    texts: dict[tuple, str] = field(default_factory=dict)
    origins: dict[str, str] = field(default_factory=dict)
    needs_review: list[str] = field(default_factory=list)


def _yaml() -> ruamel.yaml.YAML:
    y = ruamel.yaml.YAML()  # round-trip: keeps comments, order and scalar styles
    y.preserve_quotes = True
    y.width = 4096  # never re-wrap long lines
    y.indent(mapping=2, sequence=4, offset=2)  # rendercv's own layout
    return y


def _hash(text: str) -> bytes:
    return bytes.fromhex(locales.source_hash(text))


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

    # --- steps ------------------------------------------------------------------------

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
            SELECT v.number, src.content, dst.translation_status
            FROM cv_versions v
            JOIN cv_version_contents src ON src.version_id = v.id AND src.locale = %(source)s
            JOIN cv_version_contents dst ON dst.version_id = v.id AND dst.locale = %(target)s
            WHERE v.id = %(version)s AND v.cv_id = %(cv)s
            """,
            {"version": version_id, "cv": cv_id, "source": source, "target": target},
        ).fetchone()
        if row is None or row[1] is None:
            raise PermanentError("the version or its content no longer exists")
        number, primary, status = row
        if status == "done":
            return {"chars": 0, "skipped": "already translated"}

        previous = conn.execute(
            """
            SELECT src.content, dst.content
            FROM cv_versions v
            JOIN cv_version_contents src ON src.version_id = v.id AND src.locale = %(source)s
            JOIN cv_version_contents dst ON dst.version_id = v.id AND dst.locale = %(target)s
            WHERE v.cv_id = %(cv)s AND v.number < %(number)s AND dst.content IS NOT NULL
            ORDER BY v.number DESC
            LIMIT 1
            """,
            {"cv": cv_id, "number": number, "source": source, "target": target},
        ).fetchone()

        document = _yaml().load(primary)
        items = locales.leaf_items(document)
        prev_sources = (
            {path: text for path, text in locales.leaf_items(_yaml().load(previous[0]))}
            if previous
            else {}
        )
        memory = self._memory(
            conn, cv_id, target, [t for _, t in items] + list(prev_sources.values())
        )

        plan = _Plan()
        misses: list[str] = []
        for path, text in items:
            key = locales.format_path(path)
            hit = memory.get(_hash(text))
            if hit is not None:
                plan.texts[path], plan.origins[key] = hit.target, hit.origin
            elif text not in misses:
                misses.append(text)
            before = prev_sources.get(path)
            if before is not None and before != text:
                prior = memory.get(_hash(before))
                if prior is not None and prior.origin == "manual":
                    plan.needs_review.append(key)

        chars = batch.characters(misses)
        self._check_quota(conn, task, chars)
        translated: dict[str, str | None] = {}
        if misses:
            try:
                result = batch.translate(self.provider, misses, source, target)
            except ProviderError as exc:
                if exc.retryable:
                    raise
                raise PermanentError(str(exc)) from exc
            translated = dict(zip(misses, result.texts, strict=True))
            chars = result.chars

        new_memory: list[tuple[str, str]] = []
        for path, text in items:
            if path in plan.texts:
                continue
            key = locales.format_path(path)
            out = translated.get(text)
            if out is None:  # the provider broke this text's markup
                plan.texts[path], plan.origins[key] = text, "copied"
                plan.needs_review.append(key)
            else:
                plan.texts[path], plan.origins[key] = out, "machine"
                new_memory.append((text, out))

        content = self._build(document, plan, target, previous[1] if previous else None)
        self._store(conn, cv_id, version_id, number, target, content, plan, new_memory)
        return {"chars": chars, "hits": len(items) - len(new_memory), "misses": len(misses)}

    def _memory(
        self, conn: psycopg.Connection, cv_id: uuid.UUID, target: str, texts: list[str]
    ) -> dict[bytes, _Memory]:
        hashes = list({_hash(t) for t in texts})
        rows = conn.execute(
            """
            SELECT source_hash, target_text, origin FROM translation_memory
            WHERE cv_id = %s AND locale = %s AND source_hash = ANY(%s)
            """,
            (cv_id, target, hashes),
        ).fetchall()
        return {bytes(h): _Memory(t, o) for h, t, o in rows}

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

    def _build(self, document, plan: _Plan, target: str, previous_target: str | None) -> str:
        cv = document["cv"]
        sections = cv.get("sections")
        keys = list(sections.keys()) if isinstance(sections, dict) else []
        renames: dict[int, str] = {}
        for path, text in plan.texts.items():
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
        for i, title in sorted(renames.items()):
            if title == keys[i]:
                continue
            if title in sections:  # two sections would share a title: keep the source one
                plan.needs_review.append(locales.format_path(("cv", "sections", i, "title")))
                plan.origins[locales.format_path(("cv", "sections", i, "title"))] = "copied"
                continue
            value = sections.pop(keys[i])
            sections.insert(i, title, value)
            keys[i] = title

        previous = _yaml().load(previous_target) if previous_target else None
        for block in ("locale", "settings"):
            if isinstance(previous, dict) and block in previous:
                document[block] = previous[block]
        if not (isinstance(previous, dict) and "locale" in previous):
            document["locale"] = {"language": sample.rendercv_language(target)}

        out = io.StringIO()
        _yaml().dump(document, out)
        return out.getvalue()

    def _store(
        self,
        conn: psycopg.Connection,
        cv_id: uuid.UUID,
        version_id: uuid.UUID,
        number: int,
        target: str,
        content: str,
        plan: _Plan,
        new_memory: list[tuple[str, str]],
    ) -> None:
        provider = self.provider.name if self.provider else None
        with conn.transaction():
            updated = conn.execute(
                """
                UPDATE cv_version_contents
                SET content = %(content)s, content_sha256 = %(sha)s, origin = 'machine',
                    translation_status = 'done', leaf_origins = %(origins)s,
                    needs_review = %(review)s, provider = %(provider)s, updated_at = now()
                WHERE version_id = %(version)s AND locale = %(target)s
                  AND translation_status IN ('pending', 'failed')
                """,
                {
                    "content": content,
                    "sha": hashlib.sha256(content.encode("utf-8")).digest(),
                    "origins": Jsonb(plan.origins),
                    "review": Jsonb(sorted(set(plan.needs_review))),
                    "provider": provider,
                    "version": version_id,
                    "target": target,
                },
            ).rowcount
            if updated == 0:
                return  # finished meanwhile by another run
            seen: set[bytes] = set()
            for source_text, target_text in new_memory:
                h = _hash(source_text)
                if h in seen:
                    continue
                seen.add(h)
                conn.execute(
                    """
                    INSERT INTO translation_memory
                        (id, cv_id, locale, source_hash, source_text, target_text, origin, provider)
                    VALUES (%s, %s, %s, %s, %s, %s, 'machine', %s)
                    ON CONFLICT (cv_id, locale, source_hash) DO NOTHING
                    """,
                    (uuid.uuid4(), cv_id, target, h, source_text, target_text, provider),
                )
            # The draft follows unless it holds unsaved work: untouched since the locale
            # was added, or identical to an older version's content.
            conn.execute(
                """
                UPDATE cv_drafts d
                SET content = %(content)s, base_version_id = %(version)s,
                    revision = d.revision + 1, updated_at = now()
                WHERE d.cv_id = %(cv)s AND d.locale = %(target)s
                  AND ((d.base_version_id IS NULL AND d.revision = 1)
                       OR EXISTS (SELECT 1
                                  FROM cv_version_contents vc
                                  JOIN cv_versions bv ON bv.id = vc.version_id
                                  WHERE vc.version_id = d.base_version_id
                                    AND vc.locale = d.locale AND vc.content = d.content
                                    AND bv.number < %(number)s))
                """,
                {
                    "content": content,
                    "version": version_id,
                    "cv": cv_id,
                    "target": target,
                    "number": number,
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
