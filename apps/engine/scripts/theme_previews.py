"""Writes a PNG of the first page of the sample CV in every rendercv theme.

The web app shows them when a CV is created or its theme changed. Run after upgrading
rendercv, from apps/engine:

    uv run python scripts/theme_previews.py ../web/public/themes

With pngquant installed, the images are also compressed (about a third of the size).
"""

import pathlib
import shutil
import subprocess
import sys

from cvops_engine import sandbox
from cvops_engine.render import render_text
from cvops_engine.sample import THEMES, sample_yaml
from cvops_engine.typst_packages import package_path

# A4 at 60 ppi is 496 × 702 px: sharp on a 2× screen at the gallery's card width.
PPI = 60


def main(out: pathlib.Path) -> None:
    out.mkdir(parents=True, exist_ok=True)
    for old in out.glob("*.png"):
        if old.stem not in THEMES:
            old.unlink()
    for theme in THEMES:
        typst, diagnostics = render_text(sample_yaml("Alex Morgan", "en", theme), "typst")
        if typst is None:
            sys.exit(f"{theme}: {diagnostics}")
        first = sandbox.compile_typst(typst, "png", ppi=PPI, package_path=package_path())[0]
        (out / f"{theme}.png").write_bytes(first)
    if shutil.which("pngquant"):
        pngs = sorted(str(p) for p in out.glob("*.png"))
        subprocess.run(
            ["pngquant", "--force", "--ext", ".png", "--quality", "70-90", "--strip", *pngs],
            check=True,
        )
    for theme in THEMES:
        print(f"{theme}.png {(out / f'{theme}.png').stat().st_size // 1024} KB")


if __name__ == "__main__":
    main(pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "../web/public/themes"))
