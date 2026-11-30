"""Location of the vendored Typst packages (see typst-packages/README.md)."""

import os
import pathlib

_DEFAULT = pathlib.Path(__file__).resolve().parents[2] / "typst-packages"


def package_path() -> pathlib.Path:
    """Directory laid out as <namespace>/<name>/<version>/, passed to the Typst compiler.

    Overridable with CVOPS_TYPST_PACKAGES (used by the container image).
    """
    return pathlib.Path(os.environ.get("CVOPS_TYPST_PACKAGES", _DEFAULT))
