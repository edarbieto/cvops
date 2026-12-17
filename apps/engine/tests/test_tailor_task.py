from __future__ import annotations

import json
import uuid

import psycopg
import pytest

from cvops_engine import ai_quota
from cvops_engine.queue import Task
from cvops_engine.tailoring import task as tl
from cvops_engine.translation.providers import ProviderError
from cvops_engine.worker import PermanentError

SOURCE = """\
# my CV
cv:
  name: Jane Doe
  headline: Backend engineer
  email: jane@example.com
  sections:
    summary:
      - Backend engineer with **8 years** in payments.
    experience:
      - company: Acme
        position: Senior engineer
        start_date: 2021-01
        end_date: present
        highlights:
          - Cut latency with caching
          - Ran the on-call rotation
    hobbies:
      - Chess
design:
  theme: classic  # keep this comment
"""

TAILORED = {
    "headline": "Senior backend engineer | Payments, Go",
    "sections": [
        {
            "title": "experience",
            "entries": [
                {
                    "company": "Acme",
                    "position": "Senior engineer",
                    "start_date": "2021-01",
                    "end_date": "present",
                    "highlights": ["Cut payment API latency with caching"],
                }
            ],
        },
        {"title": "summary", "entries": ["Payments backend engineer with **8 years**."]},
    ],
}


def test_to_model_sends_only_the_headline_and_sections() -> None:
    data = tl.to_model(tl._yaml().load(SOURCE)["cv"])
    assert set(data) == {"headline", "sections"}
    assert [s["title"] for s in data["sections"]] == ["summary", "experience", "hobbies"]
    assert data["sections"][1]["entries"][0]["start_date"] == "2021-01"
    json.dumps(data)  # plain JSON


def test_apply_answer_keeps_the_rest_and_brings_back_dropped_sections() -> None:
    out = tl.apply_answer(SOURCE, TAILORED)
    doc = tl._yaml().load(out)
    cv = doc["cv"]
    assert cv["name"] == "Jane Doe" and cv["email"] == "jane@example.com"
    assert cv["headline"] == "Senior backend engineer | Payments, Go"
    # The model's order first; the section it dropped comes back unchanged at the end.
    assert list(cv["sections"]) == ["experience", "summary", "hobbies"]
    assert cv["sections"]["hobbies"] == ["Chess"]
    assert "# keep this comment" in out and out.startswith("# my CV")


def test_dates_always_come_from_the_source() -> None:
    answer = json.loads(json.dumps(TAILORED))
    entry = answer["sections"][0]["entries"][0]
    # The model merged the dates into one free-text date: the source's come back.
    for f in ("start_date", "end_date"):
        del entry[f]
    entry["date"] = "2021 – now"
    acme = tl._yaml().load(tl.apply_answer(SOURCE, answer))["cv"]["sections"]["experience"][0]
    assert "date" not in acme and str(acme["start_date"]) == "2021-01"
    assert acme["end_date"] == "present"
    # The model never sees empty fields.
    source = SOURCE.replace(
        "        start_date: 2021-01", "        date:\n        start_date: 2021-01"
    )
    sent = tl.to_model(tl._yaml().load(source)["cv"])["sections"][1]["entries"][0]
    assert "date" not in sent and sent["start_date"] == "2021-01"


def test_apply_answer_renames_duplicates_and_rejects_empty_answers() -> None:
    answer = {"sections": [{"title": "a", "entries": ["x"]}, {"title": "a", "entries": ["y"]}]}
    cv = tl._yaml().load(tl.apply_answer(SOURCE, answer))["cv"]
    assert list(cv["sections"])[:2] == ["a", "a (2)"]
    assert cv["headline"] == "Backend engineer"  # no headline in the answer: unchanged
    for bad in ({"sections": []}, {"sections": [{"title": "a", "entries": "x"}]}):
        with pytest.raises(ValueError):
            tl.apply_answer(SOURCE, bad)
    assert tl.parse_answer('```json\n{"sections": []}\n```') == {"sections": []}


class Model:
    def __init__(self, *answers: str, error: ProviderError | None = None) -> None:
        self.answers, self.error = list(answers), error
        self.calls: list[tuple[list[dict], dict | None]] = []

    def complete(self, messages, meter, max_tokens=0, schema=None):
        if self.error:
            raise self.error
        self.calls.append((list(messages), schema))
        meter.tokens += 500
        return self.answers.pop(0)


