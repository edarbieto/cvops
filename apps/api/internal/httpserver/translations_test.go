package httpserver

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
)

type translationBody struct {
	Locale            string  `json:"locale"`
	Origin            string  `json:"origin"`
	TranslationStatus string  `json:"translation_status"`
	Revision          int64   `json:"revision"`
	Provider          *string `json:"provider"`
	Content           *string `json:"content"`
}

type createdTranslation struct {
	Translation translationBody `json:"translation"`
	Task        *struct {
		ID     string `json:"id"`
		Locale string `json:"locale"`
	} `json:"task"`
}

// finishTranslation plays the worker: the pending translation gets content.
func (hs *harness) finishTranslation(cvID string, number int, locale, content string) {
	hs.t.Helper()
	tag, err := hs.pool.Exec(context.Background(), `
		UPDATE cv_version_contents vc
		SET content = $4, content_sha256 = sha256(convert_to($4, 'UTF8')), translation_status = 'done',
		    provider = 'openai', revision = vc.revision + 1
		FROM cv_versions v
		WHERE v.id = vc.version_id AND v.cv_id = $1 AND v.number = $2 AND vc.locale = $3`,
		cvID, number, locale, content)
	if err != nil || tag.RowsAffected() != 1 {
		hs.t.Fatalf("finish translation: %v %d", err, tag.RowsAffected())
	}
}

func (hs *harness) translateTasks(cvID string) []string {
	hs.t.Helper()
	rows, err := hs.pool.Query(context.Background(), `
		SELECT payload->>'target_locale' FROM tasks
		WHERE kind = 'translate' AND payload->>'cv_id' = $1 ORDER BY created_at`, cvID)
	if err != nil {
		hs.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			hs.t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

func TestSavingAVersionTranslatesNothing(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)

	v := decode[struct {
		Locales []translationBody `json:"locales"`
	}](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/versions/1", ""), http.StatusOK)
	if len(v.Locales) != 1 || v.Locales[0].Locale != "en" || v.Locales[0].Origin != "base" {
		t.Fatalf("version locales: %+v", v.Locales)
	}
	if tasks := hs.translateTasks(cvID); len(tasks) != 0 {
		t.Fatalf("a version save queued translations: %v", tasks)
	}
}

func TestMachineTranslationLifecycle(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2)
	base := "/api/v1/cvs/" + cvID + "/versions/1"

	created := decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"es","method":"machine"}`), http.StatusAccepted)
	if created.Task == nil || created.Task.Locale != "es" || created.Translation.TranslationStatus != "pending" ||
		created.Translation.Origin != "machine" || created.Translation.Content != nil {
		t.Fatalf("created: %+v", created)
	}
	if tasks := hs.translateTasks(cvID); strings.Join(tasks, ",") != "es" {
		t.Fatalf("tasks: %v", tasks)
	}
	// Not ready yet: no content, no edits, no second request.
	if rec := hs.api("GET", base+"/content/es", ""); !strings.Contains(rec.Body.String(), "CONTENT_PENDING") {
		t.Fatalf("pending content: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("PUT", base+"/translations/es", `{"content":"x","if_revision":1}`); !strings.Contains(rec.Body.String(), "TRANSLATION_PENDING") {
		t.Fatalf("edit while pending: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("POST", base+"/translations", `{"locale":"es","method":"machine","replace":true}`); !strings.Contains(rec.Body.String(), "TRANSLATION_PENDING") {
		t.Fatalf("translate while pending: %d %s", rec.Code, rec.Body)
	}

	hs.finishTranslation(cvID, 1, "es", "hola")
	got := decode[translationBody](t, hs.api("GET", base+"/content/es", ""), http.StatusOK)
	if got.Content == nil || *got.Content != "hola" || got.TranslationStatus != "done" || got.Revision != 2 {
		t.Fatalf("finished: %+v", got)
	}
	cv := decode[cvBody](t, hs.api("GET", "/api/v1/cvs/"+cvID, ""), http.StatusOK)
	if strings.Join(cv.Locales, ",") != "en,es" {
		t.Fatalf("cv locales: %v", cv.Locales)
	}

	// Edits: free text, explicit save, optimistic concurrency, must stay a valid CV.
	saved := decode[translationBody](t, hs.api("PUT", base+"/translations/es", `{"content":"hola editado","if_revision":2}`), http.StatusOK)
	if *saved.Content != "hola editado" || saved.Revision != 3 || saved.Origin != "machine" {
		t.Fatalf("saved: %+v", saved)
	}
	if rec := hs.api("PUT", base+"/translations/es", `{"content":"other","if_revision":2}`); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "TRANSLATION_CONFLICT") || !strings.Contains(rec.Body.String(), `"revision":3`) {
		t.Fatalf("stale edit: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("PUT", base+"/translations/es", `{"content":"bad","if_revision":3}`); !strings.Contains(rec.Body.String(), "CV_INVALID") {
		t.Fatalf("invalid edit: %d %s", rec.Code, rec.Body)
	}

	// Translating again needs replace and starts over.
	if rec := hs.api("POST", base+"/translations", `{"locale":"es","method":"machine"}`); !strings.Contains(rec.Body.String(), "TRANSLATION_EXISTS") {
		t.Fatalf("translate existing: %d %s", rec.Code, rec.Body)
	}
	again := decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"es","method":"machine","replace":true}`), http.StatusAccepted)
	if again.Translation.TranslationStatus != "pending" || again.Translation.Content != nil || len(hs.translateTasks(cvID)) != 2 {
		t.Fatalf("again: %+v", again)
	}
	// Version 2 is untouched.
	if rec := hs.api("GET", "/api/v1/cvs/"+cvID+"/versions/2/content/es", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("other version: %d", rec.Code)
	}
}

