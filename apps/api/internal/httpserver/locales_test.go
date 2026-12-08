package httpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
)

// addLocale adds a secondary locale with a draft directly in the database (the locales
// endpoints arrive with the translate task).
func (hs *harness) addLocale(cvID, locale, content string) {
	hs.t.Helper()
	ctx := context.Background()
	if _, err := hs.pool.Exec(ctx, `INSERT INTO cv_locales (cv_id, locale) VALUES ($1, $2)`, cvID, locale); err != nil {
		hs.t.Fatal(err)
	}
	if _, err := hs.pool.Exec(ctx, `INSERT INTO cv_drafts (cv_id, locale, content) VALUES ($1, $2, $3)`, cvID, locale, content); err != nil {
		hs.t.Fatal(err)
	}
}

type memoryRow struct{ source, target, origin string }

func (hs *harness) memory(cvID, locale string) []memoryRow {
	hs.t.Helper()
	rows, err := hs.pool.Query(context.Background(),
		`SELECT source_text, target_text, origin FROM translation_memory WHERE cv_id = $1 AND locale = $2 ORDER BY source_text`, cvID, locale)
	if err != nil {
		hs.t.Fatal(err)
	}
	defer rows.Close()
	var out []memoryRow
	for rows.Next() {
		var m memoryRow
		if err := rows.Scan(&m.source, &m.target, &m.origin); err != nil {
			hs.t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// contents returns locale -> origin for one version.
func (hs *harness) contents(cvID string, number int) map[string]string {
	hs.t.Helper()
	rows, err := hs.pool.Query(context.Background(), `
		SELECT vc.locale, vc.origin FROM cv_version_contents vc
		JOIN cv_versions v ON v.id = vc.version_id
		WHERE v.cv_id = $1 AND v.number = $2`, cvID, number)
	if err != nil {
		hs.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var locale, origin string
		if err := rows.Scan(&locale, &origin); err != nil {
			hs.t.Fatal(err)
		}
		out[locale] = origin
	}
	return out
}

func TestSecondaryLocaleNeedsAPrimaryVersion(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	hs.addLocale(cv.ID, "es", "uno")

	rec := hs.api("POST", "/api/v1/cvs/"+cv.ID+"/versions", `{"locale":"es","message":"x","if_revision":1}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "NO_BASE_VERSION") {
		t.Fatalf("secondary save without a version: %d %s", rec.Code, rec.Body)
	}
}

func TestSecondaryLocaleVersions(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"locale":"en","message":"first","if_revision":1}`), http.StatusCreated)
	hs.addLocale(cv.ID, "es", "mismatch")
	hs.addLocale(cv.ID, "fr", "un")
	// v1 already holds a French translation, to be carried over.
	if _, err := hs.pool.Exec(context.Background(), `
		INSERT INTO cv_version_contents (version_id, locale, content, origin, translation_status)
		SELECT id, 'fr', 'un', 'machine', 'done' FROM cv_versions WHERE cv_id = $1 AND number = 1`, cv.ID); err != nil {
		t.Fatal(err)
	}

	// Structure changes are refused.
	rec := hs.api("POST", base+"/versions", `{"locale":"es","message":"x","if_revision":1}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "LOCALE_STRUCTURE_MISMATCH") ||
		!strings.Contains(rec.Body.String(), "cv.email") {
		t.Fatalf("mismatch: %d %s", rec.Code, rec.Body)
	}

	// A translated draft becomes v2: Spanish manual, English and French carried, memory updated.
	hs.api("PUT", base+"/drafts/es", `{"content":"uno","if_revision":1}`)
	created := decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"locale":"es","message":"es","if_revision":2}`), http.StatusCreated)
	if created.Number != 2 {
		t.Fatalf("number = %d", created.Number)
	}
	got := hs.contents(cv.ID, 2)
	if len(got) != 3 || got["es"] != "manual" || got["en"] != "carried" || got["fr"] != "carried" {
		t.Fatalf("v2 contents: %v", got)
	}
	if c := decode[struct{ Content string }](t, hs.api("GET", base+"/versions/2/content/en", ""), http.StatusOK); c.Content != "v1" {
		t.Fatalf("carried en = %q", c.Content)
	}
	if m := hs.memory(cv.ID, "es"); len(m) != 1 || m[0] != (memoryRow{"v1", "uno", "manual"}) {
		t.Fatalf("memory after save: %+v", m)
	}

	// A machine translation that is saved unchanged stays a machine translation.
	if _, err := hs.pool.Exec(context.Background(), `UPDATE translation_memory SET origin = 'machine', provider = 'openai' WHERE cv_id = $1`, cv.ID); err != nil {
		t.Fatal(err)
	}
	hs.api("PUT", base+"/drafts/es", `{"content":"uno#tweak","if_revision":2}`)
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"locale":"es","message":"same text","if_revision":3}`), http.StatusCreated)
	if m := hs.memory(cv.ID, "es"); len(m) != 1 || m[0].origin != "machine" {
		t.Fatalf("unchanged machine text: %+v", m)
	}
	// Editing it makes it manual.
	hs.api("PUT", base+"/drafts/es", `{"content":"una","if_revision":3}`)
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"locale":"es","message":"fix","if_revision":4}`), http.StatusCreated)
	if m := hs.memory(cv.ID, "es"); len(m) != 1 || m[0] != (memoryRow{"v1", "una", "manual"}) {
		t.Fatalf("edited machine text: %+v", m)
	}

	// The English draft is unaffected; a primary save still works and is checked alone.
	d := decode[draftFull](t, hs.api("GET", base+"/drafts/en", ""), http.StatusOK)
	if d.Content != "v1" || d.BaseVersion == nil || *d.BaseVersion != 1 {
		t.Fatalf("en draft: %+v", d)
	}
	hs.api("PUT", base+"/drafts/en", `{"content":"v2","if_revision":1}`)
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"locale":"en","message":"en","if_revision":2}`), http.StatusCreated)
}

type addLocaleBody struct {
	CV    cvBody `json:"cv"`
	Tasks []struct {
		ID     string `json:"id"`
		Locale string `json:"locale"`
	} `json:"tasks"`
}

// translateTasks returns locale -> status of the CV's translate tasks.
func (hs *harness) translateTasks(cvID string) map[string]string {
	hs.t.Helper()
	rows, err := hs.pool.Query(context.Background(),
		`SELECT payload->>'target_locale', status FROM tasks WHERE kind = 'translate' AND payload->>'cv_id' = $1`, cvID)
	if err != nil {
		hs.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var locale, status string
		if err := rows.Scan(&locale, &status); err != nil {
			hs.t.Fatal(err)
		}
		out[locale] = status
	}
	return out
}

func (hs *harness) contentStatus(cvID string, number int, locale string) string {
	hs.t.Helper()
	var status string
	err := hs.pool.QueryRow(context.Background(), `
		SELECT vc.translation_status FROM cv_version_contents vc JOIN cv_versions v ON v.id = vc.version_id
		WHERE v.cv_id = $1 AND v.number = $2 AND vc.locale = $3`, cvID, number, locale).Scan(&status)
	if err != nil {
		return "missing"
	}
	return status
}

func TestAddLocaleBeforeAndAfterTheFirstVersion(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID

	// No version yet: the draft is a copy of the primary draft and nothing is queued.
	added := decode[addLocaleBody](t, hs.api("POST", base+"/locales", `{"locale":"es"}`), http.StatusCreated)
	if len(added.Tasks) != 0 || strings.Join(added.CV.Locales, ",") != "en,es" {
		t.Fatalf("added before v1: %+v", added)
	}
	if d := decode[draftFull](t, hs.api("GET", base+"/drafts/es", ""), http.StatusOK); d.Content != "v1" || d.BaseVersion != nil {
		t.Fatalf("es draft: %+v", d)
	}
	for body, code := range map[string]string{
		`{"locale":"es"}`:      "LOCALE_EXISTS",
		`{"locale":"en"}`:      "LOCALE_EXISTS",
		`{"locale":"Spanish"}`: "LOCALE_INVALID",
	} {
		if rec := hs.api("POST", base+"/locales", body); !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// A primary save queues one translation per secondary locale, in the same transaction.
	saved := decode[struct {
		Number int
		Tasks  []struct{ Locale string }
	}](t, hs.api("POST", base+"/versions", `{"locale":"en","message":"v1","if_revision":1}`), http.StatusCreated)
	if len(saved.Tasks) != 1 || saved.Tasks[0].Locale != "es" || hs.contentStatus(cv.ID, 1, "es") != "pending" {
		t.Fatalf("v1 tasks: %+v, es %s", saved.Tasks, hs.contentStatus(cv.ID, 1, "es"))
	}
	if rec := hs.api("GET", base+"/versions/1/content/es", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "CONTENT_PENDING") {
		t.Fatalf("pending content: %d %s", rec.Code, rec.Body)
	}

	// With a version, a new locale is translated from it right away.
	added = decode[addLocaleBody](t, hs.api("POST", base+"/locales", `{"locale":"fr"}`), http.StatusCreated)
	if len(added.Tasks) != 1 || added.Tasks[0].Locale != "fr" || hs.contentStatus(cv.ID, 1, "fr") != "pending" {
		t.Fatalf("fr after v1: %+v", added)
	}
	if got := hs.translateTasks(cv.ID); len(got) != 2 || got["es"] != "queued" || got["fr"] != "queued" {
		t.Fatalf("tasks: %v", got)
	}

	// Removing: never the primary; the draft goes, saved content stays.
	if rec := hs.api("DELETE", base+"/locales/en", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("delete primary = %d", rec.Code)
	}
	if rec := hs.api("DELETE", base+"/locales/fr", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete fr = %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("DELETE", base+"/locales/fr", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete fr again = %d", rec.Code)
	}
	if rec := hs.api("GET", base+"/drafts/fr", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("fr draft after delete = %d", rec.Code)
	}
	if hs.contentStatus(cv.ID, 1, "fr") != "pending" {
		t.Fatalf("fr content was dropped from v1")
	}
}

func TestRetryAndReviewTranslations(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	hs.api("POST", base+"/locales", `{"locale":"es"}`)
	hs.api("POST", base+"/versions", `{"locale":"en","message":"v1","if_revision":1}`)
	ctx := context.Background()

	if rec := hs.api("POST", base+"/versions/1/translations/es/retry", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "TRANSLATION_NOT_FAILED") {
		t.Fatalf("retry pending: %d %s", rec.Code, rec.Body)
	}
	if _, err := hs.pool.Exec(ctx, `UPDATE cv_version_contents SET translation_status = 'failed' WHERE locale = 'es'`); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api("POST", base+"/versions/1/translations/es/retry", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("retry failed: %d %s", rec.Code, rec.Body)
	}
	if hs.contentStatus(cv.ID, 1, "es") != "pending" {
		t.Fatalf("retry did not reset the content")
	}

	// The quota counts characters of finished translate tasks this month (limit 1000 here).
	if _, err := hs.pool.Exec(ctx, `UPDATE tasks SET status = 'done', result = '{"chars": 1000}' WHERE kind = 'translate'`); err != nil {
		t.Fatal(err)
	}
	if _, err := hs.pool.Exec(ctx, `UPDATE cv_version_contents SET translation_status = 'failed' WHERE locale = 'es'`); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api("POST", base+"/versions/1/translations/es/retry", ""); rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "TRANSLATION_QUOTA_EXCEEDED") {
		t.Fatalf("retry over quota: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("POST", base+"/locales", `{"locale":"fr"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("add locale over quota: %d %s", rec.Code, rec.Body)
	}

	// Review drops paths from needs_review.
	if _, err := hs.pool.Exec(ctx, `UPDATE cv_version_contents SET needs_review = '["a","b","c"]' WHERE locale = 'es'`); err != nil {
		t.Fatal(err)
	}
	left := decode[struct {
		NeedsReview []string `json:"needs_review"`
	}](t, hs.api("POST", base+"/versions/1/translations/es/review", `{"paths":["a","c","zz"]}`), http.StatusOK)
	if strings.Join(left.NeedsReview, ",") != "b" {
		t.Fatalf("needs_review left: %v", left.NeedsReview)
	}
	if rec := hs.api("POST", base+"/versions/9/translations/es/review", `{"paths":[]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("review missing version = %d", rec.Code)
	}
}

func TestTranslationDisabled(t *testing.T) {
	prev := newTranslation
	newTranslation = func() cvs.Translation { return cvs.Translation{} }
	t.Cleanup(func() { newTranslation = prev })
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	hs.api("POST", base+"/versions", `{"locale":"en","message":"v1","if_revision":1}`)

	added := decode[addLocaleBody](t, hs.api("POST", base+"/locales", `{"locale":"es"}`), http.StatusCreated)
	hs.api("PUT", base+"/drafts/en", `{"content":"v2","if_revision":1}`)
	saved := decode[struct{ Tasks []any }](t, hs.api("POST", base+"/versions", `{"locale":"en","message":"v2","if_revision":2}`), http.StatusCreated)

	if len(added.Tasks) != 0 || len(saved.Tasks) != 0 || len(hs.translateTasks(cv.ID)) != 0 || hs.contentStatus(cv.ID, 2, "es") != "missing" {
		t.Fatalf("disabled translation queued work: %+v %+v", added.Tasks, saved.Tasks)
	}
	if rec := hs.api("POST", base+"/versions/1/translations/es/retry", ""); !strings.Contains(rec.Body.String(), "TRANSLATION_DISABLED") {
		t.Fatalf("retry while disabled: %d %s", rec.Code, rec.Body)
	}
	inst := decode[struct {
		Translation struct{ Enabled bool }
	}](t, hs.do("GET", "/api/v1/instance", nil), http.StatusOK)
	if inst.Translation.Enabled {
		t.Fatal("instance reports translation enabled")
	}
}
