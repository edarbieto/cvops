package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
)

// tailorJob creates a CV with two versions (version 2 translated to Spanish) and a job
// application linked to version 2.
func (hs *harness) tailorJob(description string) (cvID, jdID string) {
	hs.t.Helper()
	cvID = hs.cvWithVersions(2)
	decode[map[string]any](hs.t, hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/2/translations", `{"locale":"es","method":"machine"}`), http.StatusAccepted)
	hs.finishTranslation(cvID, 2, "es", "v2 es")
	jd := decode[jobBody](hs.t, hs.api("POST", "/api/v1/job-descriptions", `{"cv_id":"`+cvID+`","version":2,"locale":"es",
		"company":"Globex","title":"Payments engineer","description":`+strconv.Quote(description)+`}`), http.StatusCreated)
	return cvID, jd.ID
}

// finishTailor marks the user's tailor task done with this result.
func (hs *harness) finishTailor(taskID string, result map[string]any) {
	hs.t.Helper()
	body, _ := json.Marshal(result)
	if _, err := hs.pool.Exec(context.Background(),
		`UPDATE tasks SET status = 'done', result = $2 WHERE id = $1`, taskID, body); err != nil {
		hs.t.Fatal(err)
	}
}

const offer = "Payments engineer. We build card processing in Go and Kafka on Kubernetes; you will own reconciliation."

type taskCreated struct {
	TaskID string `json:"task_id"`
}

func TestTailorAndApply(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID, jdID := hs.tailorJob(offer)

	created := decode[taskCreated](t, hs.api("POST", "/api/v1/job-descriptions/"+jdID+"/tailor",
		`{"confirmed":[" Kafka ",""],"requirements":["Go","Kafka"]}`), http.StatusAccepted)
	var payload struct {
		CvID         string   `json:"cv_id"`
		JobID        string   `json:"job_description_id"`
		VersionID    string   `json:"version_id"`
		Confirmed    []string `json:"confirmed"`
		Requirements []string `json:"requirements"`
	}
	_ = hs.pool.QueryRow(context.Background(), `SELECT payload FROM tasks WHERE id = $1 AND kind = 'tailor'`, created.TaskID).Scan(&payload)
	if payload.CvID != cvID || payload.JobID != jdID || payload.VersionID == "" ||
		strings.Join(payload.Confirmed, ",") != "Kafka" || strings.Join(payload.Requirements, ",") != "Go,Kafka" {
		t.Fatalf("payload: %+v", payload)
	}
	if rec := hs.api("POST", "/api/v1/job-descriptions/"+jdID+"/tailor", ""); rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "TAILOR_IN_PROGRESS") {
		t.Fatalf("second tailoring: %d %s", rec.Code, rec.Body)
	}
	apply := "/api/v1/cvs/" + cvID + "/tailorings/" + created.TaskID + "/apply"
	draft := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	rev := strconv.FormatInt(draft.Revision, 10)
	if rec := hs.api("POST", apply, `{"if_revision":`+rev+`}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "TAILORING_UNAVAILABLE") {
		t.Fatalf("not done yet: %d %s", rec.Code, rec.Body)
	}
	hs.finishTailor(created.TaskID, map[string]any{"tokens": 10, "yaml": "v2 tailored", "valid": true})

	// Bad requests change nothing.
	for body, code := range map[string]string{
		`{"if_revision":999}`:                            "DRAFT_CONFLICT",
		`{"if_revision":` + rev + `,"translate":["xx"]}`: "LOCALE_UNSUPPORTED",
		`{"if_revision":` + rev + `,"translate":["en"]}`: "LOCALE_INVALID",
		`{}`: "REQUEST_INVALID",
	} {
		if rec := hs.api("POST", apply, body); !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	other := hs.cvWithVersions(1)
	if rec := hs.api("POST", "/api/v1/cvs/"+other+"/tailorings/"+created.TaskID+"/apply", `{"if_revision":1}`); rec.Code != http.StatusNotFound {
		t.Fatalf("other cv: %d %s", rec.Code, rec.Body)
	}

	res := decode[struct {
		Number       int `json:"number"`
		Translations []struct {
			ID     string `json:"id"`
			Locale string `json:"locale"`
		} `json:"translations"`
		JobDescription struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
			Locale  string `json:"locale"`
		} `json:"job_description"`
	}](t, hs.api("POST", apply, `{"if_revision":`+rev+`,"message":"For Globex","translate":["es","es"]}`), http.StatusCreated)
	if res.Number != 3 || len(res.Translations) != 1 || res.Translations[0].Locale != "es" {
		t.Fatalf("apply: %+v", res)
	}
	// The application now points at the new version, in Spanish as before (translating).
	if jd := res.JobDescription; jd.ID != jdID || jd.Version != 3 || jd.Locale != "es" {
		t.Fatalf("linked: %+v", jd)
	}
	if got := decode[jobBody](t, hs.api("GET", "/api/v1/job-descriptions/"+jdID, ""), http.StatusOK); *got.Version != 3 || *got.Locale != "es" {
		t.Fatalf("application: %+v", got)
	}
	v3 := decode[struct {
		Message string `json:"message"`
		Locales []struct {
			Locale            string `json:"locale"`
			TranslationStatus string `json:"translation_status"`
		} `json:"locales"`
	}](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/versions/3", ""), http.StatusOK)
	if v3.Message != "For Globex" || len(v3.Locales) != 2 || v3.Locales[1].TranslationStatus != "pending" {
		t.Fatalf("version 3: %+v", v3)
	}
	draft = decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	if draft.Content != "v2 tailored" || draft.Dirty {
		t.Fatalf("draft: %+v", draft)
	}
	// Applying again: nothing new to save.
	rev = strconv.FormatInt(draft.Revision, 10)
	if rec := hs.api("POST", apply, `{"if_revision":`+rev+`}`); !strings.Contains(rec.Body.String(), "VERSION_NOTHING_TO_SAVE") {
		t.Fatalf("again: %d %s", rec.Code, rec.Body)
	}
}

func TestApplyTailoringGuards(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID, jdID := hs.tailorJob(offer)
	task := decode[taskCreated](t, hs.api("POST", "/api/v1/job-descriptions/"+jdID+"/tailor", ""), http.StatusAccepted)
	apply := "/api/v1/cvs/" + cvID + "/tailorings/" + task.TaskID + "/apply"

	// An invalid result cannot be applied.
	hs.finishTailor(task.TaskID, map[string]any{"tokens": 10, "yaml": "bad", "valid": false})
	draft := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	rev := strconv.FormatInt(draft.Revision, 10)
	if rec := hs.api("POST", apply, `{"if_revision":`+rev+`}`); !strings.Contains(rec.Body.String(), "TAILORING_UNAVAILABLE") {
		t.Fatalf("invalid: %d %s", rec.Code, rec.Body)
	}
	// Unsaved changes in the draft are overwritten only when the user says so.
	hs.finishTailor(task.TaskID, map[string]any{"tokens": 10, "yaml": "v2 tailored", "valid": true})
	draft = decode[draftBody](t, hs.api("PUT", "/api/v1/cvs/"+cvID+"/draft", `{"content":"work in progress","if_revision":`+rev+`}`), http.StatusOK)
	rev = strconv.FormatInt(draft.Revision, 10)
	if rec := hs.api("POST", apply, `{"if_revision":`+rev+`}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "DRAFT_DIRTY") {
		t.Fatalf("dirty: %d %s", rec.Code, rec.Body)
	}
	decode[map[string]any](t, hs.api("POST", apply, `{"if_revision":`+rev+`,"overwrite_draft":true}`), http.StatusCreated)
	draft = decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	if draft.Content != "v2 tailored" {
		t.Fatalf("overwritten draft: %q", draft.Content)
	}
}

