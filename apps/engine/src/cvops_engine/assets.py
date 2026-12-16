"""Files the browser needs: Typst packages and fonts to compile rendercv's output
(ADR-004), the JSON schema of the installed rendercv for the YAML editor, and the
license texts of the packages and fonts it receives (shown on the About page).

Only files listed in the manifest are served, so request paths never touch the
filesystem directly.
"""

import functools
import hashlib
import json
import pathlib

import rendercv_fonts
from rendercv.schema.json_schema_generator import generate_json_schema

from cvops_engine import engine_version, sample
from cvops_engine.typst_packages import package_path

FONT_SUFFIXES = {".ttf", ".otf"}
# Icons used by every theme; the browser always loads this family.
ICON_FAMILY = "Font Awesome 7"


def _schema() -> bytes:
    """The JSON schema of the installed rendercv, so it always matches what renders."""
    schema = generate_json_schema()
    # The upstream id points at rendercv's main branch, not at the installed version.
    schema.pop("$id", None)
    # The engine ignores the CLI-only render_command block (see sample.py): not offered.
    schema["$defs"]["Settings"]["properties"].pop("render_command", None)
    return json.dumps(schema, separators=(",", ":"), sort_keys=True).encode()


@functools.cache
def _index() -> tuple[dict, dict[str, pathlib.Path | bytes]]:
    schema = _schema()
    # Asset URLs are cached for good under the engine version; the hash also changes the
    # schema's URL when only cvops' edits to it change.
    schema_path = f"schema/rendercv-{hashlib.sha256(schema).hexdigest()[:12]}.json"
    files: dict[str, pathlib.Path | bytes] = {schema_path: schema}

    packages_root = package_path()
    packages = []
    licenses: list[dict] = []
    for f in sorted(packages_root.rglob("*")):
        rel = f.relative_to(packages_root).as_posix()
        if f.is_file() and rel.startswith("preview/") and not f.name.startswith("."):
            files[f"packages/{rel}"] = f
            packages.append(rel)
            if f.name.upper().startswith("LICENSE"):
                _, name, version = f.parent.relative_to(packages_root).parts
                licenses.append(
                    {
                        "kind": "typst-package",
                        "name": f"@preview/{name}",
                        "version": version,
                        "files": [f"packages/{rel}"],
                    }
                )

    fonts: dict[str, list[str]] = {}
    for folder in sorted(pathlib.Path(p) for p in rendercv_fonts.paths_to_font_folders):
        names = sorted(f.name for f in folder.iterdir() if f.suffix.lower() in FONT_SUFFIXES)
        if names:
            fonts[folder.name] = names
            for name in names:
                files[f"fonts/{folder.name}/{name}"] = folder / name
            # Every other file in a family's folder is its license or notice.
            notices = sorted(
                f.name
                for f in folder.iterdir()
                if f.is_file()
                and f.suffix.lower() not in FONT_SUFFIXES
                and not f.name.startswith(("_", "."))
            )
            for notice in notices:
                files[f"fonts/{folder.name}/{notice}"] = folder / notice
            licenses.append(
                {
                    "kind": "font",
                    "name": folder.name,
                    "files": [f"fonts/{folder.name}/{n}" for n in notices],
                }
            )

    manifest = {
        "engine_version": engine_version(),
        "packages": packages,
        "fonts": fonts,
        "icon_family": ICON_FAMILY,
        "schema": schema_path,
        "licenses": licenses,
        # Themes a CV can use (design.theme); the web shows a preview image of each.
        "themes": sample.THEMES,
    }
    return manifest, files


def manifest() -> dict:
    return _index()[0]


def resolve(path: str) -> pathlib.Path | bytes | None:
    return _index()[1].get(path)
