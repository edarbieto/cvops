package httpserver

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
)

// jsonString quotes s for a request body.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Every saved text is stored in the canonical layout (the fake engine's: one space after a
// key's colon); the draft is not formatted while it is being edited.
func TestSavedContentIsFormatted(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")

	// A CV created with content.
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"cv:\n  name:   A\n"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	if d := decode[draftFull](t, hs.api("GET", base+"/draft", ""), http.StatusOK); d.Content != "cv:\n  name: A\n" {
		t.Fatalf("created draft = %q", d.Content)
	}

	// Autosave keeps the text as typed; saving a version stores it formatted, in the draft too.
	d := decode[draftFull](t, hs.api("PUT", base+"/draft", `{"content":"cv:\n  name:    B\n","if_revision":1}`), http.StatusOK)
	if d.Content != "cv:\n  name:    B\n" {
		t.Fatalf("autosaved draft = %q", d.Content)
	}
	saved := decode[struct{ Number, Revision int64 }](t, hs.api("POST", base+"/versions", `{"message":"one","if_revision":2}`), http.StatusCreated)
	if saved.Number != 1 || saved.Revision != 3 {
		t.Fatalf("save: %+v", saved)
	}
	if c := decode[struct{ Content string }](t, hs.api("GET", base+"/versions/1/content/en", ""), http.StatusOK); c.Content != "cv:\n  name: B\n" {
		t.Fatalf("version content = %q", c.Content)
	}
	if d := decode[draftFull](t, hs.api("GET", base+"/draft", ""), http.StatusOK); d.Content != "cv:\n  name: B\n" || d.Dirty || d.Revision != 3 {
		t.Fatalf("draft after save: %+v", d)
	}

	// A change of layout only is nothing to save: the draft takes the formatted text.
	hs.api("PUT", base+"/draft", `{"content":"cv:\n  name:   B\n","if_revision":3}`)
	rec := hs.api("POST", base+"/versions", `{"message":"layout","if_revision":4}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "VERSION_NOTHING_TO_SAVE") || !strings.Contains(rec.Body.String(), `"revision":5`) {
		t.Fatalf("layout-only save: %d %s", rec.Code, rec.Body)
	}
	if d := decode[draftFull](t, hs.api("GET", base+"/draft", ""), http.StatusOK); d.Content != "cv:\n  name: B\n" || d.Dirty || d.Revision != 5 {
		t.Fatalf("draft after layout-only save: %+v", d)
	}

	// A translation is saved formatted.
	tr := decode[createdTranslation](t, hs.api("POST", base+"/versions/1/translations", `{"locale":"de","method":"copy"}`), http.StatusCreated).Translation
	st := decode[translationBody](t, hs.api("PUT", base+"/versions/1/translations/de",
		`{"content":"cv:\n  name:     Be\n","if_revision":`+strconv.FormatInt(tr.Revision, 10)+`}`), http.StatusOK)
	if st.Content == nil || *st.Content != "cv:\n  name: Be\n" {
		t.Fatalf("saved translation: %+v", st)
	}

	// An import is stored formatted.
	imported := decode[struct{ CV cvBody }](t, hs.api("POST", "/api/v1/cvs/import", importBody("Mine", "en", "cv:\n  name:   Jane\n")), http.StatusCreated)
	if d := decode[draftFull](t, hs.api("GET", "/api/v1/cvs/"+imported.CV.ID+"/draft", ""), http.StatusOK); d.Content != "cv:\n  name: Jane\n" {
		t.Fatalf("imported draft = %q", d.Content)
	}
}

func TestFormatEndpoint(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	got := decode[struct{ Content string }](t, hs.api("POST", "/api/v1/format", `{"content":`+jsonString("cv:\n  name:   A\n")+`}`), http.StatusOK)
	if got.Content != "cv:\n  name: A\n" {
		t.Fatalf("format = %q", got.Content)
	}
	if rec := hs.api("POST", "/api/v1/format", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no content: %d", rec.Code)
	}
	hs.engineDown.Store(true)
	if rec := hs.api("POST", "/api/v1/format", `{"content":"x"}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("engine down: %d", rec.Code)
	}
}
