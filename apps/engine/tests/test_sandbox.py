import os

import pytest

from cvops_engine import sandbox
from cvops_engine.render import render_text
from cvops_engine.sample import sample_yaml
from cvops_engine.typst_packages import package_path


def compile_pdf(source: str, **kw) -> bytes:
    return sandbox.compile_typst(source, "pdf", package_path=package_path(), **kw)[0]


def test_sample_compiles() -> None:
    source, _ = render_text(sample_yaml("Jane Doe", "en"), "typst")
    assert compile_pdf(source).startswith(b"%PDF-")


def test_png_returns_one_item_per_page() -> None:
    pages = sandbox.compile_typst("a\n#pagebreak()\nb", "png", ppi=20, package_path=package_path())
    assert len(pages) == 2 and all(p.startswith(b"\x89PNG") for p in pages)


def test_endless_loop_is_killed() -> None:
    with pytest.raises(sandbox.CompileLimitError, match="too long"):
        compile_pdf("#for i in range(100000) { for j in range(100000) {} }", timeout=2)


def test_memory_is_capped() -> None:
    bomb = '#let s = "x" * 1000000\n#range(40).fold(s, (acc, _) => acc + acc).len()'
    with pytest.raises(sandbox.CompileLimitError):
        compile_pdf(bomb, timeout=20, memory=512 << 20)


@pytest.mark.parametrize("path", ["/etc/passwd", "../../../etc/passwd"])
def test_files_outside_the_empty_root_are_unreadable(path: str) -> None:
    with pytest.raises(sandbox.CompileError):
        compile_pdf(f'#read("{path}")')


def test_package_downloads_fail(tmp_path) -> None:
    with pytest.raises(sandbox.CompileError, match="download"):
        compile_pdf('#import "@preview/cetz:0.3.1": *\nhi')


def test_child_does_not_inherit_the_environment(monkeypatch) -> None:
    monkeypatch.setenv("DATABASE_URL", "postgres://secret")
    captured = {}
    run = sandbox.subprocess.run

    def spy(*args, **kwargs):
        captured.update(kwargs["env"])
        return run(*args, **kwargs)

    monkeypatch.setattr(sandbox.subprocess, "run", spy)
    compile_pdf("hi")
    assert "DATABASE_URL" not in captured
    assert set(captured) <= {"HOME", "TMPDIR", "LANG", "PATH"} | set(sandbox._NO_NETWORK)
    assert os.environ["DATABASE_URL"] == "postgres://secret"


def test_typst_errors_are_reported() -> None:
    with pytest.raises(sandbox.CompileError, match="expected expression"):
        compile_pdf("#let x = ")


def test_oversized_source_is_refused_without_compiling() -> None:
    with pytest.raises(sandbox.CompileLimitError, match="too large"):
        compile_pdf("x" * (sandbox.MAX_SOURCE_BYTES + 1))


def test_a_crashing_child_is_not_mistaken_for_a_limit(monkeypatch) -> None:
    monkeypatch.setattr(sandbox, "_BOOTSTRAP", "raise SystemExit('boom')")
    with pytest.raises(RuntimeError, match="boom"):
        compile_pdf("hi")
