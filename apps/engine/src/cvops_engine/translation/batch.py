"""Translate CV leaf texts through a provider with Markdown protection."""

from __future__ import annotations

from dataclasses import dataclass

from cvops_engine.translation import markup
from cvops_engine.translation.providers import Meter, TranslationProvider


@dataclass(frozen=True)
class BatchResult:
    texts: list[str | None]  # None where the provider broke the markup of that text
    chars: int  # characters sent to the provider, retries included
    tokens: int  # model tokens used, retries included (counts against the AI quota)


def characters(texts: list[str]) -> int:
    """What ``translate`` will send for ``texts``: protected line bodies, empty ones skipped."""
    total = 0
    for text in texts:
        for body in markup.split_lines(text)[1]:
            if body.strip():
                total += len(markup.to_xml(body).xml)
    return total


def estimate_tokens(chars: int) -> int:
    """Rough model tokens to translate ``chars`` protected characters, for the quota check
    before the call: the texts go out and come back (~3 characters a token each way), plus
    the prompt."""
    return 0 if chars == 0 else chars * 2 // 3 + 500


def translate(
    provider: TranslationProvider, texts: list[str], source: str, target: str
) -> BatchResult:
    """One provider call for every non-empty line of ``texts`` (plus one for lines whose
    markup came back broken); results keep the order."""
    layout: list[tuple[list[str], list[int | None]]] = []  # per text: prefixes, slot per line
    protected: list[markup.Protected] = []
    for text in texts:
        prefixes, bodies = markup.split_lines(text)
        slots: list[int | None] = []
        for body in bodies:
            if body.strip():
                slots.append(len(protected))
                protected.append(markup.to_xml(body))
            else:
                slots.append(None)
        layout.append((prefixes, slots))

    sent = [p.xml for p in protected]
    meter = Meter()
    restored = _restore(provider, sent, protected, source, target, meter)
    chars = sum(len(x) for x in sent)
    # Texts whose markup came back broken are sent once more, alone in a smaller batch:
    # models drop tags more often among many texts or when a tag wraps the whole text.
    retry = [n for n, r in enumerate(restored) if r is None]
    if retry:
        again = _restore(
            provider, [sent[n] for n in retry], [protected[n] for n in retry], source, target, meter
        )
        for n, r in zip(retry, again, strict=True):
            restored[n] = r
        chars += sum(len(sent[n]) for n in retry)

    out: list[str | None] = []
    for (prefixes, slots), text in zip(layout, texts, strict=True):
        original = markup.split_lines(text)[1]
        bodies = [restored[s] if s is not None else original[n] for n, s in enumerate(slots)]
        out.append(None if None in bodies else markup.join_lines(prefixes, bodies))
    return BatchResult(out, chars, meter.tokens)


def _restore(
    provider: TranslationProvider,
    sent: list[str],
    protected: list[markup.Protected],
    source: str,
    target: str,
    meter: Meter,
) -> list[str | None]:
    received = provider.translate(sent, source, target, meter) if sent else []
    if len(received) != len(sent):
        raise markup.MarkupError("the provider returned a different number of texts")
    restored: list[str | None] = []
    for xml, p in zip(received, protected, strict=True):
        try:
            restored.append(markup.from_xml(xml, p))
        except markup.MarkupError:
            restored.append(None)
    return restored
