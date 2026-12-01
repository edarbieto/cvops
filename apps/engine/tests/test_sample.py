import pytest

from cvops_engine import render, sample


@pytest.mark.parametrize(
    ("tag", "language"),
    [("en", "english"), ("es", "spanish"), ("pt-BR", "portuguese"), ("xx", "english")],
)
def test_rendercv_language(tag, language):
    assert sample.rendercv_language(tag) == language


@pytest.mark.parametrize("locale", ["en", "es"])
def test_sample_is_clean_and_valid(locale, tmp_path, monkeypatch):
    monkeypatch.chdir(tmp_path)
    content = sample.sample_yaml("Jane Doe", locale)
    assert "render_command" not in content
    assert "yaml-language-server" not in content
    assert "  name: Jane Doe\n" in content
    assert "website: https://example.com/" in content
    # The block after render_command survives.
    assert "  bold_keywords:" in content
    result = render.render_typst(content)
    assert result.valid and result.diagnostics == []
    if locale == "es":
        assert "language: spanish" in content
