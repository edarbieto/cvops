"""Translation providers (ADR-008). Selected with ``TRANSLATION_PROVIDER``.

Providers receive plain text that may contain the XML tags of ``markup`` and must
return the same number of texts, in order.
"""

from __future__ import annotations

import json
import os
import urllib.error
import urllib.request
from typing import Protocol


class ProviderError(Exception):
    """A provider call failed. ``retryable`` failures (rate limits, outages) are retried
    by the queue; the others fail the task at once."""

    def __init__(self, message: str, *, retryable: bool) -> None:
        super().__init__(message)
        self.retryable = retryable


class TranslationProvider(Protocol):
    name: str

    def supports(self, locale: str) -> bool: ...

    def translate(self, texts: list[str], source: str, target: str) -> list[str]: ...


# DeepL target languages (primary subtags), https://developers.deepl.com/docs/getting-started/supported-languages
_DEEPL_LANGUAGES = frozenset(
    {
        "ar", "bg", "cs", "da", "de", "el", "en", "es", "et", "fi", "fr", "he", "hu", "id",
        "it", "ja", "ko", "lt", "lv", "nb", "nl", "pl", "pt", "ro", "ru", "sk", "sl", "sv",
        "th", "tr", "uk", "vi", "zh",
    }
)  # fmt: skip
# Languages whose target needs a variant in DeepL.
_DEEPL_TARGET_DEFAULTS = {"en": "EN-US", "pt": "PT-PT", "zh": "ZH-HANS"}
_DEEPL_TARGET_VARIANTS = {"en-GB": "EN-GB", "en-US": "EN-US", "pt-BR": "PT-BR", "pt-PT": "PT-PT"}


class DeepL:
    """DeepL API v2 with XML tag handling. Free-tier keys (ending in ``:fx``) use the
    free endpoint."""

    name = "deepl"
    batch_size = 50  # texts per request (DeepL limit)
    timeout = 30.0

    def __init__(self, api_key: str, base_url: str | None = None) -> None:
        if not api_key:
            raise ValueError("DEEPL_API_KEY is required for TRANSLATION_PROVIDER=deepl")
        self._key = api_key
        self._url = (
            base_url
            or (
                "https://api-free.deepl.com" if api_key.endswith(":fx") else "https://api.deepl.com"
            )
        ).rstrip("/") + "/v2/translate"

    def supports(self, locale: str) -> bool:
        return locale.split("-")[0].lower() in _DEEPL_LANGUAGES

    @staticmethod
    def source_code(locale: str) -> str:
        return locale.split("-")[0].upper()

    @staticmethod
    def target_code(locale: str) -> str:
        if locale in _DEEPL_TARGET_VARIANTS:
            return _DEEPL_TARGET_VARIANTS[locale]
        lang = locale.split("-")[0].lower()
        return _DEEPL_TARGET_DEFAULTS.get(lang, lang.upper())

    def translate(self, texts: list[str], source: str, target: str) -> list[str]:
        out: list[str] = []
        for start in range(0, len(texts), self.batch_size):
            out += self._request(texts[start : start + self.batch_size], source, target)
        return out

    def _request(self, texts: list[str], source: str, target: str) -> list[str]:
        body = {
            "text": texts,
            "source_lang": self.source_code(source),
            "target_lang": self.target_code(target),
            "tag_handling": "xml",
            "ignore_tags": ["x"],
            "preserve_formatting": True,
        }
        req = urllib.request.Request(
            self._url,
            data=json.dumps(body).encode(),
            headers={
                "Authorization": f"DeepL-Auth-Key {self._key}",
                "Content-Type": "application/json",
            },
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                data = json.load(resp)
        except urllib.error.HTTPError as exc:
            # 429 too many requests and 5xx are temporary; 456 is the account's quota.
            retryable = exc.code == 429 or exc.code >= 500
            raise ProviderError(f"DeepL answered HTTP {exc.code}", retryable=retryable) from None
        except (urllib.error.URLError, TimeoutError, OSError) as exc:
            raise ProviderError(f"DeepL unreachable: {exc}", retryable=True) from None
        translations = data.get("translations") if isinstance(data, dict) else None
        if not isinstance(translations, list) or len(translations) != len(texts):
            raise ProviderError("DeepL returned an unexpected response", retryable=True)
        return [str(t.get("text", "")) for t in translations]


def from_env(env: dict[str, str] | None = None) -> TranslationProvider | None:
    """The configured provider, or None for ``TRANSLATION_PROVIDER=none`` (the default)."""
    env = os.environ if env is None else env
    name = env.get("TRANSLATION_PROVIDER", "none").strip().lower()
    if name in ("", "none"):
        return None
    if name == "deepl":
        return DeepL(env.get("DEEPL_API_KEY", ""), env.get("DEEPL_API_URL") or None)
    raise ValueError(f"unknown TRANSLATION_PROVIDER {name!r} (expected none or deepl)")
