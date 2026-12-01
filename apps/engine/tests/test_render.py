import os
import pathlib

import pytest
from rendercv.schema.sample_generator import create_sample_yaml_input_file

from cvops_engine import render

MINIMAL = """\
cv:
  name: Jane Doe
  sections:
    experience:
      - company: Acme
        position: Engineer
        start_date: 2020-01
        end_date: present
"""


@pytest.fixture(autouse=True)
def empty_cwd(tmp_path, monkeypatch):
    monkeypatch.chdir(tmp_path)


def test_sample_renders_to_typst():
    result = render.render_typst(create_sample_yaml_input_file(file_path=None, name="Jane Doe"))
    assert result.valid
    assert result.typst.startswith("// Import the rendercv function")
    assert '#import "@preview/rendercv:' in result.typst
    # The sample's empty render_command block is dropped silently.
    assert result.diagnostics == []


def test_minimal_cv_renders():
    result = render.render_typst(MINIMAL)
    assert result.valid and "Jane Doe" in result.typst


def test_schema_error_points_to_yaml_path_and_line():
    result = render.render_typst(MINIMAL.replace("2020-01", "not-a-date"))
    assert result.typst is None
    by_path = {d.path: d for d in result.diagnostics}
    d = by_path["cv.sections.experience[0].start_date"]
    assert d.severity == "error" and "not a valid date" in d.message
    assert (d.line, d.column) == (7, 9)


def test_yaml_syntax_error_has_location():
    result = render.validate("cv:\n  name: [unclosed\n")
    assert not result.valid
    assert result.diagnostics[0].line is not None
    assert result.diagnostics[0].message.startswith("Invalid YAML")


@pytest.mark.parametrize("content", ["", "just a string", "- a\n- list\n"])
def test_non_mapping_documents_are_rejected_cleanly(content):
    result = render.validate(content)
    assert not result.valid
    assert result.diagnostics


@pytest.mark.parametrize("photo", ["/etc/passwd", "https://example.org/me.jpg", "me.jpg"])
def test_photos_are_rejected(photo):
    result = render.render_typst(
        MINIMAL.replace("  name: Jane Doe\n", f"  name: Jane Doe\n  photo: {photo}\n")
    )
    assert result.typst is None
    assert [d.path for d in result.diagnostics] == ["cv.photo"]
    assert result.diagnostics[0].line == 3


def test_render_command_paths_are_ignored_with_warning():
    content = (
        MINIMAL
        + "settings:\n  render_command:\n    design: /etc/passwd\n    pdf_path: /tmp/x.pdf\n"
    )
    result = render.render_typst(content)
    assert result.valid and result.typst
    assert [(d.severity, d.path) for d in result.diagnostics] == [
        ("warning", "settings.render_command")
    ]


def test_custom_theme_folder_in_cwd_is_never_loaded(tmp_path):
    # A custom theme is a folder with an __init__.py that rendercv imports. The engine
    # runs from an empty directory, so a theme can only fail to resolve.
    render.ensure_empty_workdir()
    assert not any(pathlib.Path.cwd().iterdir())
    result = render.validate(MINIMAL + "design:\n  theme: evil\n")
    assert not result.valid


def test_oversized_content_is_refused():
    with pytest.raises(render.ContentTooLargeError):
        render.validate("cv:\n  name: " + "x" * render.MAX_CONTENT_BYTES)


def test_ensure_empty_workdir_moves_out_of_non_empty_dir(tmp_path):
    (tmp_path / "evil").mkdir()
    os.chdir(tmp_path)
    new = render.ensure_empty_workdir()
    assert new != tmp_path and pathlib.Path.cwd() == new and not any(new.iterdir())


def test_render_command_output_paths_are_dropped_silently():
    content = (
        MINIMAL
        + "settings:\n  render_command:\n    pdf_path: /tmp/x.pdf\n    dont_generate_png: true\n"
    )
    result = render.render_typst(content)
    assert result.valid and result.diagnostics == []


def test_concurrent_calls_do_not_corrupt_each_other():
    from concurrent.futures import ThreadPoolExecutor

    def go(i: int) -> bool:
        return render.render_typst(MINIMAL.replace("Jane", f"Jane{i}")).valid

    with ThreadPoolExecutor(8) as pool:
        assert all(pool.map(go, range(64)))


def test_rendercv_internal_errors_become_diagnostics():
    # rendercv 2.8 raises KeyError for a design mapping without `theme`.
    result = render.render_typst(MINIMAL + "design:\n  page:\n    size: a4\n")
    assert not result.valid
    assert result.diagnostics[0].message == render.UNEXPECTED


@pytest.mark.parametrize(
    ("content", "line", "column", "message"),
    [
        ("cv:\n  name: Jane\n   bad: x\n", 3, 7, "Unexpected ':' here"),
        ("cv:\n\tname: Jane\n", 2, 1, "Tabs cannot be used"),
        ("cv:\n  name: J\n  name: K\n", 3, 3, 'The key "name" appears twice'),
        ('cv:\n  name: "Jane\n', 3, 1, "unclosed quote or bracket, opened on line 2"),
        ("cv:\n  name: [Jane\n", 3, 1, "unclosed quote or bracket, opened on line 2"),
        ("- a\nb: c\n", 2, 1, "Expected <block end>"),
    ],
)
def test_yaml_syntax_errors_are_explained(content, line, column, message):
    [d] = render.validate(content).diagnostics
    assert d.severity == "error" and message in d.message and d.message.startswith("Invalid YAML")
    assert (d.line, d.column) == (line, column)


@pytest.mark.parametrize(
    "content",
    [
        "cv:\n  name: " + "[" * 5000 + "]" * 5000 + "\n",
        "cv:\n" + "".join(" " * (i + 1) + f"k{i}:\n" for i in range(400)),
    ],
)
def test_deep_nesting_is_refused_quickly(content):
    import time

    start = time.monotonic()
    [d] = render.validate(content).diagnostics
    assert "nested more than" in d.message and d.line is not None
    assert time.monotonic() - start < 0.5


def test_brackets_inside_quotes_or_comments_do_not_count_as_nesting():
    content = MINIMAL.replace("Jane Doe", "'Jane " + "[" * 100 + "'") + "# " + "{" * 100 + "\n"
    assert render.validate(content).valid


@pytest.mark.parametrize(
    "content",
    [
        # Alias bomb: 10^8 nodes once expanded.
        "\n".join(
            [f"a0: &a0 [{','.join(['lol'] * 10)}]"]
            + [f"a{i}: &a{i} [{','.join([f'*a{i - 1}'] * 10)}]" for i in range(1, 9)]
        )
        + "\ncv:\n  name: Jane\n  sections:\n    about: *a8\n",
        "cv: !!python/object/apply:os.system ['echo pwned']\n",
        "cv:\n  name: !!python/name:os.system\n",
        "cv:\n  name: Jane\ndesign:\n  theme: ../../etc\n",
    ],
)
def test_hostile_yaml_is_rejected_without_side_effects(content):
    result = render.validate(content)
    assert not result.valid
