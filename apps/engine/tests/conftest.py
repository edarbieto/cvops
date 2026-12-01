"""Shared fixtures. ``database_url`` gives each test a fresh database migrated with the
API's goose migrations (the single source of the schema).

Database tests are skipped when TEST_DATABASE_URL is unset or unreachable, unless
CVOPS_REQUIRE_DB=1 (CI), in which case they fail — same rule as the API tests.
"""

from __future__ import annotations

import os
import pathlib
import secrets
from collections.abc import Iterator

import psycopg
import pytest
from psycopg.conninfo import conninfo_to_dict, make_conninfo

MIGRATIONS = pathlib.Path(__file__).resolve().parents[2] / "api/internal/db/migrations"


def _goose_up(path: pathlib.Path) -> str:
    text = path.read_text()
    return text.split("-- +goose Down", 1)[0].replace("-- +goose Up", "", 1)


@pytest.fixture
def database_url() -> Iterator[str]:
    base = os.environ.get("TEST_DATABASE_URL")
    required = os.environ.get("CVOPS_REQUIRE_DB") == "1"
    if not base:
        if required:
            pytest.fail("TEST_DATABASE_URL is required (CVOPS_REQUIRE_DB=1)")
        pytest.skip("TEST_DATABASE_URL not set")
    try:
        admin = psycopg.connect(base, autocommit=True, connect_timeout=3)
    except psycopg.OperationalError as exc:
        if required:
            pytest.fail(f"connect: {exc}")
        pytest.skip(f"database unreachable (start it with `make dev`): {exc}")

    name = f"cvops_test_{secrets.token_hex(8)}"
    admin.execute(f"CREATE DATABASE {name}")
    params = conninfo_to_dict(base)
    params["dbname"] = name
    url = make_conninfo(**params)
    try:
        with psycopg.connect(url, autocommit=True) as conn:
            for path in sorted(MIGRATIONS.glob("*.sql")):
                conn.execute(_goose_up(path))
        yield url
    finally:
        admin.execute(f"DROP DATABASE IF EXISTS {name} WITH (FORCE)")
        admin.close()


@pytest.fixture
def conn(database_url: str) -> Iterator[psycopg.Connection]:
    with psycopg.connect(database_url, autocommit=True) as c:
        yield c