class Fixture:
    def __init__(self, conn: psycopg.Connection) -> None:
        self.conn = conn
        self.user, self.cv, self.version, self.jd = (uuid.uuid4() for _ in range(4))
        conn.execute("INSERT INTO users (id, email) VALUES (%s, 't@example.test')", (self.user,))
        conn.execute(
            "INSERT INTO cvs (id, user_id, title, primary_locale) VALUES (%s, %s, 'CV', 'en')",
            (self.cv, self.user),
        )
        conn.execute(
            """INSERT INTO cv_versions (id, cv_id, number, message, committed_locale,
               engine_version) VALUES (%s, %s, 2, 'm', 'en', '2.8')""",
            (self.version, self.cv),
        )
        conn.execute(
            """INSERT INTO cv_version_contents (version_id, locale, content, origin,
               translation_status) VALUES (%s, 'en', %s, 'manual', 'none'),
               (%s, 'fr', 'cv: {}', 'manual', 'none'), (%s, 'es', 'cv: {}', 'machine', 'done'),
               (%s, 'de', NULL, 'machine', 'pending')""",
            (self.version, SOURCE, self.version, self.version, self.version),
        )
        conn.execute(
            """INSERT INTO job_descriptions (id, user_id, cv_id, company, title, description,
               status) VALUES (%s, %s, %s, 'Globex', 'Payments engineer', 'We use Go.', 'saved')""",
            (self.jd, self.user, self.cv),
        )

    def task(self, **override) -> Task:
        payload = {
            "cv_id": str(self.cv),
            "version_id": str(self.version),
            "job_description_id": str(self.jd),
        } | override
        return Task(uuid.uuid4(), self.user, "tailor", payload, 1, 2)


@pytest.fixture
def fx(conn: psycopg.Connection) -> Fixture:
    return Fixture(conn)


def test_tailors_the_version_to_the_job(fx: Fixture) -> None:
    model = Model(json.dumps(TAILORED))
    result = tl.TailorHandler(model, 0)(fx.conn, fx.task())
    assert result["valid"] and not result["repaired"] and result["tokens"] == 500
    assert result["version"] == 2 and result["locale"] == "en"
    assert result["locales"] == ["es", "fr"]  # with content; the pending one is not offered
    assert "Cut payment API latency" in result["yaml"]
    messages, schema = model.calls[0]
    assert schema == tl.SCHEMA and "English" in messages[0]["content"]
    assert "Payments engineer at Globex" in messages[1]["content"]
    assert "We use Go." in messages[1]["content"]
    assert "jane@example.com" not in messages[1]["content"]  # contact details stay home


def test_one_repair_turn(fx: Fixture) -> None:
    broken = json.loads(json.dumps(TAILORED))
    # A text and an experience entry in one section: rendercv rejects mixed entry types.
    broken["sections"][0]["entries"].append("a stray paragraph")
    model = Model("not json", json.dumps(broken), json.dumps(TAILORED))
    result = tl.TailorHandler(model, 0)(fx.conn, fx.task())
    assert result["repaired"] and result["tokens"] == 1000
    assert "cannot be used" in model.calls[1][0][-1]["content"]
    # Still invalid after the repair: returned, but marked invalid.
    result = tl.TailorHandler(Model(json.dumps(broken), json.dumps(broken)), 0)(fx.conn, fx.task())
    assert not result["valid"]
    with pytest.raises(PermanentError, match=tl.AI_UNAVAILABLE):
        tl.TailorHandler(Model("no", "still no"), 0)(fx.conn, fx.task())


def test_missing_sources_quota_and_provider_errors(fx: Fixture) -> None:
    with pytest.raises(PermanentError, match=tl.NOT_FOUND):
        tl.TailorHandler(Model(), 0)(fx.conn, fx.task(job_description_id=str(uuid.uuid4())))
    with pytest.raises(PermanentError, match="invalid tailor payload"):
        tl.TailorHandler(Model(), 0)(fx.conn, fx.task(cv_id="nope"))
    with pytest.raises(PermanentError, match=tl.AI_UNAVAILABLE):
        tl.TailorHandler(None, 0)(fx.conn, fx.task())
    with pytest.raises(PermanentError, match=ai_quota.QUOTA_EXCEEDED):
        tl.TailorHandler(Model(), 10)(fx.conn, fx.task())
    with pytest.raises(ProviderError):
        tl.TailorHandler(Model(error=ProviderError("503", retryable=True)), 0)(fx.conn, fx.task())
    refused = Model(error=ProviderError("401", retryable=False))
    with pytest.raises(PermanentError, match=tl.AI_UNAVAILABLE):
        tl.TailorHandler(refused, 0)(fx.conn, fx.task())


