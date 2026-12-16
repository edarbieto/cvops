from fastapi.testclient import TestClient

from cvops_engine import engine_version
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


def test_render_typst_endpoint() -> None:
    client = TestClient(create_app())
    ok = client.post("/internal/render/typst", json={"content": "cv:\n  name: Jane Doe\n"})
    assert ok.status_code == 200
    assert "Jane Doe" in ok.json()["typst"] and ok.json()["diagnostics"] == []

    bad = client.post("/internal/render/typst", json={"content": "cv:\n  name: [x\n"})
    assert bad.status_code == 200
    body = bad.json()
    assert body["typst"] is None and body["diagnostics"][0]["severity"] == "error"


def test_validate_endpoint() -> None:
    client = TestClient(create_app())
    body = client.post("/internal/validate", json={"content": "cv:\n  photo: /etc/passwd\n"}).json()
    assert body["valid"] is False
    assert body["diagnostics"][0]["path"] == "cv.photo"
    assert body["engine_version"] == engine_version()


def test_oversized_content_returns_413() -> None:
    client = TestClient(create_app())
    response = client.post("/internal/validate", json={"content": "x" * (256 * 1024 + 1)})
    assert response.status_code == 413
    assert response.json()["error"]["code"] == "CONTENT_TOO_LARGE"


def test_sample_endpoint() -> None:
    client = TestClient(create_app())
    body = client.post("/internal/sample", json={"name": "Jane Doe", "locale": "es"}).json()
    assert "  name: Jane Doe\n" in body["content"]


def test_sample_in_a_theme() -> None:
    client = TestClient(create_app())
    body = client.post("/internal/sample", json={"locale": "en", "theme": "harvard"}).json()
    assert "theme: harvard" in body["content"]
    bad = client.post("/internal/sample", json={"locale": "en", "theme": "nope"})
    assert bad.status_code == 422
    assert bad.json()["error"]["code"] == "THEME_INVALID"
