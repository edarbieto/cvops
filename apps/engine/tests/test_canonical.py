"""The canonical layout every saved CV text is stored in."""

from fastapi.testclient import TestClient

from cvops_engine import canonical
from cvops_engine.http import create_app
from cvops_engine.sample import sample_yaml

ODD = """# my CV
cv:
  name:   Ada Lovelace
  headline: 'Analyst'
  sections:
    summary:
    - Wrote the first program,
      folded by hand.
    experience:
        -   company: Analytical Engines   # kept
            highlights:
              - "Notes: on the engine"
    note: |
      Line one
      Line two
design:
  bold_keywords: [ "Python", "SQL" ]
"""

# An end-of-line comment keeps its column.
CANONICAL = """# my CV
cv:
  name: Ada Lovelace
  headline: 'Analyst'
  sections:
    summary:
      - Wrote the first program, folded by hand.
    experience:
      - company: Analytical Engines       # kept
        highlights:
          - "Notes: on the engine"
    note: |
      Line one
      Line two
design:
  bold_keywords: ["Python", "SQL"]
"""


def test_formats_to_the_canonical_layout():
    assert canonical.format_yaml(ODD) == CANONICAL


def test_is_idempotent():
    assert canonical.format_yaml(CANONICAL) == CANONICAL
    sample = sample_yaml("Ada", "en")
    assert canonical.format_yaml(sample) == sample


def test_leaves_invalid_or_empty_text():
    broken = "cv:\n  name: [unclosed\n"
    assert canonical.format_yaml(broken) == broken
    assert canonical.format_yaml("") == ""
    assert canonical.format_yaml("# only a comment\n") == "# only a comment\n"


def test_http_validate_and_format_return_the_canonical_text():
    client = TestClient(create_app())
    got = client.post("/internal/validate", json={"content": ODD}).json()
    assert got["content"] == CANONICAL
    assert client.post("/internal/format", json={"content": ODD}).json() == {"content": CANONICAL}
    big = "cv:\n  name: " + "x" * 300_000 + "\n"
    assert client.post("/internal/format", json={"content": big}).status_code == 413
