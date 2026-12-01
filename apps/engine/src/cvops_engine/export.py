"""Turn CV YAML into a downloadable file in one of the export formats.

Typst, Markdown and HTML are rendercv templates. PDF and PNG compile the Typst source
with one shared compiler whose project root is an empty directory, using only the fonts
of ``rendercv_fonts`` (no system fonts, no ``fonts/`` folder next to the process) and the
vendored Typst packages. Multi-page PNG exports are zipped.
"""

from __future__ import annotations

import functools
import io
import pathlib
import tempfile
import threading
import zipfile
from dataclasses import dataclass

import rendercv_fonts
import typst

from cvops_engine.render import Diagnostic, render_text
from cvops_engine.typst_packages import package_path

FORMATS = ("pdf", "png", "typst", "markdown", "html")

_MEDIA = {
    "pdf": ("application/pdf", "pdf"),
    "typst": ("text/plain; charset=utf-8", "typ"),
    "markdown": ("text/markdown; charset=utf-8", "md"),
    "html": ("text/html; charset=utf-8", "html"),
}
PNG_DPI = 200

# typst.Compiler loads every font on creation (slow) and is not documented as thread-safe.
_compile_lock = threading.Lock()


class ExportError(Exception):
    """The CV cannot be exported as given; ``diagnostics`` says why."""

    def __init__(self, diagnostics: list[Diagnostic]) -> None:
        super().__init__("; ".join(d.message for d in diagnostics) or "export failed")
        self.diagnostics = diagnostics


@dataclass(frozen=True)
class ExportFile:
    data: bytes
    media_type: str
    extension: str


@functools.lru_cache(maxsize=1)
def _compiler() -> typst.Compiler:
    root = pathlib.Path(tempfile.mkdtemp(prefix="cvops-typst-root-"))
    cache = pathlib.Path(tempfile.mkdtemp(prefix="cvops-typst-cache-"))
    return typst.Compiler(
        root=root,
        font_paths=list(rendercv_fonts.paths_to_font_folders),
        ignore_system_fonts=True,
        package_path=package_path(),
        package_cache_path=cache,
    )


def _compile(source: str, fmt: str) -> bytes | list[bytes]:
    with _compile_lock:
        out = _compiler().compile(
            input=source.encode("utf-8"),
            format=fmt,
            ppi=PNG_DPI if fmt == "png" else None,
        )
    if out is None:
        raise RuntimeError("typst returned no output")
    return out


def _zip_pages(pages: list[bytes]) -> bytes:
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_STORED) as zf:
        for i, page in enumerate(pages, start=1):
            zf.writestr(f"page-{i}.png", page)
    return buf.getvalue()


def export(content: str, fmt: str) -> ExportFile:
    """Render ``content`` as ``fmt``. Raises ExportError for invalid CVs and ValueError for
    an unknown format."""
    if fmt not in FORMATS:
        raise ValueError(f"unknown export format {fmt!r}")

    text, diagnostics = render_text(content, "typst" if fmt in ("pdf", "png") else fmt)
    if text is None:
        raise ExportError([d for d in diagnostics if d.severity == "error"])

    if fmt == "pdf":
        return ExportFile(_compile(text, "pdf"), *_MEDIA["pdf"])
    if fmt == "png":
        pages = _compile(text, "png")
        if isinstance(pages, bytes):
            pages = [pages]
        if len(pages) == 1:
            return ExportFile(pages[0], "image/png", "png")
        return ExportFile(_zip_pages(pages), "application/zip", "zip")
    return ExportFile(text.encode("utf-8"), *_MEDIA[fmt])
