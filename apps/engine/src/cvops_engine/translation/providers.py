"""Translation providers (ADR-008). Selected with ``TRANSLATION_PROVIDER``.

Providers receive plain text that may contain the XML tags of ``markup`` and must
return the same number of texts, in order.

The one provider is an OpenAI-compatible chat-completions endpoint (llama.cpp, Ollama,
vLLM, LM Studio or a hosted API). The inference server runs outside cvops; the engine
worker only gets its URL, an optional token, the model name and optional extra request
fields (``TRANSLATION_EXTRA_BODY``, e.g. a router's provider preferences or turning
reasoning off).
"""

from __future__ import annotations

import json
import os
import re
import time
import urllib.error
import urllib.request
from dataclasses import dataclass
from typing import Any, Protocol

from cvops_engine.sample import LANGUAGES


class ProviderError(Exception):
    """A provider call failed. ``retryable`` failures (rate limits, outages) are retried
    by the queue; the others fail the task at once."""

    def __init__(self, message: str, *, retryable: bool) -> None:
        super().__init__(message)
        self.retryable = retryable


@dataclass
class Meter:
    """Model tokens used by one task (ADR-014: the per-user AI quota counts them). One per
    task, so worker threads sharing a provider never mix their counts."""

    tokens: int = 0

    def add(self, data: Any, sent: str, received: str, images: int = 0) -> None:
        """Count one answered request: the server's ``usage`` when it reports it, else an
        estimate of about 3 characters per token and IMAGE_TOKENS per image."""
        usage = data.get("usage") if isinstance(data, dict) else None
        if isinstance(usage, dict):
            total = usage.get("total_tokens")
            if not isinstance(total, int):
                total = (usage.get("prompt_tokens") or 0) + (usage.get("completion_tokens") or 0)
            if isinstance(total, int) and total > 0:
                self.tokens += total
                return
        self.tokens += (len(sent) + len(received)) // 3 + 1 + images * IMAGE_TOKENS


# Rough tokens of one CV page image, when the server does not report usage.
IMAGE_TOKENS = 3000


def _text_and_images(messages: list[dict[str, Any]]) -> tuple[str, int]:
    """The text of ``messages`` with image parts left out, and how many images they hold
    (an image's base64 data would count as millions of characters)."""
    texts, images = [], 0
    for message in messages:
        content = message.get("content")
        if isinstance(content, str):
            texts.append(content)
            continue
        for part in content if isinstance(content, list) else []:
            if isinstance(part, dict) and part.get("type") == "image_url":
                images += 1
            elif isinstance(part, dict):
                texts.append(str(part.get("text", "")))
    return "\n".join(texts), images


class TranslationProvider(Protocol):
    name: str

    def supports(self, locale: str) -> bool: ...

    def translate(
        self, texts: list[str], source: str, target: str, meter: Meter | None = None
    ) -> list[str]: ...


_PROMPT = (
    "You are a professional translator of résumés (CVs). Translate every string in the "
    "input JSON array from {source} to {target}. Rules:\n"
    '- Return only a JSON object {{"texts": [...]}} with exactly {n} strings, in the same '
    "order.\n"
    "- Translate everything a {target} reader would expect translated: job titles, degree "
    "and field names, section titles, skill labels and descriptions, award and talk titles.\n"
    "- Keep unchanged only proper nouns (people, companies, universities, products, "
    "conferences), programming languages, technologies, acronyms and numbers, and the "
    "English tech terms {target} professionals use as they are (backend, pipeline, "
    "framework, deploy).\n"
    '- Keep XML tags exactly as given: <b>, </b>, <i>, </i>, <a i="N">, </a>, <x i="N"/>. '
    "Translate the text inside them; never add, drop or change tags or attributes.\n"
    "- Achievement bullets: {bullets} Use this one form in every bullet.\n"
    "- Concise CV tone; no added words, no notes."
)
# One bullet form per language, so separate batches of one CV agree: models left to
# "the usual style" mix verb forms, impersonal and nominal phrasing from batch to batch.
_BULLETS = {
    "en": "start with a verb in the past tense, without pronoun (Developed, Reduced).",
    "es": "start with a verb in the first-person preterite, without pronoun (Desarrollé, Reduje).",
    "pt": "start with a verb in the first-person preterite, without pronoun (Desenvolvi, Reduzi).",
    "de": "start with a verb in the past tense, without pronoun (Entwickelte, Reduzierte).",
    "fr": "start with a past participle, without pronoun or auxiliary (Développé, Réduit).",
    "it": "start with a past participle, without pronoun or auxiliary (Sviluppato, Ridotto).",
}
_BULLETS_DEFAULT = "start each with a verb, in the form usual for {target} CVs."
_JSON_OBJECT = re.compile(r"\{.*\}", re.DOTALL)


