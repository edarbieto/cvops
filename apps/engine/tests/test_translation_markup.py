import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest

from cvops_engine.translation import batch, markup, providers


def roundtrip(text: str, translate=lambda s: s) -> str:
    p = markup.to_xml(text)
    return markup.from_xml(translate(p.xml), p)


@pytest.mark.parametrize(
    "text",
    [
        "Plain text",
        "Cut latency with **distributed caching** and *careful* tuning",
        "See [my post](https://example.com/a_(b)?x=1&y=2) for details",
        "Wrote `SELECT * FROM t` and **[docs](https://example.com)**",
        "Site: https://example.com/path?q=1, then more.",
        "Math: 5 * 3 = 15 and a<b & c>d",
        "",
    ],
)
def test_markdown_survives_identity_roundtrip(text: str) -> None:
    assert roundtrip(text) == text


def test_xml_hides_urls_and_code_from_the_provider() -> None:
    p = markup.to_xml("Use `x = 1` at [the site](https://example.com) or https://a.example/b")

    assert "example.com" not in p.xml and "a.example" not in p.xml and "x = 1" not in p.xml
    assert p.xml == 'Use <x i="0"/> at <a i="0">the site</a> or <x i="1"/>'


def test_reordered_tags_are_restored() -> None:
    p = markup.to_xml("Built **fast** systems with [Go](https://go.dev)")
    # A translation that moves both tags.
    translated = 'Con <a i="0">Go</a> construí sistemas <b>rápidos</b>'

    assert (
        markup.from_xml(translated, p) == "Con [Go](https://go.dev) construí sistemas **rápidos**"
    )


@pytest.mark.parametrize(
    "broken",
    [
        "Sin enlace",  # link dropped
        '<a i="0">Go</a> y <a i="0">Go</a>',  # duplicated
        '<a i="7">Go</a>',  # invented index
        '<a i="0">Go</a> <u>x</u>',  # unknown tag
        '<a i="0">Go',  # not well-formed
    ],
)
def test_broken_translations_are_refused(broken: str) -> None:
    p = markup.to_xml("Built with [Go](https://go.dev)")

    with pytest.raises(markup.MarkupError):
        markup.from_xml(broken, p)


def test_lines_keep_their_list_prefixes() -> None:
    text = "*Published* research\n    - ICML paper\n    - NeurIPS workshop"

    prefixes, bodies = markup.split_lines(text)

    assert prefixes == ["", "    - ", "    - "]
    assert bodies == ["*Published* research", "ICML paper", "NeurIPS workshop"]
    assert markup.join_lines(prefixes, bodies) == text


class FakeProvider:
    name = "fake"

    def __init__(self) -> None:
        self.calls: list[list[str]] = []

    def supports(self, locale: str) -> bool:
        return True

    def translate(self, texts, source, target, meter=None):
        self.calls.append(texts)
        if meter is not None:
            meter.tokens += 10
        return ["T:" + t for t in texts]


def test_batch_sends_one_call_and_counts_characters() -> None:
    fake = FakeProvider()
    texts = ["led **a** team", "first\n  - nested\n", "see [x](https://e.com/p)"]

    result = batch.translate(fake, texts, "en", "es")

    assert len(fake.calls) == 1
    assert fake.calls[0] == ["led <b>a</b> team", "first", "nested", 'see <a i="0">x</a>']
    assert result.texts[1] == "T:first\n  - T:nested\n"
    assert result.chars == sum(len(t) for t in fake.calls[0])
    assert result.chars == batch.characters(texts)
    assert result.tokens == 10


def test_batch_restores_markup_and_layout() -> None:
    class Spanish(FakeProvider):
        def translate(self, texts, source, target, meter=None):
            return [t.replace("team", "equipo").replace("nested", "anidado") for t in texts]

    result = batch.translate(Spanish(), ["led **a** team", "first\n  - nested\n"], "en", "es")

    assert result.texts == ["led **a** equipo", "first\n  - anidado\n"]


def test_batch_marks_only_texts_with_broken_markup() -> None:
    class Lossy(FakeProvider):
        def translate(self, texts, source, target, meter=None):
            return ["sin enlace" if "<a" in t else t for t in texts]

    lossy = Lossy()
    result = batch.translate(lossy, ["ok **a**", "x\n  - [l](https://e.com)"], "en", "es")

    assert result.texts == ["ok **a**", None]
    assert result.chars == batch.characters(["ok **a**", "x\n  - [l](https://e.com)"]) + len(
        '<a i="0">l</a>'
    )