def test_forget_drops_old_yaml(fx: Fixture) -> None:
    from psycopg.types.json import Jsonb

    for age in ("2 days", "1 hour"):
        fx.conn.execute(
            """INSERT INTO tasks (id, user_id, kind, payload, status, result, updated_at)
               VALUES (%s, %s, 'tailor', '{}', 'done', %s, now() - %s::interval)""",
            (uuid.uuid4(), fx.user, Jsonb({"tokens": 5, "yaml": "cv: {}"}), age),
        )
    tl.forget(fx.conn)
    rows = fx.conn.execute(
        "SELECT result ? 'yaml', result ->> 'tokens' FROM tasks ORDER BY updated_at"
    ).fetchall()
    assert rows == [(False, "5"), (True, "5")]


def test_match_is_computed_from_the_requirements() -> None:
    answer = {
        "requirements": [
            {"requirement": "Go", "met": True},
            {"requirement": "Kafka", "met": False},
            {"requirement": "Python", "met": False},
            {"requirement": " ", "met": True},  # ignored
        ]
    }
    assert tl.match(answer) == {
        "score": 33,
        "requirements": [
            {"requirement": "Go", "met": True},
            {"requirement": "Kafka", "met": False},
            {"requirement": "Python", "met": False},
        ],
    }
    # A re-run keeps the earlier list; what the person confirmed counts as met.
    fit = tl.match(answer, fixed=["Go", "Kafka", "Rust"], confirmed=["kafka"])
    assert [r["met"] for r in fit["requirements"]] == [True, True, False]
    assert fit["score"] == 67
    assert tl.match({}) == {"score": None, "requirements": []}


def test_only_the_cv_block_is_rewritten() -> None:
    source = SOURCE + 'settings:\n  bold_keywords: [\n    "Go",\n    "Kafka"\n  ]\n'
    out = tl.apply_answer(source, TAILORED)
    assert out.endswith('settings:\n  bold_keywords: [\n    "Go",\n    "Kafka"\n  ]\n')
    assert "design:\n  theme: classic  # keep this comment\n" in out
    commented = "cv:\n  name: A\n\n# about the design\ndesign:\n  theme: classic\n"
    assert tl.replace_cv_block(commented, "cv:\n  name: B\n") == (
        "cv:\n  name: B\n\n# about the design\ndesign:\n  theme: classic\n"
    )
    with pytest.raises(ValueError):
        tl.replace_cv_block("design: {}\n", "cv: {}\n")


def test_confirmed_skills_and_earlier_requirements_reach_the_model(fx: Fixture) -> None:
    answer = TAILORED | {"requirements": [{"requirement": "Kafka", "met": False}]}
    model = Model(json.dumps(answer))
    task = fx.task(confirmed=["Kafka"], requirements=["Kafka", "Go"])
    result = tl.TailorHandler(model, 0)(fx.conn, task)
    prompt = model.calls[0][0][1]["content"]
    assert "confirms they also have" in prompt and "- Kafka" in prompt
    assert "Use exactly these requirements" in prompt
    assert result["confirmed"] == ["Kafka"]
    assert result["match"]["requirements"] == [
        {"requirement": "Kafka", "met": True},
        {"requirement": "Go", "met": False},
    ]


SOURCE_ES = (
    SOURCE.replace("Backend engineer\n", "Ingeniero backend\n")
    .replace("experience:", "experiencia:")
    .replace("Cut latency with caching", "Reduje la latencia con caché")
    .replace("Ran the on-call rotation", "Llevé las guardias")
)

TAILORED_ES = {
    "headline": "Ingeniero backend sénior | Pagos, Go",
    "sections": [
        {
            "title": "experiencia",
            "entries": [
                {
                    "company": "Acme",
                    "position": "Senior engineer",
                    "start_date": "2021-01",
                    "end_date": "present",
                    "highlights": [
                        "Reduje la latencia de la API de pagos con caché",
                        "Llevé las guardias",
                    ],
                }
            ],
        },
        {"title": "summary", "entries": ["Ingeniero backend de pagos con 8 años."]},
    ],
}