def _prompt(source: str, target: str, n: int) -> str:
    name = language_name(target)
    bullets = _BULLETS.get(target.split("-")[0].lower(), _BULLETS_DEFAULT)
    return _PROMPT.format(
        source=language_name(source), target=name, n=n, bullets=bullets.format(target=name)
    )


def language_name(locale: str) -> str:
    """``es`` -> ``Spanish (es)``; tags without a known name are passed as they are."""
    name = LANGUAGES.get(locale.split("-")[0].lower())
    return f"{name.replace('_', ' ').title()} ({locale})" if name else locale


class _SchemaRefused(Exception):
    """The server answered HTTP 400 to a request that asked for structured output."""


class _BadAnswer(Exception):
    """The model answered, but not with the expected JSON."""


class OpenAICompatible:
    """Chat completions with a JSON answer: ``{"texts": [...]}``, one string per input.

    Structured output (``response_format`` with a JSON schema) is asked for first; a
    server that refuses it (HTTP 400) is asked again without it, and the answer is then
    parsed leniently. A batch whose answer cannot be parsed or has the wrong length is
    split in halves until single texts; only a single text that still fails is an error.
    """

    name = "openai"

    def __init__(
        self,
        base_url: str,
        model: str,
        api_key: str = "",
        batch_size: int = 10,
        timeout: float = 300.0,
        retry_delays: tuple[float, ...] = (5.0, 15.0, 30.0),
        extra_body: dict[str, Any] | None = None,
    ) -> None:
        if not base_url or not model:
            raise ValueError(
                "TRANSLATION_API_URL and TRANSLATION_MODEL are required for "
                "TRANSLATION_PROVIDER=openai"
            )
        if batch_size < 1 or timeout <= 0:
            raise ValueError("TRANSLATION_BATCH_SIZE and TRANSLATION_TIMEOUT_SECONDS must be > 0")
        self._url = base_url.rstrip("/") + "/chat/completions"
        self._model = model
        self._key = api_key
        self.batch_size = batch_size
        self.timeout = timeout
        self._retry_delays = retry_delays
        self._extra = dict(extra_body or {})
        self._structured = True

    def supports(self, locale: str) -> bool:
        return True  # a general-purpose model; quality is left to the operator's choice

    def translate(
        self, texts: list[str], source: str, target: str, meter: Meter | None = None
    ) -> list[str]:
        meter = meter if meter is not None else Meter()
        out: list[str] = []
        for start in range(0, len(texts), self.batch_size):
            out += self._translate(texts[start : start + self.batch_size], source, target, meter)
        return out

    def _translate(self, texts: list[str], source: str, target: str, meter: Meter) -> list[str]:
        try:
            return self._request(texts, source, target, meter)
        except _BadAnswer as exc:
            if len(texts) == 1:
                raise ProviderError(f"the model answered badly: {exc}", retryable=True) from None
            half = len(texts) // 2
            return self._translate(texts[:half], source, target, meter) + self._translate(
                texts[half:], source, target, meter
            )

    def _request(self, texts: list[str], source: str, target: str, meter: Meter) -> list[str]:
        n = len(texts)
        # The extra fields go first: the ones the translation depends on cannot be overridden.
        body: dict[str, Any] = {
            **self._extra,
            "model": self._model,
            "temperature": 0,
            "messages": [
                {
                    "role": "system",
                    "content": _prompt(source, target, n),
                },
                {"role": "user", "content": json.dumps(texts, ensure_ascii=False)},
            ],
        }
        if self._structured:
            body["response_format"] = {
                "type": "json_schema",
                "json_schema": {
                    "name": "translations",
                    "schema": {
                        "type": "object",
                        "properties": {
                            "texts": {
                                "type": "array",
                                "items": {"type": "string"},
                                "minItems": n,
                                "maxItems": n,
                            }
                        },
                        "required": ["texts"],
                        "additionalProperties": False,
                    },
                },
            }
        try:
            data = self._call(body, meter)
        except _SchemaRefused:
            self._structured = False  # the server has no structured output
            return self._request(texts, source, target, meter)
        return self._parse(data, n)

    def complete(
        self,
        messages: list[dict[str, Any]],
        meter: Meter,
        max_tokens: int = 8192,
        schema: dict[str, Any] | None = None,
    ) -> str:
        """One chat completion with free-form ``messages`` (text and image parts) at
        temperature 0; returns the answer's text. Used by the AI features beyond
        translation (ADR-014), with the same retries, extra fields and token count.
        ``schema`` asks for JSON in that shape; a server without structured output gets
        the request again without it (the prompt must ask for JSON too)."""
        body: dict[str, Any] = {
            **self._extra,
            "model": self._model,
            "temperature": 0,
            "max_tokens": max_tokens,
            "messages": messages,
        }
        if schema is not None:
            body["response_format"] = {
                "type": "json_schema",
                "json_schema": {"name": "answer", "schema": schema},
            }
        try:
            return _content(self._call(body, meter))
        except _SchemaRefused:
            del body["response_format"]
            return _content(self._call(body, meter))

    def _call(self, body: dict[str, Any], meter: Meter) -> Any:
        """POST ``body``; count the tokens of the answer. HTTP 400 to a request with a
        response format raises _SchemaRefused; other failures raise ProviderError."""
        try:
            data = self._post_retrying(body)
        except urllib.error.HTTPError as exc:
            if exc.code == 400 and "response_format" in body:
                raise _SchemaRefused from None
            # 408/429 and 5xx are temporary; anything else (auth, unknown model) is not.
            retryable = exc.code in (408, 429) or exc.code >= 500
            raise ProviderError(
                f"the AI API answered HTTP {exc.code}", retryable=retryable
            ) from None
        except (urllib.error.URLError, TimeoutError, OSError) as exc:
            raise ProviderError(f"the AI API is unreachable: {exc}", retryable=True) from None
        # An answered request used tokens even when its content turns out to be unusable.
        sent, images = _text_and_images(body["messages"])
        meter.add(data, sent, _content(data), images)
        return data

    def _post_retrying(self, body: dict[str, Any]) -> Any:
        """Rate limits and overloads (408, 429, 503) of hosted APIs usually pass in seconds:
        the same request is sent again after a pause (``Retry-After`` when given, up to a
        minute) instead of failing the whole task attempt."""
        for delay in (*self._retry_delays, None):
            try:
                return self._post(body)
            except urllib.error.HTTPError as exc:
                if exc.code not in (408, 429, 503):
                    raise
                wait = _retry_after(exc)
                if wait is not None and wait > _MAX_WAIT:
                    # A quota that frees up in hours (a free tier's daily requests): retrying
                    # the task in minutes only burns its attempts.
                    raise ProviderError(
                        f"the AI API's quota is used up; it frees up in about {_duration(wait)}",
                        retryable=False,
                    ) from None
                if delay is None:
                    raise
                time.sleep(delay if wait is None else wait)
        raise AssertionError("unreachable")

    def _post(self, body: dict[str, Any]) -> Any:
        headers = {"Content-Type": "application/json"}
        if self._key:
            headers["Authorization"] = f"Bearer {self._key}"
        req = urllib.request.Request(
            self._url, data=json.dumps(body).encode(), headers=headers, method="POST"
        )
        with urllib.request.urlopen(req, timeout=self.timeout) as resp:
            try:
                return json.load(resp)
            except ValueError:
                raise ProviderError(
                    "the translation API did not answer JSON", retryable=True
                ) from None

    @staticmethod
    def _parse(data: Any, n: int) -> list[str]:
        try:
            content = data["choices"][0]["message"]["content"]
        except (KeyError, IndexError, TypeError):
            raise ProviderError("unexpected chat-completions response", retryable=True) from None
        if not isinstance(content, str):
            raise _BadAnswer("no text content")
        match = _JSON_OBJECT.search(content)  # tolerate code fences and stray prose
        try:
            parsed = json.loads(match.group(0) if match else content)
        except ValueError:
            raise _BadAnswer("not JSON") from None
        texts = parsed.get("texts") if isinstance(parsed, dict) else parsed
        if not isinstance(texts, list) or not all(isinstance(t, str) for t in texts):
            raise _BadAnswer("no list of strings")
        if len(texts) != n:
            raise _BadAnswer(f"{len(texts)} texts for {n}")
        return texts


