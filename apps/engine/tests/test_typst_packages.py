import pathlib
import tomllib

import rendercv
import rendercv_fonts
import typst
from rendercv.renderer.templater.templater import render_full_template
from rendercv.schema.rendercv_model_builder import build_rendercv_dictionary_and_model
from rendercv.schema.sample_generator import create_sample_yaml_input_file

from cvops_engine.typst_packages import package_path


def test_vendored_rendercv_package_matches_installed_rendercv() -> None:
    bundled = pathlib.Path(rendercv.__file__).parent / "renderer" / "rendercv_typst"
    version = tomllib.loads((bundled / "typst.toml").read_text())["package"]["version"]
    vendored = package_path() / "preview" / "rendercv" / version

    assert vendored.is_dir(), f"vendor @preview/rendercv:{version} (see typst-packages/README.md)"
    assert (vendored / "lib.typ").read_text() == (bundled / "lib.typ").read_text()


def test_sample_cv_compiles_without_downloading_packages(tmp_path) -> None:
    cache = tmp_path / "typst-cache"
    cache.mkdir()

    _, model = build_rendercv_dictionary_and_model(
        create_sample_yaml_input_file(file_path=None, name="Jane Doe")
    )
    source = tmp_path / "cv.typ"
    source.write_text(render_full_template(model, "typst"))

    compiler = typst.Compiler(
        root=tmp_path,
        font_paths=list(rendercv_fonts.paths_to_font_folders),
        package_path=package_path(),
        package_cache_path=cache,
    )
    pdf = compiler.compile(input=source, format="pdf")

    assert pdf[:5] == b"%PDF-"
    assert not any(cache.iterdir()), "a Typst package was downloaded; vendor it"