class Translator(Model):
    """Tailors like Model and translates by a word list, as the provider would."""

    WORDS = {
        "Ingeniero backend sénior | Pagos, Go": "Senior backend engineer | Payments, Go",
        "experiencia": "experience",
        "Reduje la latencia de la API de pagos con caché": "Cut payment API latency with caching",
        "Ingeniero backend de pagos con 8 años.": "Payments backend engineer with 8 years.",
    }

    def __init__(self, *answers: str) -> None:
        super().__init__(*answers)
        self.translated: list[tuple[list[str], str, str]] = []

    def supports(self, locale: str) -> bool:
        return True

    def translate(self, texts, source, target, meter=None):
        self.translated.append((list(texts), source, target))
        if meter is not None:
            meter.tokens += 100
        return [self.WORDS.get(t, t) for t in texts]


def test_tailors_the_language_of_the_application(fx: Fixture) -> None:
    fx.conn.execute(
        "UPDATE cv_version_contents SET content = %s WHERE version_id = %s AND locale = 'es'",
        (SOURCE_ES, fx.version),
    )
    fx.conn.execute(
        "UPDATE job_descriptions SET locale = 'es', cv_version_id = %s WHERE id = %s",
        (fx.version, fx.jd),
    )
    model = Translator(json.dumps(TAILORED_ES))
    result = tl.TailorHandler(model, 0)(fx.conn, fx.task())
    # The Spanish content went to the model, in Spanish; English is the base to update.
    assert "Spanish" in model.calls[0][0][0]["content"]
    assert "Reduje la latencia con caché" in model.calls[0][0][1]["content"]
    assert result["locale"] == "es" and result["base_locale"] == "en"
    assert result["locales"] == ["fr"]
    assert "Reduje la latencia de la API de pagos" in result["yaml"]
    base = result["base_yaml"]
    assert base.startswith("# my CV\ncv:\n  name: Jane Doe\n")
    assert "headline: Senior backend engineer | Payments, Go" in base
    assert "Cut payment API latency with caching" in base and "experience:" in base
    assert "jane@example.com" in base and "theme: classic  # keep this comment" in base
    assert model.translated[0][1:] == ("es", "en")
    # Texts the tailoring left alone keep their base wording, without a round trip.
    assert "Llevé las guardias" not in model.translated[0][0]
    assert "Ran the on-call rotation" in base
    assert "Payments backend engineer with 8 years." in base
    assert result["valid"] and result["tokens"] == 600


def test_an_unfinished_translation_falls_back_to_the_base(fx: Fixture) -> None:
    fx.conn.execute(
        "UPDATE job_descriptions SET locale = 'de', cv_version_id = %s WHERE id = %s",
        (fx.version, fx.jd),
    )
    result = tl.TailorHandler(Model(json.dumps(TAILORED)), 0)(fx.conn, fx.task())
    assert result["locale"] == "en" and result["base_yaml"] is None


def test_tailors_to_an_instruction(fx: Fixture) -> None:
    # "Drop the hobbies": an instruction may remove a section, unlike a job offer.
    model = Model(json.dumps(TAILORED))
    task = fx.task(job_description_id=None, instruction="  Drop the hobbies  ", locale="en")
    result = tl.TailorHandler(model, 0)(fx.conn, task)
    messages, schema = model.calls[0]
    assert schema == tl.SCHEMA_INSTRUCTION and "requirements" not in schema["properties"]
    assert "Instruction:\nDrop the hobbies" in messages[1]["content"]
    assert "Job description" not in messages[1]["content"]
    assert "hobbies" not in result["yaml"] and "Chess" not in result["yaml"]
    assert result["job_description_id"] is None and result["instruction"] == "Drop the hobbies"
    assert result["match"] == {"score": None, "requirements": []}
    assert result["locale"] == "en" and result["base_yaml"] is None


def test_an_instruction_tailors_the_chosen_language(fx: Fixture) -> None:
    fx.conn.execute(
        "UPDATE cv_version_contents SET content = %s WHERE version_id = %s AND locale = 'es'",
        (SOURCE_ES, fx.version),
    )
    model = Translator(json.dumps(TAILORED_ES))
    task = fx.task(job_description_id=None, instruction="Más corto", locale="es")
    result = tl.TailorHandler(model, 0)(fx.conn, task)
    assert result["locale"] == "es" and result["base_locale"] == "en"
    assert "Reduje la latencia con caché" in model.calls[0][0][1]["content"]
    assert "Cut payment API latency with caching" in result["base_yaml"]
    # A language without a finished translation falls back to the base.
    task = fx.task(job_description_id=None, instruction="Shorter", locale="de")
    result = tl.TailorHandler(Model(json.dumps(TAILORED)), 0)(fx.conn, task)
    assert result["locale"] == "en"
