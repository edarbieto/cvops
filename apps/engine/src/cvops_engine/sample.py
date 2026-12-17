"""Starter CV content for new CVs."""

from rendercv.schema.models.design.built_in_design import available_themes
from rendercv.schema.sample_generator import create_sample_yaml_input_file

from cvops_engine import canonical

# BCP 47 primary language subtag -> rendercv built-in locale.
LANGUAGES = {
    "ar": "arabic",
    "da": "danish",
    "de": "german",
    "en": "english",
    "es": "spanish",
    "fa": "persian",
    "fr": "french",
    "he": "hebrew",
    "hi": "hindi",
    "hu": "hungarian",
    "id": "indonesian",
    "it": "italian",
    "ja": "japanese",
    "ko": "korean",
    "nb": "norwegian_bokmål",
    "nl": "dutch",
    "nn": "norwegian_nynorsk",
    "pt": "portuguese",
    "ru": "russian",
    "tr": "turkish",
    "vi": "vietnamese",
    "zh": "mandarin_chinese",
}

# rendercv's built-in themes, in its own order: the starting points offered for new CVs.
THEMES: list[str] = list(available_themes)


def rendercv_language(locale: str) -> str:
    """Map a BCP 47 tag (``es``, ``pt-BR``) to a rendercv locale, defaulting to english."""
    return LANGUAGES.get(locale.split("-")[0].lower(), "english")


def _drop_block(lines: list[str], header: str) -> list[str]:
    """Remove ``header`` and every line indented deeper than it."""
    out, skipping, indent = [], False, 0
    for line in lines:
        stripped = line.lstrip()
        current = len(line) - len(stripped)
        if skipping and (not stripped or current > indent):
            continue
        skipping = False
        if stripped == header:
            skipping, indent = True, current
            continue
        out.append(line)
    return out


def sample_yaml(name: str, locale: str, theme: str = "classic") -> str:
    """The starter CV in ``theme``; ValueError for a theme rendercv does not have."""
    if theme not in THEMES:
        raise ValueError(f"unknown theme {theme!r}")
    content = create_sample_yaml_input_file(
        file_path=None, name=name or "Your Name", theme=theme, locale=rendercv_language(locale)
    )
    lines = content.splitlines()
    # The schema hint points at an external URL and the CLI-only render_command block
    # is ignored by the engine; neither belongs in a CV edited here.
    lines = [line for line in lines if not line.startswith("# yaml-language-server:")]
    lines = _drop_block(lines, "render_command:")
    lines = [
        "  website: https://example.com/" if line.startswith("  website:") else line
        for line in lines
    ]
    return canonical.format_yaml("\n".join(lines) + "\n")
