package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
)

type overwriteLocale struct {
	Locale   string `json:"locale"`
	Origin   string `json:"origin"`
	Outdated bool   `json:"outdated"`
}

type overwriteVersionBody struct {
	Number    int               `json:"number"`
	Message   string            `json:"message"`
	CreatedAt string            `json:"created_at"`
	UpdatedAt string            `json:"updated_at"`
	Locales   []overwriteLocale `json:"locales"`
}

func (hs *harness) draft(cvID string) draftFull {
	hs.t.Helper()
	return decode[draftFull](hs.t, hs.api("GET", "/api/v1/cvs/"+cvID+"/draft", ""), http.StatusOK)
}

func (hs *harness) editDraft(cvID, content string) draftFull {
	hs.t.Helper()
	d := hs.draft(cvID)
	body, _ := json.Marshal(map[string]any{"content": content, "if_revision": d.Revision})
	return decode[draftFull](hs.t, hs.api("PUT", "/api/v1/cvs/"+cvID+"/draft", string(body)), http.StatusOK)
}

func overwriteBody(message string, revision int64) string {
	return `{"message":"` + message + `","if_revision":` + strconv.FormatInt(revision, 10) + `}`
}

// Polishing a CV already sent: restore v1, edit it and save it over v1. The job
// application and the share link keep pointing at v1 and see the new text; its translation
// is kept and marked outdated until it is saved again.
func TestOverwriteVersion(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2) // v1 "v1", v2 "v2"
	base := "/api/v1/cvs/" + cvID
	es := decode[createdTranslation](t, hs.api("POST", base+"/versions/1/translations", `{"locale":"es","method":"copy"}`), http.StatusCreated).Translation
	job := decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions",
		`{"cv_id":"`+cvID+`","company":"Acme","title":"Dev","status":"interviewing","version":1,"locale":"es"}`), http.StatusCreated)
	decode[linkBody](t, hs.api("POST", base+"/share-links", `{"locale":"en","version":1}`), http.StatusCreated)

	d := decode[draftFull](t, hs.api("POST", base+"/versions/1/restore", `{"if_revision":`+strconv.FormatInt(hs.draft(cvID).Revision, 10)+`}`), http.StatusOK)
	if d.Content != "v1" || d.Dirty || *d.BaseVersion != 1 {
		t.Fatalf("restored: %+v", d)
	}
	d = hs.editDraft(cvID, "v1:  polished") // formatted on save to "v1: polished"

	// Refused: stale revision, empty message, unknown version, invalid draft.
	for path, c := range map[string]struct{ body, code string }{
		"/versions/1": {overwriteBody("x", d.Revision-1), "DRAFT_CONFLICT"},
		"/versions/2": {overwriteBody(" ", d.Revision), "MESSAGE_INVALID"},
		"/versions/9": {overwriteBody("x", d.Revision), "VERSION_NOT_FOUND"},
	} {
		if rec := hs.api("PUT", base+path, c.body); !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("PUT %s %s: %d %s", path, c.body, rec.Code, rec.Body)
		}
	}

	saved := decode[struct {
		Number   int
		Revision int64
	}](t, hs.api("PUT", base+"/versions/1", overwriteBody(" polished for the CEO ", d.Revision)), http.StatusOK)
	if saved.Number != 1 || saved.Revision != d.Revision+1 {
		t.Fatalf("overwrite: %+v (draft revision was %d)", saved, d.Revision)
	}

	// The draft holds the saved text and is based on v1, with nothing to save.
	if d = hs.draft(cvID); d.Content != "v1: polished" || d.Dirty || d.BaseVersion == nil || *d.BaseVersion != 1 {
		t.Fatalf("draft after overwrite: %+v", d)
	}
	if c := decode[struct{ Content string }](t, hs.api("GET", base+"/versions/1/content/en", ""), http.StatusOK); c.Content != "v1: polished" {
		t.Fatalf("v1 content = %q", c.Content)
	}
	list := decode[struct{ Items []overwriteVersionBody }](t, hs.api("GET", base+"/versions", ""), http.StatusOK)
	if len(list.Items) != 2 {
		t.Fatalf("versions: %+v", list.Items)
	}
	v1, v2 := list.Items[1], list.Items[0]
	if v1.Number != 1 || v1.Message != "polished for the CEO" || v1.UpdatedAt <= v1.CreatedAt {
		t.Errorf("v1: %+v", v1)
	}
	if len(v1.Locales) != 2 || v1.Locales[0].Outdated || !v1.Locales[1].Outdated {
		t.Errorf("v1 locales: %+v", v1.Locales)
	}
	if v2.Message != "m" || v2.UpdatedAt != v2.CreatedAt {
		t.Errorf("v2 changed: %+v", v2)
	}
	if got := decode[jobBody](t, hs.api("GET", "/api/v1/job-descriptions/"+job.ID, ""), http.StatusOK); got.Version == nil || *got.Version != 1 {
		t.Errorf("application lost its version: %+v", got)
	}
	links := decode[struct{ Items []linkBody }](t, hs.api("GET", base+"/share-links", ""), http.StatusOK)
	if len(links.Items) != 1 || links.Items[0].Version == nil || *links.Items[0].Version != 1 {
		t.Errorf("share links: %+v", links.Items)
	}

	// The same text again: nothing to save.
	if rec := hs.api("PUT", base+"/versions/1", overwriteBody("again", d.Revision)); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "VERSION_NOTHING_TO_SAVE") {
		t.Fatalf("same text: %d %s", rec.Code, rec.Body)
	}

	// The translation, sent with the application, is saved by hand: no longer outdated.
	tr := decode[struct {
		Outdated bool
		Revision int64
	}](t, hs.api("GET", base+"/versions/1/content/es", ""), http.StatusOK)
	if !tr.Outdated || tr.Revision != es.Revision {
		t.Fatalf("es before saving: %+v", tr)
	}
	tr = decode[struct {
		Outdated bool
		Revision int64
	}](t, hs.api("PUT", base+"/versions/1/translations/es", `{"content":"es pulido","if_revision":`+strconv.FormatInt(tr.Revision, 10)+`}`), http.StatusOK)
	if tr.Outdated {
		t.Fatalf("es after saving: %+v", tr)
	}
}

