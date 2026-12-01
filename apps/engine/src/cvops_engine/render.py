"""Validate untrusted rendercv YAML and turn it into Typst source.

Everything here treats the YAML as hostile input (RISKS R4):

* rendercv resolves several things against the process working directory: custom theme
  folders (whose ``__init__.py`` it imports), Jinja template overrides and relative file
  paths. ``ensure_empty_workdir`` must run before the first render.
* ``cv.photo`` accepts any existing path, including absolute ones, and URLs that rendercv
  would download. Photos are rejected until uploads exist.
* ``settings.render_command`` is CLI-only (output paths, overlay files on disk); it is
  dropped, with a warning when it points to overlay files (``design``/``locale``).
"""

import logging
import os
import pathlib
import tempfile
import threading
from dataclasses import asdict, dataclass

from rendercv.exception import (
    RenderCVInternalError,
    RenderCVUserError,
    RenderCVUserValidationError,
    RenderCVValidationError,
)
from rendercv.renderer.templater.templater import render_full_template, render_html
from rendercv.schema.models.rendercv_model import RenderCVModel
from rendercv.schema.rendercv_model_builder import (
    build_rendercv_dictionary,
    build_rendercv_model_from_commented_map,
)

MAX_CONTENT_BYTES = 256 * 1024

logger = logging.getLogger(__name__)

# rendercv keeps module-level state (one shared ruamel YAML parser, Jinja environment) and
# is not thread-safe; concurrent calls corrupt each other. The work is CPU-bound under the
# GIL anyway, so serializing costs no throughput.
_rendercv_lock = threading.Lock()

UNEXPECTED = "The CV could not be processed. Check the structure around your last edit."


class ContentTooLargeError(ValueError):
    pass


@dataclass(frozen=True)
class Diagnostic:
    severity: str  # "error" | "warning"
    path: str | None  # e.g. "cv.sections.experience[0].start_date"
    message: str
    line: int | None = None  # 1-based, when known
    column: int | None = None
    end_line: int | None = None
    end_column: int | None = None

    def as_dict(self) -> dict:
        return {k: v for k, v in asdict(self).items() if v is not None}


@dataclass(frozen=True)
class RenderResult:
    typst: str | None
    diagnostics: list[Diagnostic]

    @property
    def valid(self) -> bool:
        return not any(d.severity == "error" for d in self.diagnostics)


def ensure_empty_workdir() -> pathlib.Path:
    """Move the process into a fresh empty directory (see module docstring)."""
    cwd = pathlib.Path.cwd()
    if cwd.name.startswith("cvops-engine-") and not any(cwd.iterdir()):
        return cwd
    empty = pathlib.Path(tempfile.mkdtemp(prefix="cvops-engine-"))
    os.chdir(empty)
    return empty


def _format_path(location: tuple | None) -> str | None:
    if not location:
        return None
    out = ""
    for part in location:
        if isinstance(part, int) or (isinstance(part, str) and part.isdigit()):
            out += f"[{part}]"
        else:
            out += f".{part}" if out else str(part)
    return out


def _from_rendercv(error: RenderCVValidationError) -> Diagnostic:
    start, end = error.yaml_location or (None, None)
    return Diagnostic(
        severity="error",
        path=_format_path(error.schema_location),
        message=error.message,
        line=start[0] if start else None,
        column=start[1] if start else None,
        end_line=end[0] if end else None,
        end_column=end[1] if end else None,
    )


def _line_of(mapping, key) -> int | None:
    try:
        return mapping.lc.key(key)[0] + 1
    except (AttributeError, KeyError, TypeError):
        return None


def _sanitize(document) -> list[Diagnostic]:
    """Reject or strip fields that reach the filesystem or network."""
    diagnostics: list[Diagnostic] = []

    cv = document.get("cv")
    if isinstance(cv, dict) and cv.get("photo") not in (None, ""):
        diagnostics.append(
            Diagnostic("error", "cv.photo", "Photos are not supported yet.", _line_of(cv, "photo"))
        )

    settings = document.get("settings")
    if isinstance(settings, dict) and "render_command" in settings:
        used = settings["render_command"]
        if isinstance(used, dict) and any(used.get(k) for k in ("design", "locale")):
            diagnostics.append(
                Diagnostic(
                    "warning",
                    "settings.render_command",
                    "settings.render_command only applies to the rendercv CLI and is ignored.",
                    _line_of(settings, "render_command"),
                )
            )
        del settings["render_command"]
    return diagnostics


def _build_model(content: str) -> tuple[RenderCVModel | None, list[Diagnostic]]:
    if len(content.encode("utf-8")) > MAX_CONTENT_BYTES:
        raise ContentTooLargeError(f"content exceeds {MAX_CONTENT_BYTES} bytes")
    try:
        document, _ = build_rendercv_dictionary(content)
    except RenderCVUserValidationError as e:
        return None, [_from_rendercv(v) for v in e.validation_errors]
    except (RenderCVUserError, RenderCVInternalError, AttributeError, TypeError):
        return None, [
            Diagnostic("error", None, "The document must be a YAML mapping with a `cv` key.")
        ]

    diagnostics = _sanitize(document)
    if any(d.severity == "error" for d in diagnostics):
        return None, diagnostics
    try:
        model = build_rendercv_model_from_commented_map(document, input_file_path=None)
    except RenderCVUserValidationError as e:
        return None, diagnostics + [_from_rendercv(v) for v in e.validation_errors]
    return model, diagnostics


def _render(model: RenderCVModel, output: str) -> str:
    if output == "html":
        return render_html(model, render_full_template(model, "markdown"))
    return render_full_template(model, output)


def render_text(content: str, output: str | None) -> tuple[str | None, list[Diagnostic]]:
    """Validate ``content`` and, when valid, render it as ``output`` ("typst", "markdown"
    or "html"; None only validates). The text is None when any diagnostic is an error."""
    if output not in (None, "typst", "markdown", "html"):
        raise ValueError(f"unknown output {output!r}")
    if len(content.encode("utf-8")) > MAX_CONTENT_BYTES:
        raise ContentTooLargeError(f"content exceeds {MAX_CONTENT_BYTES} bytes")
    with _rendercv_lock:
        try:
            model, diagnostics = _build_model(content)
            if model is None or output is None:
                return None, diagnostics
            return _render(model, output), diagnostics
        except Exception:
            # rendercv raises plain KeyError/TypeError on some malformed input (e.g. a
            # `design` mapping without `theme`); report it like any invalid document.
            logger.warning("rendercv failed on user input", exc_info=True)
            return None, [Diagnostic("error", None, UNEXPECTED)]


def validate(content: str) -> RenderResult:
    _, diagnostics = render_text(content, None)
    return RenderResult(typst=None, diagnostics=diagnostics)


def render_typst(content: str) -> RenderResult:
    typst, diagnostics = render_text(content, "typst")
    return RenderResult(typst=typst, diagnostics=diagnostics)