def test_batch_retries_broken_texts_once_on_their_own() -> None:
    class FlakyOnce(FakeProvider):
        def translate(self, texts, source, target, meter=None):
            self.calls.append(texts)
            if len(self.calls) == 1:
                return [t.replace("<a", "<z").replace("</a>", "</z>") for t in texts]
            return texts

    flaky = FlakyOnce()
    result = batch.translate(flaky, ["ok", "[FlashInfer](https://e.com)"], "en", "es")

    assert result.texts == ["ok", "[FlashInfer](https://e.com)"]
    assert flaky.calls[1] == ['<a i="0">FlashInfer</a>']


def test_markdown_added_by_the_provider_is_refused() -> None:
    p = markup.to_xml("Co-Founder & CTO")
    with pytest.raises(markup.MarkupError):
        markup.from_xml("**Cofundador y CTO**", p)
    with pytest.raises(markup.MarkupError):
        markup.from_xml("[Cofundador](https://x.com) y CTO", p)
    assert markup.from_xml("5 * 3", markup.to_xml("5 * 3")) == "5 * 3"


def test_batch_with_nothing_to_send_skips_the_provider() -> None:
    fake = FakeProvider()

    assert batch.translate(fake, [], "en", "es").texts == []
    assert fake.calls == []


# --- OpenAI-compatible provider over HTTP ---------------------------------------------


class _ChatStub(BaseHTTPRequestHandler):
    """Answers chat completions by prefixing each input text with ``ES:``. ``status``
    forces an HTTP error; ``reject_schema`` answers 400 to structured-output requests;
    ``answer`` overrides the message content."""

    status = 200
    failures = 0  # answer ``status`` this many times, then 200
    error_body = b""
    reject_schema = False
    answer: str | None = None
    usage: dict | None = None
    requests: list[dict] = []

    def do_POST(self) -> None:  # noqa: N802
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        stub = type(self)
        stub.requests.append({"path": self.path, "auth": self.headers.get("Authorization"), **body})
        failing = stub.status != 200 and (stub.failures == 0 or len(stub.requests) <= stub.failures)
        if failing or (stub.reject_schema and "response_format" in body):
            self.send_response(400 if stub.status == 200 else stub.status)
            self.send_header("Content-Length", str(len(stub.error_body)))
            self.end_headers()
            self.wfile.write(stub.error_body)
            return
        content = stub.answer
        if content is None:
            texts = json.loads(body["messages"][1]["content"])
            content = json.dumps({"texts": ["ES:" + t for t in texts]})
        answer = {"choices": [{"message": {"content": content}}]}
        if stub.usage is not None:
            answer["usage"] = stub.usage
        data = json.dumps(answer).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args) -> None:
        pass


@pytest.fixture
def chat_stub():
    _ChatStub.status, _ChatStub.reject_schema, _ChatStub.answer = 200, False, None
    _ChatStub.usage = None
    _ChatStub.failures, _ChatStub.error_body = 0, b""
    _ChatStub.requests = []
    server = HTTPServer(("127.0.0.1", 0), _ChatStub)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    yield f"http://127.0.0.1:{server.server_port}/v1", _ChatStub
    server.shutdown()


def test_openai_request_shape_and_batching(chat_stub) -> None:
    url, stub = chat_stub
    llm = providers.OpenAICompatible(url, "some-model", api_key="tok", batch_size=2)

    out = llm.translate(["a", "b", "c"], "en", "pt-BR")

    assert out == ["ES:a", "ES:b", "ES:c"]
    assert [json.loads(r["messages"][1]["content"]) for r in stub.requests] == [["a", "b"], ["c"]]
    first = stub.requests[0]
    assert first["path"] == "/v1/chat/completions" and first["auth"] == "Bearer tok"
    assert first["model"] == "some-model" and first["temperature"] == 0
    assert "English (en)" in first["messages"][0]["content"]
    assert "Portuguese (pt-BR)" in first["messages"][0]["content"]
    texts_schema = first["response_format"]["json_schema"]["schema"]["properties"]["texts"]
    assert texts_schema["minItems"] == texts_schema["maxItems"] == 2


