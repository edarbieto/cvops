"""Writes PNGs of the first page of the sample CV in every rendercv theme: a small one
for the gallery and a large one (under large/) for its full-screen view.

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

# A letter page at 60 ppi is 510 × 660 px: sharp on a 2× screen at the gallery's card
# width. At 144 ppi (1224 × 1584 px) the full-screen view stays sharp too.
SIZES = {"": 60, "large": 144}


def main(out: pathlib.Path) -> None:
    folders = {sub: out / sub for sub in SIZES}
    for folder in folders.values():
        folder.mkdir(parents=True, exist_ok=True)
        for old in folder.glob("*.png"):
            if old.stem not in THEMES:
                old.unlink()
    for theme in THEMES:
        typst, diagnostics = render_text(sample_yaml("Alex Morgan", "en", theme), "typst")
        if typst is None:
            sys.exit(f"{theme}: {diagnostics}")
        for sub, ppi in SIZES.items():
            first = sandbox.compile_typst(typst, "png", ppi=ppi, package_path=package_path())[0]
            (folders[sub] / f"{theme}.png").write_bytes(first)
    pngs = sorted(str(p) for folder in folders.values() for p in folder.glob("*.png"))
    if shutil.which("pngquant"):
        subprocess.run(
            ["pngquant", "--force", "--ext", ".png", "--quality", "70-90", "--strip", *pngs],
            check=True,
        )
    for png in pngs:
        print(f"{pathlib.Path(png).relative_to(out)} {pathlib.Path(png).stat().st_size // 1024} KB")


if __name__ == "__main__":
    main(pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "../web/public/themes"))
