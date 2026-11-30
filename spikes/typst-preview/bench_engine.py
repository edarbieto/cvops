"""Spike: measure YAML -> Typst (templating) vs Typst -> SVG/PDF (compilation) in Python.

Usage (from apps/engine):
    uv run python ../../spikes/typst-preview/bench_engine.py OUT_DIR

Writes OUT_DIR/cv.typ, OUT_DIR/package/preview/rendercv/<ver>/ and prints timings.
"""

import pathlib
import shutil
import statistics
import sys
import tempfile
import time

import rendercv_fonts
import typst
from rendercv.renderer.pdf_png import get_package_path
from rendercv.renderer.templater.templater import render_full_template
from rendercv.schema.rendercv_model_builder import build_rendercv_dictionary_and_model
from rendercv.schema.sample_generator import create_sample_yaml_input_file

RUNS = 20


def timed(fn, runs: int = RUNS) -> tuple[float, float, object]:
    samples, result = [], None
    for _ in range(runs):
        start = time.perf_counter()
        result = fn()
        samples.append((time.perf_counter() - start) * 1000)
    return statistics.median(samples), max(samples), result


def main() -> None:
    out = pathlib.Path(sys.argv[1]).resolve()
    out.mkdir(parents=True, exist_ok=True)

    yaml_text = create_sample_yaml_input_file(file_path=None, name="Jane Doe", theme="classic")

    def to_typst() -> str:
        _, model = build_rendercv_dictionary_and_model(yaml_text)
        return render_full_template(model, "typst")

    to_typst()  # warm caches (Jinja env, pydantic)
    med, worst, typst_src = timed(to_typst)
    print(f"yaml->typst      median {med:7.2f} ms   max {worst:7.2f} ms")

    (out / "cv.typ").write_text(typst_src, encoding="utf-8")
    (out / "cv.yaml").write_text(yaml_text, encoding="utf-8")
    shutil.copytree(get_package_path(), out / "package", dirs_exist_ok=True)

    with tempfile.TemporaryDirectory() as root:
        src = pathlib.Path(root) / "cv.typ"
        src.write_text(typst_src, encoding="utf-8")
        compiler = typst.Compiler(
            root=root,
            font_paths=list(rendercv_fonts.paths_to_font_folders),
            package_path=get_package_path(),
        )
        start = time.perf_counter()
        compiler.compile(input=src, format="svg")
        print(f"typst->svg cold  {(time.perf_counter() - start) * 1000:7.2f} ms  (font scan + first compile)")
        for fmt in ("svg", "pdf"):
            med, worst, _ = timed(lambda f=fmt: compiler.compile(input=src, format=f))
            print(f"typst->{fmt} warm  median {med:7.2f} ms   max {worst:7.2f} ms")

    print(f"typst source: {len(typst_src)} bytes -> {out / 'cv.typ'}")


if __name__ == "__main__":
    main()
