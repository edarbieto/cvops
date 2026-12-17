package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
)

type cvBody struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	PrimaryLocale string   `json:"primary_locale"`
	Locales       []string `json:"locales"`
	ArchivedAt    *string  `json:"archived_at"`
}

type draftBody struct {
	Content  string `json:"content"`
	Revision int64  `json:"revision"`
	Dirty    bool   `json:"dirty"`
}

func (hs *harness) api(method, target, body string) *httptest.ResponseRecorder {
	return hs.doBody(method, target, body, map[string]string{"Origin": publicURL})
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d: %s", rec.Code, want, rec.Body)
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v
}

func TestCVLifecycle(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	if rec := hs.api("GET", "/api/v1/cvs", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list = %d", rec.Code)
	}
	hs.login("good")

	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"  Backend  ","primary_locale":"es"}`), http.StatusCreated)
	if cv.Title != "Backend" || cv.PrimaryLocale != "es" || strings.Join(cv.Locales, ",") != "es" {
		t.Fatalf("created: %+v", cv)
	}
	draftURL := "/api/v1/cvs/" + cv.ID + "/draft"
	d := decode[draftBody](t, hs.api("GET", draftURL, ""), http.StatusOK)
	if d.Content != "cv:\n  name: Octo (es)\n" || d.Revision != 1 || !d.Dirty {
		t.Fatalf("sample draft: %+v", d)
	}

	d = decode[draftBody](t, hs.api("PUT", draftURL, `{"content":"cv:\n  name: A\n","if_revision":1}`), http.StatusOK)
	if d.Revision != 2 || d.Content != "cv:\n  name: A\n" {
		t.Fatalf("saved: %+v", d)
	}
	// A second tab still on revision 1 must not overwrite.
	rec := hs.api("PUT", draftURL, `{"content":"stale","if_revision":1}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"revision":2`) {
		t.Fatalf("stale save: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("PUT", "/api/v1/cvs/00000000-0000-0000-0000-000000000000/draft", `{"content":"x","if_revision":1}`); rec.Code != http.StatusNotFound {
		t.Fatalf("draft of a missing CV = %d", rec.Code)
	}

	cv = decode[cvBody](t, hs.api("PATCH", "/api/v1/cvs/"+cv.ID, `{"title":"Platform","archived":true}`), http.StatusOK)
	if cv.Title != "Platform" || cv.ArchivedAt == nil {
		t.Fatalf("patched: %+v", cv)
	}
	list := decode[struct{ Items []cvBody }](t, hs.api("GET", "/api/v1/cvs", ""), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].ID != cv.ID {
		t.Fatalf("list: %+v", list)
	}

	if rec := hs.api("DELETE", "/api/v1/cvs/"+cv.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec := hs.api("GET", draftURL, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("draft after delete = %d", rec.Code)
	}
}

func TestCVCreateWithContentAndValidation(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	calls := hs.engineCalls.Load()
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"Imported","primary_locale":"pt","content":"cv: {}"}`), http.StatusCreated)
	if hs.engineCalls.Load() != calls+1 {
		t.Fatal("explicit content is only formatted, not replaced by a sample")
	}
	d := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+cv.ID+"/draft", ""), http.StatusOK)
	if d.Content != "cv: {}" {
		t.Fatalf("content: %q", d.Content)
	}

	for body, want := range map[string]int{
		`{"title":"","primary_locale":"en"}`:                                                      http.StatusUnprocessableEntity,
		`{"title":"x","primary_locale":"english"}`:                                                http.StatusUnprocessableEntity,
		`{"title":"x","primary_locale":"pt-BR"}`:                                                  http.StatusUnprocessableEntity,
		`{"title":"x","primary_locale":"ja"}`:                                                     http.StatusUnprocessableEntity,
		`{"title":"x","primary_locale":"en","content":"` + strings.Repeat("y", 256*1024+1) + `"}`: http.StatusRequestEntityTooLarge,
		`not json`: http.StatusBadRequest,
	} {
		if rec := hs.api("POST", "/api/v1/cvs", body); rec.Code != want {
			t.Errorf("%.40s: got %d want %d", body, rec.Code, want)
		}
	}
	themed := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"Themed","primary_locale":"en","theme":"harvard"}`), http.StatusCreated)
	if d := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+themed.ID+"/draft", ""), http.StatusOK); !strings.Contains(d.Content, "theme: harvard") {
		t.Fatalf("themed sample: %q", d.Content)
	}
	if rec := hs.api("POST", "/api/v1/cvs", `{"title":"x","primary_locale":"en","theme":"nope"}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "THEME_INVALID") {
		t.Errorf("unknown theme = %d %s", rec.Code, rec.Body)
	}
	hs.engineDown.Store(true)
	if rec := hs.api("POST", "/api/v1/cvs", `{"title":"x","primary_locale":"en"}`); rec.Code != http.StatusBadGateway {
		t.Errorf("engine down = %d", rec.Code)
	}
}