func TestTailorRequestRejects(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID, _ := hs.tailorJob("Go, please.") // too short to tailor to
	jobs := decode[struct {
		Items []jobBody `json:"items"`
	}](t, hs.api("GET", "/api/v1/job-descriptions", ""), http.StatusOK)
	empty := jobs.Items[0].ID
	if rec := hs.api("POST", "/api/v1/job-descriptions/"+empty+"/tailor", ""); !strings.Contains(rec.Body.String(), "DESCRIPTION_REQUIRED") {
		t.Fatalf("no description: %d %s", rec.Code, rec.Body)
	}
	unlinked := decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions", `{"cv_id":"`+cvID+`","company":"A","title":"B","description":"`+offer+`"}`), http.StatusCreated)
	if rec := hs.api("POST", "/api/v1/job-descriptions/"+unlinked.ID+"/tailor", ""); !strings.Contains(rec.Body.String(), "VERSION_REQUIRED") {
		t.Fatalf("no version: %d %s", rec.Code, rec.Body)
	}
	tooMany := `{"confirmed":[` + strings.Repeat(`"x",`, 20) + `"x"]}`
	if rec := hs.api("POST", "/api/v1/job-descriptions/"+unlinked.ID+"/tailor", tooMany); !strings.Contains(rec.Body.String(), "LIST_INVALID") {
		t.Fatalf("too many: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("POST", "/api/v1/job-descriptions/nope/tailor", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d", rec.Code)
	}
}

