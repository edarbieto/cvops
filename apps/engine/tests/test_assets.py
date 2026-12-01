from fastapi.testclient import TestClient

from cvops_engine import assets
from cvops_engine.http import create_app


def test_manifest_lists_packages_and_font_families():
    m = assets.manifest()
    assert "preview/rendercv/0.3.0/lib.typ" in m["packages"]
    assert any(p.startswith("preview/fontawesome/") for p in m["packages"])
    assert "SourceSans3-Regular.ttf" in m["fonts"]["Source Sans 3"]
    assert m["icon_family"] in m["fonts"]


def test_only_listed_files_are_served():
    client = TestClient(create_app())
    ok = client.get("/internal/assets/fonts/Source Sans 3/SourceSans3-Regular.ttf")
    assert ok.status_code == 200 and ok.headers["content-type"] == "font/ttf"
    assert client.get("/internal/assets/packages/preview/rendercv/0.3.0/lib.typ").status_code == 200
    for bad in [
        "fonts/Source Sans 3/OFL.txt",
        "packages/../../pyproject.toml",
        "packages/preview/../README.md",
        "/etc/passwd",
    ]:
        assert client.get(f"/internal/assets/{bad}").status_code == 404, bad
