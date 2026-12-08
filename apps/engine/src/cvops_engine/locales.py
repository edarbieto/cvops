"""Parallel locales (ADR-007): translatable leaves, the structural invariant and the
source hashes that key the translation memory.

A secondary locale mirrors the primary's structure. Only *translatable leaves* may
differ; everything else (dates, URLs, contact details, company and institution names,
``design``) must be identical. ``locale`` (month names, phrases) and ``settings``
(bold keywords, PDF title) are per-language and never compared.

Leaf paths address sections by position, not by key: in rendercv the section key is
its visible title, so translating it must not count as a structural change. Paths look
like ``cv.headline``, ``cv.sections[1].title``, ``cv.sections[1].entries[0]`` (a text
entry) or ``cv.sections[1].entries[0].highlights[2]``.
"""

from __future__ import annotations

import hashlib
import re
import unicodedata
from dataclasses import dataclass

import ruamel.yaml

from cvops_engine import render
from cvops_engine.render import Diagnostic

# Entry fields holding prose. Proper names (company, institution, journal, authors),
# places, dates, URLs and identifiers are copied from the primary.
TRANSLATABLE_ENTRY_FIELDS = frozenset(
    {
        "position",  # ExperienceEntry
        "degree",  # EducationEntry
        "area",  # EducationEntry
        "name",  # NormalEntry
        "summary",  # entries with complex fields, PublicationEntry
        "highlights",  # list of strings
        "bullet",  # BulletEntry
        "number",  # NumberedEntry
        "reversed_number",  # ReversedNumberedEntry
        "label",  # OneLineEntry
        "details",  # OneLineEntry
    }
)
TRANSLATABLE_CV_FIELDS = frozenset({"headline"})
# Top-level keys that are free per locale.
PER_LOCALE_KEYS = frozenset({"locale", "settings"})

_TEXT = object()  # placeholder for a translatable leaf in the skeleton
_SPACE = re.compile(r"\s+")


@dataclass(frozen=True)
class Translation:
    """A translatable leaf whose secondary text differs from the primary's."""

    path: str
    source_text: str
    source_hash: str  # hex SHA-256 of the normalized source text
    text: str

    def as_dict(self) -> dict:
        return {
            "path": self.path,
            "source_text": self.source_text,
            "source_hash": self.source_hash,
            "text": self.text,
        }


@dataclass(frozen=True)
class StructureResult:
    diagnostics: list[Diagnostic]
    translations: list[Translation]

    @property
    def valid(self) -> bool:
        return not self.diagnostics


def normalize(text: str) -> str:
    return _SPACE.sub(" ", unicodedata.normalize("NFC", text)).strip()


def source_hash(text: str) -> str:
    return hashlib.sha256(normalize(text).encode("utf-8")).hexdigest()


def _load(content: str):
    """Parse YAML that already passed ``render``'s syntax checks."""
    return ruamel.yaml.YAML(typ="safe", pure=True).load(content)


def _sections(cv: dict) -> list[dict]:
    sections = cv.get("sections")
    if not isinstance(sections, dict):
        return sections
    return [{"title": title, "entries": entries} for title, entries in sections.items()]


def _shape(document) -> object:
    """The document as plain data with sections turned into a list; ``locale`` and
    ``settings`` dropped."""
    if not isinstance(document, dict):
        return document
    shaped = {k: v for k, v in document.items() if k not in PER_LOCALE_KEYS}
    cv = shaped.get("cv")
    if isinstance(cv, dict) and "sections" in cv:
        shaped["cv"] = {**cv, "sections": _sections(cv)}
    return shaped


def _translatable(path: tuple) -> bool:
    """Whether the leaf at ``path`` (keys and indexes from the document root) is prose."""
    match path:
        case ("cv", field) if field in TRANSLATABLE_CV_FIELDS:
            return True
        case ("cv", "sections", int(), "title"):
            return True
        case ("cv", "sections", int(), "entries", int()):
            return True  # a text entry
        case ("cv", "sections", int(), "entries", int(), "highlights", int()):
            return True
        case ("cv", "sections", int(), "entries", int(), field) if field != "highlights":
            return field in TRANSLATABLE_ENTRY_FIELDS
    return False


def format_path(path: tuple) -> str:
    out = ""
    for part in path:
        out += f"[{part}]" if isinstance(part, int) else (f".{part}" if out else str(part))
    return out


def leaf_items(document) -> list[tuple[tuple, str]]:
    """Translatable leaves of a loaded document as ``(path, text)`` in document order;
    empty values are skipped. Paths use the shaped form (sections by position)."""
    found: list[tuple[tuple, str]] = []

    def walk(node, path: tuple) -> None:
        if isinstance(node, dict):
            for key, value in node.items():
                walk(value, (*path, key))
        elif isinstance(node, list):
            for i, value in enumerate(node):
                walk(value, (*path, i))
        elif isinstance(node, str) and node.strip() and _translatable(path):
            found.append((path, node))

    walk(_shape(document), ())
    return found


def leaves(content: str) -> dict[str, str]:
    """Translatable leaves of YAML content, by formatted path."""
    return {format_path(path): text for path, text in leaf_items(_load(content))}


def _differences(primary, secondary, path: tuple, out: list[Diagnostic]) -> None:
    if isinstance(primary, str) and isinstance(secondary, str) and _translatable(path):
        return
    if isinstance(primary, dict) and isinstance(secondary, dict):
        for key in primary.keys() | secondary.keys():
            child = (*path, key)
            if key not in secondary:
                out.append(_mismatch(child, "is missing; it exists in the primary locale"))
            elif key not in primary:
                out.append(_mismatch(child, "does not exist in the primary locale"))
            else:
                _differences(primary[key], secondary[key], child, out)
    elif isinstance(primary, list) and isinstance(secondary, list):
        if len(primary) != len(secondary):
            out.append(
                _mismatch(
                    path,
                    f"has {len(secondary)} items; the primary locale has {len(primary)}",
                )
            )
            return
        for i, (a, b) in enumerate(zip(primary, secondary, strict=True)):
            _differences(a, b, (*path, i), out)
    elif primary != secondary:
        out.append(_mismatch(path, "must be the same as in the primary locale"))


def _mismatch(path: tuple, problem: str) -> Diagnostic:
    where = format_path(path) or "The document"
    return Diagnostic(
        "error",
        format_path(path) or None,
        f"{where} {problem}. Structure, dates, links and names can only change "
        "in the primary locale.",
    )


def check_structure(content: str, primary_content: str) -> StructureResult:
    """Compare a secondary locale against its primary. ``content`` must already be valid;
    ``primary_content`` is size- and syntax-checked here like any untrusted YAML."""
    if render.check_syntax(primary_content):
        message = "The primary locale's content could not be read."
        return StructureResult([Diagnostic("error", None, message)], [])

    primary, secondary = _shape(_load(primary_content)), _shape(_load(content))
    diagnostics: list[Diagnostic] = []
    _differences(primary, secondary, (), diagnostics)
    diagnostics.sort(key=lambda d: d.path or "")
    if diagnostics:
        return StructureResult(diagnostics, [])

    source, target = leaves(primary_content), leaves(content)
    translations = [
        Translation(path, text, source_hash(text), target[path])
        for path, text in source.items()
        if path in target and normalize(target[path]) != normalize(text)
    ]
    return StructureResult([], translations)
