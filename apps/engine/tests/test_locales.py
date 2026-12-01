from fastapi.testclient import TestClient

from cvops_engine import locales, render
from cvops_engine.http import create_app

PRIMARY = """\
cv:
  name: Jane Doe
  headline: Backend engineer
  location: Madrid
  email: jane@example.com
  website: https://example.com/
  social_networks:
    - network: GitHub
      username: jane
  sections:
    summary:
      - I build **reliable** systems.
    experience:
      - company: Acme
        position: Senior engineer
        start_date: 2021-01
        end_date: present
        location: Remote
        summary: Payments platform.
        highlights:
          - Cut latency by 40%
          - Led a team of 5
    education:
      - institution: Uni
        area: Computer Science
        degree: BS
        date: '2015'
    skills:
      - label: Languages
        details: Go, Python
    publications:
      - title: A paper
        authors: [Jane Doe]
        journal: Journal
        date: 2020-01
    notes:
      - bullet: Open to relocation
    talks:
      - name: '[Talk](https://example.com/talk)'
        date: '2022'
design:
  theme: classic
locale:
  language: english
"""

SECONDARY = (
    PRIMARY.replace("Backend engineer", "Ingeniera backend")
    .replace("    summary:\n      - I build", "    resumen:\n      - Construyo")
    .replace("**reliable** systems.", "sistemas **fiables**.")
    .replace("    experience:", "    experiencia:")
    .replace("Senior engineer", "Ingeniera sénior")
    .replace("Payments platform.", "Plataforma de pagos.")
    .replace("Cut latency by 40%", "Reduje la latencia un 40%")
    .replace("Computer Science", "Informática")
    .replace("label: Languages", "label: Lenguajes")
    .replace("Open to relocation", "Disponible para reubicación")
    .replace("language: english", "language: spanish")
)


def test_leaves_cover_prose_and_skip_names_dates_and_links() -> None:
    found = locales.leaves(PRIMARY)

    assert found["cv.headline"] == "Backend engineer"
    assert found["cv.sections[0].title"] == "summary"
    assert found["cv.sections[0].entries[0]"] == "I build **reliable** systems."
    assert found["cv.sections[1].entries[0].position"] == "Senior engineer"
    assert found["cv.sections[1].entries[0].highlights[1]"] == "Led a team of 5"
    assert found["cv.sections[2].entries[0].degree"] == "BS"
    assert found["cv.sections[3].entries[0].details"] == "Go, Python"
    assert found["cv.sections[5].entries[0].bullet"] == "Open to relocation"
    assert found["cv.sections[6].entries[0].name"] == "[Talk](https://example.com/talk)"
    values = set(found.values())
    for kept in ("Jane Doe", "Madrid", "Acme", "Remote", "Uni", "A paper", "Journal", "jane"):
        assert kept not in values
    assert not any(".start_date" in p or ".date" in p for p in found)


def test_translated_secondary_passes_and_reports_changed_leaves() -> None:
    result = locales.check_structure(SECONDARY, PRIMARY)

    assert result.valid, result.diagnostics
    by_path = {t.path: t for t in result.translations}
    assert by_path["cv.sections[1].title"].text == "experiencia"
    position = by_path["cv.sections[1].entries[0].position"]
    assert position.source_text == "Senior engineer"
    assert position.text == "Ingeniera sénior"
    assert position.source_hash == locales.source_hash("Senior engineer")
    # Unchanged leaves are not translations.
    assert "cv.sections[1].entries[0].highlights[1]" not in by_path
    assert "cv.sections[2].entries[0].degree" not in by_path


def test_secondary_cannot_change_structure_or_copied_fields() -> None:
    cases = {
        "a new highlight": (
            SECONDARY.replace("- Led a team of 5", "- Led a team of 5\n          - Extra"),
            "cv.sections[1].entries[0].highlights",
        ),
        "a changed date": (
            SECONDARY.replace("start_date: 2021-01", "start_date: 2021-02"),
            "cv.sections[1].entries[0].start_date",
        ),
        "a changed company": (
            SECONDARY.replace("company: Acme", "company: Acme SL"),
            "cv.sections[1].entries[0].company",
        ),
        "a changed email": (SECONDARY.replace("jane@example", "ana@example"), "cv.email"),
        "a new field": (
            SECONDARY.replace("  location: Madrid", "  location: Madrid\n  phone: '+34600000000'"),
            "cv.phone",
        ),
        "a changed design": (SECONDARY.replace("theme: classic", "theme: sb2nov"), "design.theme"),
    }
    for name, (content, path) in cases.items():
        result = locales.check_structure(content, PRIMARY)
        assert not result.valid, name
        assert [d.path for d in result.diagnostics] == [path], name
        assert result.translations == [], name


def test_reordered_sections_are_a_structural_change() -> None:
    swapped = PRIMARY.replace("    notes:\n      - bullet", "    zz:\n      - bullet")
    moved = swapped.replace(
        "    talks:\n      - name: '[Talk](https://example.com/talk)'\n        date: '2022'\n", ""
    ).replace("    zz:", "    talks:\n      - name: x\n        date: '2022'\n    zz:")

    result = locales.check_structure(moved, PRIMARY)

    assert not result.valid


def test_source_hash_ignores_whitespace_and_unicode_form() -> None:
    assert locales.source_hash("  Led  a\nteam ") == locales.source_hash("Led a team")
    assert locales.source_hash("Ingeniera sénior") == locales.source_hash("Ingeniera sénior")
    assert locales.source_hash("Led a team") != locales.source_hash("Led a team.")


def test_unreadable_primary_is_reported() -> None:
    result = locales.check_structure(SECONDARY, "cv: [unclosed\n")

    assert not result.valid
    assert result.diagnostics[0].path is None


def test_validate_endpoint_checks_structure_with_primary_content() -> None:
    client = TestClient(create_app())

    ok = client.post(
        "/internal/validate", json={"content": SECONDARY, "primary_content": PRIMARY}
    ).json()
    assert ok["valid"] is True
    assert ok["structure"]["valid"] is True
    first = ok["structure"]["translations"][0]
    assert {"path", "source_text", "source_hash", "text"} <= first.keys()

    bad = client.post(
        "/internal/validate",
        json={
            "content": SECONDARY.replace("company: Acme", "company: X"),
            "primary_content": PRIMARY,
        },
    ).json()
    assert bad["valid"] is True
    assert bad["structure"]["valid"] is False
    assert bad["structure"]["diagnostics"][0]["path"] == "cv.sections[1].entries[0].company"

    plain = client.post("/internal/validate", json={"content": PRIMARY}).json()
    assert "structure" not in plain


def test_validate_endpoint_rejects_oversized_primary_content() -> None:
    client = TestClient(create_app())

    response = client.post(
        "/internal/validate",
        json={"content": PRIMARY, "primary_content": "x" * (render.MAX_CONTENT_BYTES + 1)},
    )

    assert response.status_code == 413