func TestTailorDisabled(t *testing.T) {
	prev := newTranslation
	newTranslation = func() cvs.Translation { return cvs.Translation{} }
	t.Cleanup(func() { newTranslation = prev })
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	if rec := hs.api("POST", "/api/v1/job-descriptions/00000000-0000-0000-0000-000000000000/tailor", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "AI_DISABLED") {
		t.Fatalf("disabled: %d %s", rec.Code, rec.Body)
	}
}

func TestApplyWithoutTranslatingLinksTheBase(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID, jdID := hs.tailorJob(offer) // linked to version 2 in Spanish
	task := decode[taskCreated](t, hs.api("POST", "/api/v1/job-descriptions/"+jdID+"/tailor", ""), http.StatusAccepted)
	hs.finishTailor(task.TaskID, map[string]any{"tokens": 10, "yaml": "v2 tailored", "valid": true})
	draft := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	decode[map[string]any](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/tailorings/"+task.TaskID+"/apply",
		`{"if_revision":`+strconv.FormatInt(draft.Revision, 10)+`}`), http.StatusCreated)
	got := decode[jobBody](t, hs.api("GET", "/api/v1/job-descriptions/"+jdID, ""), http.StatusOK)
	if *got.Version != 3 || *got.Locale != "en" {
		t.Fatalf("application: version %d %s", *got.Version, *got.Locale)
	}
}

