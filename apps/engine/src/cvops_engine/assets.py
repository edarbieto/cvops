"""Files the browser needs to compile rendercv's Typst output (ADR-004).

Only files listed in the manifest are served, so request paths never touch the
filesystem directly.
"""

import functools
import pathlib

import rendercv_fonts

from cvops_engine import engine_version
from cvops_engine.typst_packages import package_path

FONT_SUFFIXES = {".ttf", ".otf"}
# Icons used by every theme; the browser always loads this family.
ICON_FAMILY = "Font Awesome 7"


@functools.cache
def _index() -> tuple[dict, dict[str, pathlib.Path]]:
    files: dict[str, pathlib.Path] = {}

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
    }
    return manifest, files


def manifest() -> dict:
    return _index()[0]


def resolve(path: str) -> pathlib.Path | None:
    return _index()[1].get(path)
