"""Files the browser needs: Typst packages and fonts to compile rendercv's output
(ADR-004), and the JSON schema of the installed rendercv for the YAML editor.

Only files listed in the manifest are served, so request paths never touch the
filesystem directly.
"""

import functools
import hashlib
import json
import pathlib

import rendercv_fonts
from rendercv.schema.json_schema_generator import generate_json_schema

from cvops_engine import engine_version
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
    for f in sorted(packages_root.rglob("*")):
        rel = f.relative_to(packages_root).as_posix()
        if f.is_file() and rel.startswith("preview/") and not f.name.startswith("."):
            files[f"packages/{rel}"] = f
            packages.append(rel)

    fonts: dict[str, list[str]] = {}
    for folder in sorted(pathlib.Path(p) for p in rendercv_fonts.paths_to_font_folders):
        names = sorted(f.name for f in folder.iterdir() if f.suffix.lower() in FONT_SUFFIXES)
        if names:
            fonts[folder.name] = names
            for name in names:
                files[f"fonts/{folder.name}/{name}"] = folder / name

    manifest = {
        "engine_version": engine_version(),
        "packages": packages,
        "fonts": fonts,
        "icon_family": ICON_FAMILY,
        "schema": schema_path,
    }
    return manifest, files


def manifest() -> dict:
    return _index()[0]


def resolve(path: str) -> pathlib.Path | bytes | None:
    return _index()[1].get(path)
