from fastapi.testclient import TestClient

from cvops_engine.http import create_app


def test_healthz_reports_pinned_engine_version() -> None:
    client = TestClient(create_app())

    response = client.get("/healthz")

    assert response.status_code == 200
    assert response.json() == {"status": "ok", "engine_version": "2.8"}


def test_api_docs_are_not_exposed() -> None:
    client = TestClient(create_app())

    assert client.get("/docs").status_code == 404
    assert client.get("/openapi.json").status_code == 404
