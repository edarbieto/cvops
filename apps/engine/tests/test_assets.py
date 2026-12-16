from fastapi.testclient import TestClient

from cvops_engine import assets
from cvops_engine.http import create_app


def test_manifest_lists_packages_and_font_families():
    m = assets.manifest()
    assert "preview/rendercv/0.3.0/lib.typ" in m["packages"]
    assert any(p.startswith("preview/fontawesome/") for p in m["packages"])
    assert "SourceSans3-Regular.ttf" in m["fonts"]["Source Sans 3"]
    assert m["icon_family"] in m["fonts"]
    assert m["schema"].startswith("schema/rendercv-") and m["schema"].endswith(".json")
    licenses = {entry["name"]: entry for entry in m["licenses"]}
    assert licenses["@preview/rendercv"] == {
        "kind": "typst-package",
        "name": "@preview/rendercv",
        "version": "0.3.0",
        "files": ["packages/preview/rendercv/0.3.0/LICENSE"],
    }
    assert licenses["Source Sans 3"] == {
        "kind": "font",
        "name": "Source Sans 3",
        "files": ["fonts/Source Sans 3/OFL.txt"],
    }


def test_only_listed_files_are_served():
    client = TestClient(create_app())
    ok = client.get("/internal/assets/fonts/Source Sans 3/SourceSans3-Regular.ttf")
    assert ok.status_code == 200 and ok.headers["content-type"] == "font/ttf"
    assert client.get("/internal/assets/packages/preview/rendercv/0.3.0/lib.typ").status_code == 200
    notice = client.get("/internal/assets/fonts/Source Sans 3/OFL.txt")
    assert notice.status_code == 200 and "Open Font License" in notice.text
    for bad in [
        "fonts/Source Sans 3/__init__.py",
        "packages/../../pyproject.toml",
        "packages/preview/../README.md",
        "/etc/passwd",
        "schema/rendercv.json",
    ]:
        assert client.get(f"/internal/assets/{bad}").status_code == 404, bad


def test_schema_matches_the_installed_rendercv():
    client = TestClient(create_app())
    res = client.get(f"/internal/assets/{assets.manifest()['schema']}")
    assert res.status_code == 200 and res.headers["content-type"] == "application/json"
    schema = res.json()
    assert "$id" not in schema  # the upstream id names rendercv's main branch
    assert set(schema["properties"]) >= {"cv", "design", "locale", "settings"}
    design = schema["$defs"]["BuiltInDesign"]
    assert "classic" in design["discriminator"]["mapping"]
    assert "render_command" not in schema["$defs"]["Settings"]["properties"]


def test_every_theme_has_a_picture() -> None:
    """The web shows /themes/<theme>.png when creating a CV: regenerate them after a
    rendercv upgrade with scripts/theme_previews.py."""
    import pathlib

    import pytest

    from cvops_engine import assets, sample

    pictures = pathlib.Path(__file__).resolve().parents[2] / "web" / "public" / "themes"
    if not pictures.is_dir():
        pytest.skip("web app not checked out")
    assert assets.manifest()["themes"] == sample.THEMES
    for folder in (pictures, pictures / "large"):
        assert sorted(p.stem for p in folder.glob("*.png")) == sorted(sample.THEMES)