def test_openai_sends_extra_fields_without_letting_them_override_its_own(chat_stub) -> None:
    url, stub = chat_stub
    extra = {
        "reasoning": {"enabled": False},
        "provider": {"zdr": True},
        "temperature": 1,
        "model": "x",
    }
    llm = providers.OpenAICompatible(url, "m", extra_body=extra)

    assert llm.translate(["a"], "en", "es") == ["ES:a"]

    sent = stub.requests[0]
    assert sent["reasoning"] == {"enabled": False} and sent["provider"] == {"zdr": True}
    assert sent["model"] == "m" and sent["temperature"] == 0


def test_openai_counts_the_tokens_the_server_reports(chat_stub) -> None:
    url, stub = chat_stub
    stub.usage = {"prompt_tokens": 120, "completion_tokens": 30, "total_tokens": 150}
    meter = providers.Meter()

    providers.OpenAICompatible(url, "m", batch_size=1).translate(["a", "b"], "en", "es", meter)

    assert meter.tokens == 300  # two requests


def test_openai_estimates_tokens_when_the_server_reports_none(chat_stub) -> None:
    url, _ = chat_stub
    meter = providers.Meter()
    providers.OpenAICompatible(url, "m").translate(["hello"], "en", "es", meter)
    assert 100 < meter.tokens < 1000  # the prompt is most of it


def test_openai_counts_answers_it_cannot_use(chat_stub) -> None:
    url, stub = chat_stub
    stub.answer, stub.usage = "not json", {"total_tokens": 40}
    meter = providers.Meter()
    with pytest.raises(providers.ProviderError):
        providers.OpenAICompatible(url, "m").translate(["a", "b"], "en", "es", meter)
    assert meter.tokens == 2 * 40  # the batch, then its first half alone


