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

    def translate(self, texts, source, target):
        self.calls.append(texts)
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


def test_batch_restores_markup_and_layout() -> None:
    class Spanish(FakeProvider):
        def translate(self, texts, source, target):
            return [t.replace("team", "equipo").replace("nested", "anidado") for t in texts]

    result = batch.translate(Spanish(), ["led **a** team", "first\n  - nested\n"], "en", "es")

    assert result.texts == ["led **a** equipo", "first\n  - anidado\n"]


def test_batch_marks_only_texts_with_broken_markup() -> None:
    class Lossy(FakeProvider):
        def translate(self, texts, source, target):
            return ["sin enlace" if "<a" in t else t for t in texts]

    result = batch.translate(Lossy(), ["ok **a**", "x\n  - [l](https://e.com)"], "en", "es")

    assert result.texts == ["ok **a**", None]


def test_batch_with_nothing_to_send_skips_the_provider() -> None:
    fake = FakeProvider()

    assert batch.translate(fake, [], "en", "es").texts == []
    assert fake.calls == []


# --- DeepL over HTTP -------------------------------------------------------------------


class _DeepLStub(BaseHTTPRequestHandler):
    status = 200
    requests: list[dict] = []

    def do_POST(self) -> None:  # noqa: N802
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        type(self).requests.append(
            {"path": self.path, "auth": self.headers["Authorization"], **body}
        )
        if type(self).status != 200:
            self.send_response(type(self).status)
            self.end_headers()
            return
        out = {"translations": [{"text": "ES:" + t} for t in body["text"]]}
        data = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args) -> None:
        pass


@pytest.fixture
def deepl_stub():
    _DeepLStub.status, _DeepLStub.requests = 200, []
    server = HTTPServer(("127.0.0.1", 0), _DeepLStub)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    yield f"http://127.0.0.1:{server.server_port}", _DeepLStub
    server.shutdown()


def test_deepl_request_shape_and_batching(deepl_stub) -> None:
    url, stub = deepl_stub
    deepl = providers.DeepL("key:fx", base_url=url)
    deepl.batch_size = 2

    out = deepl.translate(["a", "b", "c"], "en", "pt-BR")

    assert out == ["ES:a", "ES:b", "ES:c"]
    assert [len(r["text"]) for r in stub.requests] == [2, 1]
    first = stub.requests[0]
    assert first["path"] == "/v2/translate" and first["auth"] == "DeepL-Auth-Key key:fx"
    assert first["source_lang"] == "EN" and first["target_lang"] == "PT-BR"
    assert first["tag_handling"] == "xml" and first["ignore_tags"] == ["x"]


@pytest.mark.parametrize(
    ("status", "retryable"), [(429, True), (503, True), (456, False), (403, False)]
)
def test_deepl_errors(deepl_stub, status: int, retryable: bool) -> None:
    url, stub = deepl_stub
    stub.status = status

    with pytest.raises(providers.ProviderError) as exc:
        providers.DeepL("key", base_url=url).translate(["a"], "en", "es")

    assert exc.value.retryable is retryable


def test_deepl_endpoint_and_codes() -> None:
    assert providers.DeepL("k:fx")._url == "https://api-free.deepl.com/v2/translate"
    assert providers.DeepL("k")._url == "https://api.deepl.com/v2/translate"
    assert providers.DeepL.target_code("en") == "EN-US"
    assert providers.DeepL.target_code("es-419") == "ES"
    assert providers.DeepL("k").supports("es") and not providers.DeepL("k").supports("xx")


def test_provider_from_env() -> None:
    assert providers.from_env({}) is None
    assert providers.from_env({"TRANSLATION_PROVIDER": "none"}) is None
    assert isinstance(
        providers.from_env({"TRANSLATION_PROVIDER": "deepl", "DEEPL_API_KEY": "k"}), providers.DeepL
    )
    with pytest.raises(ValueError):
        providers.from_env({"TRANSLATION_PROVIDER": "deepl"})
    with pytest.raises(ValueError):
        providers.from_env({"TRANSLATION_PROVIDER": "magic"})