def _content(data: Any) -> str:
    try:
        content = data["choices"][0]["message"]["content"]
    except (KeyError, IndexError, TypeError):
        return ""
    return content if isinstance(content, str) else ""


_MAX_WAIT = 60.0
_RETRY_DELAY = re.compile(r'"retryDelay"\s*:\s*"(\d+(?:\.\d+)?)s"')


def _retry_after(exc: urllib.error.HTTPError) -> float | None:
    """Seconds the server asks to wait: the ``Retry-After`` header, or the ``retryDelay``
    of a Google API error body (Gemini sends no header)."""
    try:
        return max(float(exc.headers.get("Retry-After", "")), 0.0)
    except (TypeError, ValueError, AttributeError):
        pass
    try:
        match = _RETRY_DELAY.search(exc.read(65536).decode("utf-8", "replace"))
    except OSError:
        return None
    return float(match.group(1)) if match else None


def _duration(seconds: float) -> str:
    hours = seconds / 3600
    return f"{hours:.0f} h" if hours >= 1 else f"{seconds / 60:.0f} min"


def _extra_body(raw: str) -> dict[str, Any]:
    """``TRANSLATION_EXTRA_BODY``: a JSON object merged into every request, or empty."""
    if not raw.strip():
        return {}
    try:
        value = json.loads(raw)
    except ValueError:
        raise ValueError("TRANSLATION_EXTRA_BODY must be a JSON object") from None
    if not isinstance(value, dict):
        raise ValueError("TRANSLATION_EXTRA_BODY must be a JSON object")
    return value


def from_env(env: dict[str, str] | None = None) -> TranslationProvider | None:
    """The configured provider, or None for ``TRANSLATION_PROVIDER=none`` (the default)."""
    env = os.environ if env is None else env
    name = env.get("TRANSLATION_PROVIDER", "none").strip().lower()
    if name in ("", "none"):
        return None
    if name == "openai":
        return OpenAICompatible(
            env.get("TRANSLATION_API_URL", "").strip(),
            env.get("TRANSLATION_MODEL", "").strip(),
            api_key=env.get("TRANSLATION_API_KEY", "").strip(),
            batch_size=int(env.get("TRANSLATION_BATCH_SIZE") or 10),
            timeout=float(env.get("TRANSLATION_TIMEOUT_SECONDS") or 300),
            extra_body=_extra_body(env.get("TRANSLATION_EXTRA_BODY", "")),
        )
    raise ValueError(f"unknown TRANSLATION_PROVIDER {name!r} (expected none or openai)")
