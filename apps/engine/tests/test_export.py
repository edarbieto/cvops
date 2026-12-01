import io
import zipfile

import pytest

from cvops_engine import export
from cvops_engine.sample import sample_yaml

PNG_MAGIC = b"\x89PNG\r\n\x1a\n"


@pytest.fixture(scope="module")
def sample() -> str:
    return sample_yaml("Jane Doe", "en")


def test_pdf(sample: str) -> None:
    out = export.export(sample, "pdf")
    assert out.data.startswith(b"%PDF-")
    assert (out.media_type, out.extension) == ("application/pdf", "pdf")


def test_png_is_an_image_or_a_zip_of_pages(sample: str) -> None:
    out = export.export(sample, "png")
    if out.extension == "png":
        assert out.data.startswith(PNG_MAGIC)
    else:
        assert out.media_type == "application/zip"
        with zipfile.ZipFile(io.BytesIO(out.data)) as zf:
            names = zf.namelist()
            assert names[0] == "page-1.png" and len(names) > 1
            assert zf.read(names[0]).startswith(PNG_MAGIC)


def test_multi_page_png_zip_keeps_page_order() -> None:
    data = export._zip_pages([PNG_MAGIC + b"1", PNG_MAGIC + b"2"])
    with zipfile.ZipFile(io.BytesIO(data)) as zf:
        assert zf.namelist() == ["page-1.png", "page-2.png"]
        assert zf.read("page-2.png").endswith(b"2")


@pytest.mark.parametrize(
    ("fmt", "media", "ext"),
    [
        ("typst", "text/plain; charset=utf-8", "typ"),
        ("markdown", "text/markdown; charset=utf-8", "md"),
        ("html", "text/html; charset=utf-8", "html"),
    ],
)
def test_text_formats(sample: str, fmt: str, media: str, ext: str) -> None:
    out = export.export(sample, fmt)
    assert (out.media_type, out.extension) == (media, ext)
    assert "Jane Doe" in out.data.decode("utf-8")


def test_html_is_a_full_document(sample: str) -> None:
    html = export.export(sample, "html").data.decode()
    assert "<html" in html.lower() and "<body" in html.lower()


def test_invalid_cv_raises_with_diagnostics() -> None:
    with pytest.raises(export.ExportError) as exc:
        export.export("cv:\n  name: Jane\n  photo: /etc/passwd\n", "pdf")
    assert [d.path for d in exc.value.diagnostics] == ["cv.photo"]


def test_unknown_format_is_rejected(sample: str) -> None:
    with pytest.raises(ValueError):
        export.export(sample, "docx")


def test_typst_injected_through_yaml_cannot_hang_the_export(monkeypatch) -> None:
    monkeypatch.setattr(export.sandbox, "TIMEOUT_SECONDS", 2.0)
    loop = "#for i in range(100000) { for j in range(100000) {} }"
    content = f'cv:\n  name: Jane\n  sections:\n    about:\n      - "{loop}"\n'
    with pytest.raises(export.ExportLimitError):
        export.export(content, "pdf")
