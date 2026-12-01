"""Turn CV YAML into a downloadable file in one of the export formats.

Typst, Markdown and HTML are rendercv templates. PDF and PNG compile the Typst source in
a resource-limited child process (``sandbox``, ADR-011) whose project root is an empty
directory, using only the fonts of ``rendercv_fonts`` and the vendored Typst packages.
Multi-page PNG exports are zipped.
"""

from __future__ import annotations

import io
import zipfile
from dataclasses import dataclass

from cvops_engine import sandbox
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


class ExportLimitError(Exception):
    """Compiling the CV exceeded the time, memory or output budget."""


def _compile(source: str, fmt: str) -> list[bytes]:
    try:
        return sandbox.compile_typst(
            source, fmt, ppi=PNG_DPI if fmt == "png" else None, package_path=package_path()
        )
    except sandbox.CompileError as exc:
        raise ExportError([Diagnostic("error", None, f"typst: {exc}")]) from exc
    except sandbox.CompileLimitError as exc:
        raise ExportLimitError(str(exc)) from exc


def _zip_pages(pages: list[bytes]) -> bytes:
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_STORED) as zf:
        for i, page in enumerate(pages, start=1):
            zf.writestr(f"page-{i}.png", page)
    return buf.getvalue()


def export(content: str, fmt: str) -> ExportFile:
    """Render ``content`` as ``fmt``. Raises ExportError for invalid CVs, ExportLimitError
    when compiling exceeds its budget, and ValueError for an unknown format."""
    if fmt not in FORMATS:
        raise ValueError(f"unknown export format {fmt!r}")

    text, diagnostics = render_text(content, "typst" if fmt in ("pdf", "png") else fmt)
    if text is None:
        raise ExportError([d for d in diagnostics if d.severity == "error"])

    if fmt == "pdf":
        return ExportFile(_compile(text, "pdf")[0], *_MEDIA["pdf"])
    if fmt == "png":
        pages = _compile(text, "png")
        if len(pages) == 1:
            return ExportFile(pages[0], "image/png", "png")
        return ExportFile(_zip_pages(pages), "application/zip", "zip")
    return ExportFile(text.encode("utf-8"), *_MEDIA[fmt])
