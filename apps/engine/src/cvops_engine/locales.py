"""Translatable text of a CV (ADR-007): which leaves a machine translation rewrites.

Translations of a saved version are free documents; this map only decides what is sent
to the provider. Prose is translated (headline, section titles, positions, degrees,
summaries, highlights, labels); proper names (company, institution, journal, authors),
places, dates, URLs, identifiers and ``design`` are kept as they are.

Leaf paths address sections by position, not by key: in rendercv the section key is
its visible title, which is translated too. Paths look like ``cv.headline``,
``cv.sections[1].title``, ``cv.sections[1].entries[0]`` (a text entry) or
``cv.sections[1].entries[0].highlights[2]``.
"""

from __future__ import annotations

import ruamel.yaml

# Entry fields holding prose.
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
# Top-level keys that are per language and never translated.
PER_LOCALE_KEYS = frozenset({"locale", "settings"})


def _load(content: str):
    """Parse YAML that already passed ``render``'s checks."""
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