// The latest version can be overwritten from a draft based on it, and an older one with a
// draft that has no changes of its own (it takes the latest's text).
func TestOverwriteVersionFromAnyDraft(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2)
	base := "/api/v1/cvs/" + cvID

	d := hs.draft(cvID)
	if d.Dirty {
		t.Fatalf("draft: %+v", d)
	}
	decode[struct{ Number int }](t, hs.api("PUT", base+"/versions/1", overwriteBody("same as v2", d.Revision)), http.StatusOK)
	if d = hs.draft(cvID); *d.BaseVersion != 1 || d.Dirty {
		t.Fatalf("draft: %+v", d)
	}

	d = hs.editDraft(cvID, "v3")
	decode[struct{ Number int }](t, hs.api("PUT", base+"/versions/2", overwriteBody("latest", d.Revision)), http.StatusOK)
	if c := decode[struct{ Content string }](t, hs.api("GET", base+"/versions/2/content/en", ""), http.StatusOK); c.Content != "v3" {
		t.Fatalf("v2 content = %q", c.Content)
	}
	// A new version still takes the next number.
	d = hs.editDraft(cvID, "v4")
	if n := decode[struct{ Number int }](t, hs.api("POST", base+"/versions", overwriteBody("new", d.Revision)), http.StatusCreated); n.Number != 3 {
		t.Fatalf("next number = %d", n.Number)
	}
}

func TestOverwriteVersionRefusals(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	base := "/api/v1/cvs/" + cvID

	d := hs.editDraft(cvID, "bad")
	if rec := hs.api("PUT", base+"/versions/1", overwriteBody("x", d.Revision)); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "CV_INVALID") {
		t.Fatalf("invalid draft: %d %s", rec.Code, rec.Body)
	}

	// A machine translation in progress may have read the old text.
	d = hs.editDraft(cvID, "v1b")
	decode[createdTranslation](t, hs.api("POST", base+"/versions/1/translations", `{"locale":"es","method":"copy"}`), http.StatusCreated)
	if _, err := hs.pool.Exec(context.Background(),
		`UPDATE cv_version_contents SET translation_status = 'pending', content = NULL WHERE locale = 'es'`); err != nil {
		t.Fatal(err)
	}
	if rec := hs.api("PUT", base+"/versions/1", overwriteBody("x", d.Revision)); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "TRANSLATION_PENDING") {
		t.Fatalf("pending translation: %d %s", rec.Code, rec.Body)
	}

}
