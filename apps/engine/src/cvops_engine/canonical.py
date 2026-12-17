"""The canonical layout of CV YAML: the one format every saved text is stored in.

The API asks for it whenever content is saved (a version, a translation, an import, an
applied tailoring, the editor's Format button), and the engine's own outputs (machine
translations, AI imports, tailorings) are written with the same settings, so content
edited back to an earlier text compares equal byte for byte. The browser never formats.

Round-trip: comments, key order and scalar styles stay; long lines are never wrapped
(and plain scalars folded over several lines are joined); two-space mappings, sequences
indented under their key (rendercv's own layout).
"""

from __future__ import annotations

import io

import ruamel.yaml


def yaml() -> ruamel.yaml.YAML:
    """A round-trip YAML instance with the canonical settings."""
    y = ruamel.yaml.YAML()
    y.preserve_quotes = True
    y.width = 4096  # never re-wrap long lines
    y.indent(mapping=2, sequence=4, offset=2)
    return y


def dump(data) -> str:
    """Canonical text of data loaded with yaml()."""
    out = io.StringIO()
    yaml().dump(data, out)
    return out.getvalue()


def format_yaml(content: str) -> str:
    """Canonical layout of content; content unchanged when it is not valid YAML or is
    empty (the caller reports the error)."""
    if not content.strip():
        return content
    try:
        data = yaml().load(content)
    except ruamel.yaml.YAMLError:
        return content
    if data is None:
        return content
    return dump(data)