func TestApplyATailoredTranslation(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID, jdID := hs.tailorJob(offer) // linked to version 2 in Spanish
	decode[map[string]any](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/2/translations", `{"locale":"fr","method":"machine"}`), http.StatusAccepted)
	hs.finishTranslation(cvID, 2, "fr", "v2 fr")
	task := decode[taskCreated](t, hs.api("POST", "/api/v1/job-descriptions/"+jdID+"/tailor", ""), http.StatusAccepted)
	hs.finishTailor(task.TaskID, map[string]any{
		"tokens": 10, "yaml": "v2 es tailored", "valid": true,
		"locale": "es", "base_locale": "en", "base_yaml": "v2 en from es",
	})
	apply := "/api/v1/cvs/" + cvID + "/tailorings/" + task.TaskID + "/apply"
	draft := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	rev := strconv.FormatInt(draft.Revision, 10)
	// The tailored language is saved as it is, never translated again.
	if rec := hs.api("POST", apply, `{"if_revision":`+rev+`,"translate":["es"]}`); !strings.Contains(rec.Body.String(), "LOCALE_INVALID") {
		t.Fatalf("translate es: %d %s", rec.Code, rec.Body)
	}
	res := decode[struct {
		Number       int `json:"number"`
		Translations []struct {
			Locale string `json:"locale"`
		} `json:"translations"`
	}](t, hs.api("POST", apply, `{"if_revision":`+rev+`,"translate":["fr"],
		"yaml":"v2 es tailored, formatted","base_yaml":"v2 en from es, formatted"}`), http.StatusCreated)
	if res.Number != 3 || len(res.Translations) != 1 || res.Translations[0].Locale != "fr" {
		t.Fatalf("apply: %+v", res)
	}
	var base, es, esStatus string
	_ = hs.pool.QueryRow(context.Background(), `
		SELECT b.content, s.content, s.translation_status
		FROM cv_versions v
		JOIN cv_version_contents b ON b.version_id = v.id AND b.locale = 'en'
		JOIN cv_version_contents s ON s.version_id = v.id AND s.locale = 'es'
		WHERE v.cv_id = $1 AND v.number = 3`, cvID).Scan(&base, &es, &esStatus)
	// The client's canonical layout of the result is what gets saved.
	if base != "v2 en from es, formatted" || es != "v2 es tailored, formatted" || esStatus != "done" {
		t.Fatalf("version 3: base %q, es %q %s", base, es, esStatus)
	}
	got := decode[jobBody](t, hs.api("GET", "/api/v1/job-descriptions/"+jdID, ""), http.StatusOK)
	if *got.Version != 3 || *got.Locale != "es" {
		t.Fatalf("application: version %d %s", *got.Version, *got.Locale)
	}
}

func TestTailorToAnInstruction(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2)
	tailor := "/api/v1/cvs/" + cvID + "/versions/2/tailor"
	if rec := hs.api("POST", tailor, `{"instruction":" a "}`); !strings.Contains(rec.Body.String(), "INSTRUCTION_INVALID") {
		t.Fatalf("short: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("POST", tailor, `{"instruction":"Make it shorter","locale":"xx"}`); !strings.Contains(rec.Body.String(), "LOCALE_UNSUPPORTED") {
		t.Fatalf("locale: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/9/tailor", `{"instruction":"Make it shorter"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("no version: %d %s", rec.Code, rec.Body)
	}
	created := decode[taskCreated](t, hs.api("POST", tailor, `{"instruction":"  Make it shorter ","locale":"es"}`), http.StatusAccepted)
	var payload map[string]any
	_ = hs.pool.QueryRow(context.Background(), `SELECT payload FROM tasks WHERE id = $1 AND kind = 'tailor'`, created.TaskID).Scan(&payload)
	if payload["instruction"] != "Make it shorter" || payload["locale"] != "es" || payload["version_id"] == nil {
		t.Fatalf("payload: %v", payload)
	}
	if _, ok := payload["job_description_id"]; ok {
		t.Fatalf("an instruction has no job application: %v", payload)
	}
	// One tailoring at a time, whatever it tailors to.
	if rec := hs.api("POST", tailor, `{"instruction":"Make it shorter"}`); !strings.Contains(rec.Body.String(), "TAILOR_IN_PROGRESS") {
		t.Fatalf("in progress: %d %s", rec.Code, rec.Body)
	}
	// Saved like any tailoring, with no application to link.
	hs.finishTailor(created.TaskID, map[string]any{"tokens": 10, "yaml": "v2 shorter", "valid": true, "locale": "en", "base_locale": "en"})
	draft := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
	res := decode[map[string]any](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/tailorings/"+created.TaskID+"/apply",
		`{"if_revision":`+strconv.FormatInt(draft.Revision, 10)+`}`), http.StatusCreated)
	if res["number"] != float64(3) || res["job_description"] != nil {
		t.Fatalf("apply: %v", res)
	}
}
