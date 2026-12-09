from cvops_engine import locales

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
