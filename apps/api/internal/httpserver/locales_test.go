package httpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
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
	if _, err := hs.pool.Exec(context.Background(), `UPDATE translation_memory SET origin = 'machine', provider = 'deepl' WHERE cv_id = $1`, cv.ID); err != nil {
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