func TestCVsAreIsolatedBetweenUsers(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"Mine","primary_locale":"en"}`), http.StatusCreated)

	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")

	list := decode[struct{ Items []cvBody }](t, hs.api("GET", "/api/v1/cvs", ""), http.StatusOK)
	if len(list.Items) != 0 {
		t.Fatalf("other user's CVs visible: %+v", list.Items)
	}
	for _, req := range [][2]string{
		{"GET", "/api/v1/cvs/" + cv.ID},
		{"PATCH", "/api/v1/cvs/" + cv.ID},
		{"DELETE", "/api/v1/cvs/" + cv.ID},
		{"GET", "/api/v1/cvs/" + cv.ID + "/draft"},
		{"PUT", "/api/v1/cvs/" + cv.ID + "/draft"},
		{"GET", "/api/v1/cvs/not-a-uuid"},
	} {
		body := map[string]string{"PATCH": `{"title":"pwned"}`, "PUT": `{"content":"x","if_revision":1}`}[req[0]]
		if rec := hs.api(req[0], req[1], body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d", req[0], req[1], rec.Code)
		}
	}
}

type importResp struct {
	CV          cvBody `json:"cv"`
	Valid       bool   `json:"valid"`
	Diagnostics []struct {
		Severity string `json:"severity"`
		Message  string `json:"message"`
		Line     int    `json:"line"`
	} `json:"diagnostics"`
}

func importBody(title, locale, content string) string {
	b, _ := json.Marshal(map[string]string{"title": title, "primary_locale": locale, "content": content})
	return string(b)
}

func TestImportYAML(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")

	ok := decode[importResp](t, hs.api("POST", "/api/v1/cvs/import", importBody("Mine", "es", "\ufeffcv:\r\n  name: Jane\r\n")), http.StatusCreated)
	if !ok.Valid || len(ok.Diagnostics) != 0 || ok.CV.Title != "Mine" || ok.CV.PrimaryLocale != "es" {
		t.Fatalf("valid import: %+v", ok)
	}
	d := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+ok.CV.ID+"/draft", ""), http.StatusOK)
	if d.Content != "cv:\n  name: Jane\n" {
		t.Fatalf("normalized content: %q", d.Content)
	}

	// Invalid content is imported anyway so it can be fixed in the editor.
	bad := decode[importResp](t, hs.api("POST", "/api/v1/cvs/import", importBody("Old", "en", "bad")), http.StatusCreated)
	if bad.Valid || len(bad.Diagnostics) != 1 || bad.Diagnostics[0].Message != "nope" || bad.Diagnostics[0].Line != 1 {
		t.Fatalf("invalid import: %+v", bad)
	}
	if d := decode[draftBody](t, hs.api("GET", "/api/v1/cvs/"+bad.CV.ID+"/draft", ""), http.StatusOK); d.Content != "bad" {
		t.Fatalf("invalid draft: %q", d.Content)
	}

	for body, want := range map[string]string{
		importBody("", "en", "cv: {}"):                                "TITLE_INVALID",
		importBody("x", "english", "cv: {}"):                          "LOCALE_UNSUPPORTED",
		importBody("x", "en", strings.Repeat("y", 256*1024+1)):        "CONTENT_TOO_LARGE",
		importBody("x", "en", "\ufeff"+strings.Repeat("y", 256*1024)): "", // the BOM does not count
	} {
		rec := hs.api("POST", "/api/v1/cvs/import", body)
		if want == "" {
			if rec.Code != http.StatusCreated {
				t.Errorf("%.30s: %d %s", body, rec.Code, rec.Body)
			}
		} else if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%.30s: %d %s, want %s", body, rec.Code, rec.Body, want)
		}
	}

	before := len(decode[struct{ Items []cvBody }](t, hs.api("GET", "/api/v1/cvs", ""), http.StatusOK).Items)
	hs.engineDown.Store(true)
	if rec := hs.api("POST", "/api/v1/cvs/import", importBody("x", "en", "cv: {}")); rec.Code != http.StatusBadGateway {
		t.Errorf("engine down = %d", rec.Code)
	}
	if after := len(decode[struct{ Items []cvBody }](t, hs.api("GET", "/api/v1/cvs", ""), http.StatusOK).Items); after != before {
		t.Errorf("engine down created a CV: %d → %d", before, after)
	}
}