def test_openai_complete_sends_free_messages_and_counts_images(chat_stub) -> None:
    url, stub = chat_stub
    stub.answer = "cv:\n  name: Jane\n"
    llm = providers.OpenAICompatible(url, "m", extra_body={"temperature": 1, "seed": 7})
    image = {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64," + "A" * 90_000}}
    messages = [{"role": "user", "content": [{"type": "text", "text": "read this"}, image]}]
    meter = providers.Meter()
    assert llm.complete(messages, meter, max_tokens=99) == "cv:\n  name: Jane\n"
    sent = stub.requests[0]
    assert sent["messages"] == messages and sent["max_tokens"] == 99
    assert sent["temperature"] == 0 and sent["seed"] == 7  # extra fields cannot override
    # The estimate counts an image as IMAGE_TOKENS, not its 90 000 base64 characters.
    assert providers.IMAGE_TOKENS < meter.tokens < providers.IMAGE_TOKENS + 100


def test_openai_without_key_sends_no_authorization(chat_stub) -> None:
    url, stub = chat_stub
    providers.OpenAICompatible(url, "m").translate(["a"], "en", "es")
    assert stub.requests[0]["auth"] is None


def test_openai_falls_back_when_structured_output_is_refused(chat_stub) -> None:
    url, stub = chat_stub
    stub.reject_schema = True
    llm = providers.OpenAICompatible(url, "m")

    assert llm.translate(["a"], "en", "es") == ["ES:a"]
    assert llm.translate(["b"], "en", "es") == ["ES:b"]
    # The refusal is remembered: one rejected request, then plain ones.
    assert ["response_format" in r for r in stub.requests] == [True, False, False]


def test_openai_tolerates_fences_and_bare_lists(chat_stub) -> None:
    url, stub = chat_stub
    stub.answer = 'Sure:\n```json\n{"texts": ["hola"]}\n```'
    assert providers.OpenAICompatible(url, "m").translate(["hi"], "en", "es") == ["hola"]
    stub.answer = '["hola"]'
    assert providers.OpenAICompatible(url, "m").translate(["hi"], "en", "es") == ["hola"]


def test_openai_splits_a_batch_with_a_wrong_count(chat_stub) -> None:
    url, stub = chat_stub
    stub.answer = '{"texts": ["only one"]}'
    llm = providers.OpenAICompatible(url, "m", batch_size=4)

    assert llm.translate(["a", "b"], "en", "es") == ["only one", "only one"]
    assert [len(json.loads(r["messages"][1]["content"])) for r in stub.requests] == [2, 1, 1]


def test_openai_bad_answer_for_a_single_text_is_retryable(chat_stub) -> None:
    url, stub = chat_stub
    stub.answer = "no json here"
    with pytest.raises(providers.ProviderError) as exc:
        providers.OpenAICompatible(url, "m").translate(["a"], "en", "es")
    assert exc.value.retryable


@pytest.mark.parametrize(
    ("status", "retryable"), [(429, True), (503, True), (401, False), (404, False)]
)
def test_openai_errors(chat_stub, status: int, retryable: bool) -> None:
    url, stub = chat_stub
    stub.status = status

    with pytest.raises(providers.ProviderError) as exc:
        providers.OpenAICompatible(url, "m", retry_delays=(0, 0)).translate(["a"], "en", "es")

    assert exc.value.retryable is retryable
    # Only rate limits and overloads are sent again (here twice) before giving up.
    assert len(stub.requests) == (3 if status in (429, 503) else 1)


def test_openai_rides_out_a_short_rate_limit(chat_stub) -> None:
    url, stub = chat_stub
    stub.status, stub.failures = 429, 2
    llm = providers.OpenAICompatible(url, "m", retry_delays=(0, 0, 0))

    assert llm.translate(["a"], "en", "es") == ["ES:a"]
    assert len(stub.requests) == 3


def test_openai_fails_at_once_when_the_quota_frees_up_in_hours(chat_stub) -> None:
    url, stub = chat_stub
    stub.status = 429
    stub.error_body = b'[{"error": {"code": 429, "details": [{"retryDelay": "51191s"}]}}]'
    llm = providers.OpenAICompatible(url, "m", retry_delays=(0, 0))

    with pytest.raises(providers.ProviderError) as exc:
        llm.translate(["a"], "en", "es")

    assert not exc.value.retryable and "about 14 h" in str(exc.value)
    assert len(stub.requests) == 1


@pytest.mark.parametrize(
    ("target", "example"),
    [("es", "Desarrollé"), ("pt-BR", "Desenvolvi"), ("de", "Entwickelte"), ("fr", "Développé")],
)
def test_prompt_fixes_one_bullet_form_per_language(target: str, example: str) -> None:
    assert example in providers._prompt("en", target, 3)
    assert "in the form usual for tlh CVs" in providers._prompt("en", "tlh", 3)


def test_openai_unreachable_is_retryable() -> None:
    llm = providers.OpenAICompatible("http://127.0.0.1:9/v1", "m", timeout=2)
    with pytest.raises(providers.ProviderError) as exc:
        llm.translate(["a"], "en", "es")
    assert exc.value.retryable


def test_language_names() -> None:
    assert providers.language_name("es") == "Spanish (es)"
    assert providers.language_name("pt-BR") == "Portuguese (pt-BR)"
    assert providers.language_name("xx") == "xx"


def test_provider_from_env() -> None:
    assert providers.from_env({}) is None
    assert providers.from_env({"TRANSLATION_PROVIDER": "none"}) is None
    llm = providers.from_env(
        {
            "TRANSLATION_PROVIDER": "openai",
            "TRANSLATION_API_URL": "http://inference:8080/v1/",
            "TRANSLATION_MODEL": "m",
            "TRANSLATION_BATCH_SIZE": "5",
        }
    )
    assert isinstance(llm, providers.OpenAICompatible)
    assert llm._url == "http://inference:8080/v1/chat/completions" and llm.batch_size == 5
    with pytest.raises(ValueError):
        providers.from_env({"TRANSLATION_PROVIDER": "openai", "TRANSLATION_MODEL": "m"})
    with pytest.raises(ValueError):
        providers.from_env({"TRANSLATION_PROVIDER": "deepl"})
    base = {
        "TRANSLATION_PROVIDER": "openai",
        "TRANSLATION_API_URL": "http://i/v1",
        "TRANSLATION_MODEL": "m",
    }
    assert providers.from_env({**base, "TRANSLATION_EXTRA_BODY": " "})._extra == {}
    llm = providers.from_env(
        {**base, "TRANSLATION_EXTRA_BODY": '{"reasoning": {"enabled": false}}'}
    )
    assert llm._extra == {"reasoning": {"enabled": False}}
    for bad in ("{not json", "[1, 2]"):
        with pytest.raises(ValueError, match="TRANSLATION_EXTRA_BODY"):
            providers.from_env({**base, "TRANSLATION_EXTRA_BODY": bad})
