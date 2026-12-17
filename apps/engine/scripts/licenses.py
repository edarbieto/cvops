"""License check of the engine's runtime dependencies (CI, ``make licenses-engine``).

Follows the dependencies of ``pyproject.toml`` (extras included, dev tools not) through
the installed packages' metadata and fails on a license outside ALLOWED or one it cannot
tell. Each package's license comes from its PEP 639 ``License-Expression``, else its
Trove classifiers, else its ``License`` field; REVIEWED settles packages whose metadata
says too little, after reading their license file. The installed packages carry their
license texts in ``*.dist-info``, which the engine image keeps.

    uv run python scripts/licenses.py [--list]
"""

from __future__ import annotations

import re
import sys
import tomllib
from importlib import metadata
from pathlib import Path

from packaging.requirements import Requirement

# Licenses compatible with distributing the engine under the AGPL-3.0.
ALLOWED = {
    "MIT",
    "MIT-CMU",
    "ISC",
    "Apache-2.0",
    "BSD-2-Clause",
    "BSD-3-Clause",
    "0BSD",
    "PSF-2.0",
    "MPL-2.0",
    "LGPL-3.0-only",
    "LGPL-3.0-or-later",
    "Unlicense",
    "HPND",
    "OFL-1.1",
}

# Trove classifiers and free-text License fields, as SPDX identifiers.
NAMES = {
    "mit license": "MIT",
    "mit": "MIT",
    "apache software license": "Apache-2.0",
    "apache 2.0": "Apache-2.0",
    "apache-2.0": "Apache-2.0",
    "apache license 2.0": "Apache-2.0",
    "apache license, version 2.0": "Apache-2.0",
    "bsd license": "BSD-3-Clause",
    "bsd-3-clause": "BSD-3-Clause",
    "bsd 3-clause": "BSD-3-Clause",
    "bsd-2-clause": "BSD-2-Clause",
    "isc license (iscl)": "ISC",
    "isc": "ISC",
    "python software foundation license": "PSF-2.0",
    "mozilla public license 2.0 (mpl 2.0)": "MPL-2.0",
    "gnu lesser general public license v3 (lgplv3)": "LGPL-3.0-only",
    "the unlicense (unlicense)": "Unlicense",
    "historical permission notice and disclaimer (hpnd)": "HPND",
    "sil open font license 1.1 (ofl-1.1)": "OFL-1.1",
}

# Read by hand: the metadata names no license, or not as SPDX.
REVIEWED: dict[str, str] = {
    # "BSD-3-Clause, Apache-2.0, dependency licenses": pypdfium2 itself is Apache-2.0 or
    # BSD-3-Clause, PDFium BSD-3-Clause and Apache-2.0; the libraries PDFium bundles
    # (FreeType under the FTL, ICU, libjpeg-turbo, libpng, OpenJPEG, LittleCMS, zlib) are
    # permissive, with their notices in dist-info/licenses/BUILD_LICENSES/.
    "pypdfium2": "(Apache-2.0 OR BSD-3-Clause) AND BSD-3-Clause AND Apache-2.0",
}


def license_of(dist: metadata.Distribution) -> str | None:
    name = dist.metadata["Name"].lower()
    if name in REVIEWED:
        return REVIEWED[name]
    expression = dist.metadata.get("License-Expression")
    if expression:
        return expression.strip()
    found = [
        NAMES.get(c.split("::")[-1].strip().lower())
        for c in dist.metadata.get_all("Classifier") or []
        if c.startswith("License ::") and "OSI Approved ::" in c or c.startswith("License :: Other")
    ]
    found = [f for f in found if f]
    if found:
        return " OR ".join(dict.fromkeys(found))
    text = (dist.metadata.get("License") or "").strip()
    if text and "\n" not in text and len(text) < 60:
        return NAMES.get(text.lower(), text)
    return None


def allowed(expression: str) -> bool:
    """Whether an SPDX expression can be met with ALLOWED licenses: an OR needs one side,
    an AND both (parentheses group)."""
    tokens = re.findall(r"\(|\)|\bAND\b|\bOR\b|[^\s()]+", expression)
    pos = 0

    def term() -> bool:
        nonlocal pos
        token = tokens[pos]
        pos += 1
        if token == "(":
            value = either()
            pos += 1  # ")"
            return value
        return token in ALLOWED

    def both() -> bool:
        nonlocal pos
        value = term()
        while pos < len(tokens) and tokens[pos] == "AND":
            pos += 1
            value = term() and value
        return value

    def either() -> bool:
        nonlocal pos
        value = both()
        while pos < len(tokens) and tokens[pos] == "OR":
            pos += 1
            value = both() or value
        return value

    try:
        return either() and pos == len(tokens)
    except IndexError:
        return False


def runtime_closure(pyproject: Path) -> dict[str, metadata.Distribution]:
    """The installed distributions the project's dependencies pull in, extras followed
    (``rendercv[full]``), environment markers evaluated for this interpreter."""
    project = tomllib.loads(pyproject.read_text())["project"]
    todo = [Requirement(r) for r in project["dependencies"]]
    seen: dict[str, metadata.Distribution] = {}
    done: set[tuple[str, frozenset[str]]] = set()
    while todo:
        req = todo.pop()
        key = req.name.lower().replace("_", "-")
        if (key, frozenset(req.extras)) in done:
            continue
        done.add((key, frozenset(req.extras)))
        try:
            dist = metadata.distribution(req.name)
        except metadata.PackageNotFoundError:
            continue  # not installed here: a dependency for another platform
        seen[key] = dist
        for raw in dist.requires or []:
            sub = Requirement(raw)
            extras = req.extras or {""}
            if sub.marker is None or any(sub.marker.evaluate({"extra": e}) for e in extras):
                todo.append(sub)
    return seen


def main() -> int:
    root = Path(__file__).resolve().parent.parent
    deps = runtime_closure(root / "pyproject.toml")
    problems = []
    rows = []
    for key in sorted(deps):
        dist = deps[key]
        lic = license_of(dist)
        rows.append(f"{dist.metadata['Name']} {dist.version}: {lic or '?'}")
        if lic is None:
            problems.append(f"{key}: no license in its metadata (read it and add it to REVIEWED)")
        elif not allowed(lic):
            problems.append(f"{key}: {lic} is not allowed")
    if "--list" in sys.argv or problems:
        print("\n".join(rows))
    print(f"{len(deps)} runtime packages checked", file=sys.stderr)
    for p in problems:
        print(f"license check: {p}", file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
