"""Per-user monthly quota shared by every AI operation (ADR-014).

Each finished AI task records the model tokens it used as ``result.tokens``; a user's
usage is the sum over their ``done`` tasks of the calendar month, whatever the task kind.
``AI_MONTHLY_TOKENS_PER_USER`` (0 = no limit) caps it. The API refuses new requests once
it is used up; the engine checks again with an estimate before calling the model.
"""

from __future__ import annotations

import uuid

import psycopg

QUOTA_EXCEEDED = "AI_QUOTA_EXCEEDED"
DEFAULT_MONTHLY_TOKENS = 200_000


class QuotaExceeded(Exception):
    pass


def used_this_month(conn: psycopg.Connection, user_id: uuid.UUID) -> int:
    (used,) = conn.execute(
        """
        SELECT coalesce(sum((result ->> 'tokens')::bigint), 0)
        FROM tasks
        WHERE user_id = %s AND status = 'done' AND result ? 'tokens'
          AND created_at >= date_trunc('month', now())
        """,
        (user_id,),
    ).fetchone()
    return int(used)


def check(conn: psycopg.Connection, user_id: uuid.UUID | None, limit: int, estimate: int) -> None:
    """Raise QuotaExceeded when ``estimate`` more tokens would pass the user's monthly limit."""
    if limit <= 0 or estimate <= 0 or user_id is None:
        return
    used = used_this_month(conn, user_id)
    if used + estimate > limit:
        raise QuotaExceeded(
            f"{QUOTA_EXCEEDED}: this needs about {estimate} AI tokens and "
            f"{max(limit - used, 0)} of {limit} are left this month"
        )