func TestManualTranslationStartsAsACopy(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	base := "/api/v1/cvs/" + cvID + "/versions/1"

	created := decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"de","method":"copy"}`), http.StatusCreated)
	tr := created.Translation
	if created.Task != nil || tr.Origin != "manual" || tr.TranslationStatus != "none" || tr.Content == nil || *tr.Content != "v1" {
		t.Fatalf("copy: %+v", created)
	}
	saved := decode[translationBody](t, hs.api("PUT", base+"/translations/de",
		`{"content":"v1 auf Deutsch","if_revision":`+strconv.FormatInt(tr.Revision, 10)+`}`), http.StatusOK)
	if *saved.Content != "v1 auf Deutsch" {
		t.Fatalf("saved: %+v", saved)
	}
	// Starting over as a copy replaces the edits.
	reset := decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"de","method":"copy","replace":true}`), http.StatusCreated)
	if *reset.Translation.Content != "v1" || reset.Translation.Revision <= saved.Revision {
		t.Fatalf("reset: %+v", reset.Translation)
	}
	if len(hs.translateTasks(cvID)) != 0 {
		t.Fatal("a copy queued a task")
	}
}

func TestTranslationRequestErrors(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	base := "/api/v1/cvs/" + cvID + "/versions/1"

	for _, c := range []struct {
		path, body string
		code       int
		error      string
	}{
		{base + "/translations", `{"locale":"es","method":"magic"}`, http.StatusBadRequest, "REQUEST_INVALID"},
		{base + "/translations", `{"locale":"ja","method":"copy"}`, http.StatusUnprocessableEntity, "LOCALE_UNSUPPORTED"},
		{base + "/translations", `{"locale":"en","method":"copy"}`, http.StatusUnprocessableEntity, "LOCALE_INVALID"},
		{"/api/v1/cvs/" + cvID + "/versions/9/translations", `{"locale":"es","method":"copy"}`, http.StatusNotFound, "VERSION_NOT_FOUND"},
		{"/api/v1/cvs/00000000-0000-0000-0000-000000000000/versions/1/translations", `{"locale":"es","method":"copy"}`, http.StatusNotFound, "CV_NOT_FOUND"},
	} {
		if rec := hs.api("POST", c.path, c.body); rec.Code != c.code || !strings.Contains(rec.Body.String(), c.error) {
			t.Errorf("%s %s: %d %s", c.path, c.body, rec.Code, rec.Body)
		}
	}
	for _, c := range []struct {
		method, path, body string
		code               int
		error              string
	}{
		{"PUT", base + "/translations/en", `{"content":"x","if_revision":1}`, http.StatusUnprocessableEntity, "LOCALE_INVALID"},
		{"PUT", base + "/translations/fr", `{"content":"x","if_revision":1}`, http.StatusNotFound, "TRANSLATION_NOT_FOUND"},
		{"PUT", base + "/translations/fr", `{"content":"x"}`, http.StatusBadRequest, "REQUEST_INVALID"},
		{"DELETE", base + "/translations/en", "", http.StatusUnprocessableEntity, "LOCALE_INVALID"},
		{"DELETE", base + "/translations/fr", "", http.StatusNotFound, "TRANSLATION_NOT_FOUND"},
	} {
		if rec := hs.api(c.method, c.path, c.body); rec.Code != c.code || !strings.Contains(rec.Body.String(), c.error) {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}

	// Another user's CV behaves as missing.
	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")
	if rec := hs.api("POST", base+"/translations", `{"locale":"es","method":"copy"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("other user: %d", rec.Code)
	}
}

func TestDeleteTranslation(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	base := "/api/v1/cvs/" + cvID + "/versions/1"
	decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"fr","method":"copy"}`), http.StatusCreated)
	decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"it","method":"copy"}`), http.StatusCreated)

	// A share link pinned to the French translation keeps it.
	hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"fr","version":1}`)
	if rec := hs.api("DELETE", base+"/translations/fr", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "TRANSLATION_IN_USE") {
		t.Fatalf("delete in use: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("DELETE", base+"/translations/it", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("GET", base+"/content/it", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted content: %d", rec.Code)
	}
}

