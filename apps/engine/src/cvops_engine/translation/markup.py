"""Protect inline Markdown while text goes through a translation provider (ADR-008).

rendercv text uses inline Markdown: ``**bold**``, ``*italic*``, ``[text](url)`` and
``code``. Providers mangle it (moved or spaced asterisks, translated URLs), so before
sending, Markdown becomes XML tags that the provider is told to keep unchanged:

* ``**x**`` -> ``<b>x</b>``, ``*x*`` -> ``<i>x</i>``
* ``[x](url)`` -> ``<a i="0">x</a>``: the link text is translated, the URL never sent
* code spans and bare URLs -> ``<x i="1"/>``: never sent, put back verbatim

``from_xml`` restores Markdown and raises ``MarkupError`` when a provider dropped,
duplicated or invented a tag, or wrote Markdown of its own (language models sometimes
bold a title), so a broken translation is never stored.

Multi-line values (nested highlights) are split into lines first; each line's leading
indentation and list marker stay out of the text that is translated.
"""

from __future__ import annotations

import re
import xml.etree.ElementTree as ET
from dataclasses import dataclass, field

_CODE = re.compile(r"`[^`\n]+`")
_LINK = re.compile(r"\[([^\]\n]+)\]\(([^)\s]+)\)")
_URL = re.compile(r"\bhttps?://[^\s<>()\]]+[^\s<>()\].,;:!?'\"]")
_BOLD = re.compile(r"\*\*(?=\S)(.+?)(?<=\S)\*\*")
_ITALIC = re.compile(r"(?<![*\w])\*(?=[^\s*])(.+?)(?<=[^\s*])\*(?![*\w])")
_LINE_PREFIX = re.compile(r"^(\s*(?:[-*+]\s+)?)(.*)$")

# Private-use sentinels: they cannot appear in YAML-loaded CV text by accident and
# survive XML escaping untouched.
_KEEP_OPEN, _KEEP_CLOSE = "", ""
_LINK_OPEN, _LINK_MID, _LINK_CLOSE = "", "", ""


# Characters that would become Markdown if a provider added them as plain text.
_MARKDOWN_MARKS = ("*", "`", "](")


class MarkupError(ValueError):
    """A translation came back with tags that do not match what was sent."""


@dataclass
class Protected:
    """Text ready for the provider, plus what it needs to be restored."""

    xml: str
    kept: list[str] = field(default_factory=list)  # code spans and bare URLs
    links: list[str] = field(default_factory=list)  # link targets


def to_xml(text: str) -> Protected:
    p = Protected("")

    def keep(match: re.Match) -> str:
        p.kept.append(match.group(0))
        return f"{_KEEP_OPEN}{len(p.kept) - 1}{_KEEP_CLOSE}"

    def link(match: re.Match) -> str:
        p.links.append(match.group(2))
        return f"{_LINK_OPEN}{len(p.links) - 1}{_LINK_MID}{match.group(1)}{_LINK_CLOSE}"

    out = _CODE.sub(keep, text)
    out = _LINK.sub(link, out)
    out = _URL.sub(keep, out)
    out = out.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    out = re.sub(f"{_KEEP_OPEN}(\\d+){_KEEP_CLOSE}", r'<x i="\1"/>', out)
    out = re.sub(f"{_LINK_OPEN}(\\d+){_LINK_MID}", r'<a i="\1">', out).replace(_LINK_CLOSE, "</a>")
    out = _BOLD.sub(r"<b>\1</b>", out)
    out = _ITALIC.sub(r"<i>\1</i>", out)
    p.xml = out
    return p


def from_xml(xml: str, protected: Protected) -> str:
    for mark in _MARKDOWN_MARKS:
        if xml.count(mark) > protected.xml.count(mark):
            raise MarkupError(f"the translation added Markdown ({mark!r})")
    try:
        root = ET.fromstring(f"<r>{xml}</r>")
    except ET.ParseError as exc:
        raise MarkupError(f"translation is not well-formed: {exc}") from exc
    used_kept: list[int] = []
    used_links: list[int] = []

    def index(el: ET.Element, limit: int, used: list[int]) -> int:
        try:
            i = int(el.get("i", ""))
        except ValueError:
            raise MarkupError(f"<{el.tag}> without a valid index") from None
        if not 0 <= i < limit:
            raise MarkupError(f"<{el.tag} i={i}> was not sent")
        used.append(i)
        return i

    def render(el: ET.Element) -> str:
        out = el.text or ""
        for child in el:
            inner = render(child)
            match child.tag:
                case "b":
                    out += f"**{inner}**"
                case "i":
                    out += f"*{inner}*"
                case "a":
                    url = protected.links[index(child, len(protected.links), used_links)]
                    out += f"[{inner}]({url})"
                case "x":
                    out += protected.kept[index(child, len(protected.kept), used_kept)]
                case _:
                    raise MarkupError(f"unexpected tag <{child.tag}>")
            out += child.tail or ""
        return out

    text = render(root)
    if sorted(used_kept) != list(range(len(protected.kept))) or sorted(used_links) != list(
        range(len(protected.links))
    ):
        raise MarkupError("a protected span or link was lost or duplicated")
    return text


def split_lines(text: str) -> tuple[list[str], list[str]]:
    """Prefixes and bodies per line. A prefix (indentation, and on continuation lines a
    nested-list marker) is kept as is and never translated."""
    prefixes, bodies = [], []
    for n, line in enumerate(text.split("\n")):
        if n == 0:
            body = line.lstrip()
            prefix = line[: len(line) - len(body)]
        else:
            prefix, body = _LINE_PREFIX.match(line).groups()  # type: ignore[union-attr]
        prefixes.append(prefix)
        bodies.append(body)
    return prefixes, bodies


def join_lines(prefixes: list[str], bodies: list[str]) -> str:
    return "\n".join(p + b for p, b in zip(prefixes, bodies, strict=True))