// A translation sent with a job application can be polished (the application shows the
// new text), never deleted.
func TestTranslationSentWithAnApplicationCanChangeNotGo(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	base := "/api/v1/cvs/" + cvID + "/versions/1"
	tr := decode[createdTranslation](t, hs.api("POST", base+"/translations", `{"locale":"es","method":"copy"}`), http.StatusCreated).Translation
	decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions",
		`{"cv_id":"`+cvID+`","company":"Acme","title":"Dev","status":"applied","version":1,"locale":"es"}`), http.StatusCreated)

	rev := strconv.FormatInt(tr.Revision, 10)
	if rec := hs.api("PUT", base+"/translations/es", `{"content":"changed","if_revision":`+rev+`}`); rec.Code != http.StatusOK {
		t.Fatalf("edit sent translation: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("DELETE", base+"/translations/es", ""); !strings.Contains(rec.Body.String(), "TRANSLATION_IN_USE") {
		t.Fatalf("delete sent translation: %d %s", rec.Code, rec.Body)
	}
}

func TestAIQuota(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	if _, err := hs.pool.Exec(context.Background(), `
		INSERT INTO tasks (id, user_id, kind, payload, status, result)
		SELECT gen_random_uuid(), user_id, 'translate', '{}'::jsonb, 'done', r::jsonb
		FROM cvs, unnest(ARRAY['{"chars": 99, "tokens": 600}', '{"tokens": 400}']) AS r WHERE id = $1`, cvID); err != nil {
		t.Fatal(err)
	}
	rec := hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/1/translations", `{"locale":"es","method":"machine"}`)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "AI_QUOTA_EXCEEDED") {
		t.Fatalf("over quota: %d %s", rec.Code, rec.Body)
	}
	// Writing a translation by hand costs nothing.
	decode[createdTranslation](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/1/translations", `{"locale":"es","method":"copy"}`), http.StatusCreated)
}

func TestTranslationDisabled(t *testing.T) {
	prev := newTranslation
	newTranslation = func() cvs.Translation { return cvs.Translation{} }
	t.Cleanup(func() { newTranslation = prev })
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)

	rec := hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/1/translations", `{"locale":"es","method":"machine"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "TRANSLATION_DISABLED") {
		t.Fatalf("disabled: %d %s", rec.Code, rec.Body)
	}
	decode[createdTranslation](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/versions/1/translations", `{"locale":"es","method":"copy"}`), http.StatusCreated)
}
