package httpserver

import (
	"net/http"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
)

type versionBody struct {
	Number          int    `json:"number"`
	Message         string `json:"message"`
	CommittedLocale string `json:"committed_locale"`
	EngineVersion   string `json:"engine_version"`
}

type draftFull struct {
	Content     string `json:"content"`
	Revision    int64  `json:"revision"`
	BaseVersion *int   `json:"base_version"`
	NewVersion  bool   `json:"new_version"`
	Dirty       bool   `json:"dirty"`
}

func TestVersionsLifecycle(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	draftURL := base + "/draft"

	if rec := hs.api("DELETE", draftURL+"?if_revision=1", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "NO_BASE_VERSION") {
		t.Fatalf("discard without base: %d %s", rec.Code, rec.Body)
	}

	// v1
	created := decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":" first ","if_revision":1}`), http.StatusCreated)
	if created.Number != 1 {
		t.Fatalf("number = %d", created.Number)
	}
	d := decode[draftFull](t, hs.api("GET", draftURL, ""), http.StatusOK)
	if d.Dirty || d.BaseVersion == nil || *d.BaseVersion != 1 || d.Revision != 1 || d.Content != "v1" {
		t.Fatalf("draft after v1: %+v", d)
	}
	if rec := hs.api("POST", base+"/versions", `{"message":"again","if_revision":1}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "VERSION_NOTHING_TO_SAVE") {
		t.Fatalf("clean draft save: %d %s", rec.Code, rec.Body)
	}

	// Edit, then refuse stale, invalid and empty-message saves.
	d = decode[draftFull](t, hs.api("PUT", draftURL, `{"content":"v2","if_revision":1}`), http.StatusOK)
	if !d.Dirty || d.Revision != 2 {
		t.Fatalf("edited draft: %+v", d)
	}
	for body, code := range map[string]string{
		`{"message":"x","if_revision":1}`: "DRAFT_CONFLICT",
		`{"message":" ","if_revision":2}`: "MESSAGE_INVALID",
	} {
		if rec := hs.api("POST", base+"/versions", body); !strings.Contains(rec.Body.String(), code) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	hs.api("PUT", draftURL, `{"content":"bad","if_revision":2}`)
	if rec := hs.api("POST", base+"/versions", `{"message":"x","if_revision":3}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "CV_INVALID") {
		t.Fatalf("invalid draft save: %d %s", rec.Code, rec.Body)
	}
	hs.api("PUT", draftURL, `{"content":"v2","if_revision":3}`)
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":"second","if_revision":4}`), http.StatusCreated)

	list := decode[struct{ Items []versionBody }](t, hs.api("GET", base+"/versions", ""), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].Number != 2 || list.Items[1].Message != "first" ||
		list.Items[0].EngineVersion != "9.9" || list.Items[0].CommittedLocale != "en" {
		t.Fatalf("versions: %+v", list.Items)
	}
	if c := decode[struct{ Content string }](t, hs.api("GET", base+"/versions/1/content/en", ""), http.StatusOK); c.Content != "v1" {
		t.Fatalf("v1 content = %q", c.Content)
	}
	if cv := decode[struct {
		LatestVersion *int `json:"latest_version"`
	}](t, hs.api("GET", base, ""), http.StatusOK); cv.LatestVersion == nil || *cv.LatestVersion != 2 {
		t.Fatalf("latest_version: %v", cv.LatestVersion)
	}

	if d = hs.draft(cv.ID); d.NewVersion || *d.BaseVersion != 2 {
		t.Fatalf("draft after v2 is tied to it: %+v", d)
	}

	// Restore v1: the workbench takes it and is tied to v1, with no changes yet.
	d = decode[draftFull](t, hs.api("POST", base+"/versions/1/restore", `{"if_revision":4}`), http.StatusOK)
	if d.Content != "v1" || d.Dirty || d.NewVersion || *d.BaseVersion != 1 || d.Revision != 5 {
		t.Fatalf("restored: %+v", d)
	}
	// Edits are changes to v1; discarding goes back to it.
	d = hs.editDraft(cv.ID, "v1b")
	if !d.Dirty || *d.BaseVersion != 1 {
		t.Fatalf("edited: %+v", d)
	}
	d = decode[draftFull](t, hs.api("DELETE", draftURL+"?if_revision=6", ""), http.StatusOK)
	if d.Content != "v1" || d.Dirty || *d.BaseVersion != 1 || d.Revision != 7 {
		t.Fatalf("discarded: %+v", d)
	}
	if rec := hs.api("DELETE", draftURL+"?if_revision=6", ""); rec.Code != http.StatusConflict {
		t.Fatalf("stale discard = %d", rec.Code)
	}

	// New version: the workbench takes the latest version, to be saved as the next one.
	if rec := hs.api("POST", draftURL+"/new-version", `{"if_revision":6}`); !strings.Contains(rec.Body.String(), "DRAFT_CONFLICT") {
		t.Fatalf("stale new version: %d %s", rec.Code, rec.Body)
	}
	d = decode[draftFull](t, hs.api("POST", draftURL+"/new-version", `{"if_revision":7}`), http.StatusOK)
	if d.Content != "v2" || d.Dirty || !d.NewVersion || *d.BaseVersion != 2 || d.Revision != 8 {
		t.Fatalf("new version: %+v", d)
	}
	d = hs.editDraft(cv.ID, "v3")
	if n := decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":"third","if_revision":9}`), http.StatusCreated); n.Number != 3 {
		t.Fatalf("third: %d", n.Number)
	}
	if d = hs.draft(cv.ID); d.NewVersion || d.Dirty || *d.BaseVersion != 3 {
		t.Fatalf("draft after v3: %+v", d)
	}
	for _, path := range []string{base + "/versions/9", base + "/versions/0", base + "/versions/x", base + "/versions/1/content/es"} {
		if rec := hs.api("GET", path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d", path, rec.Code)
		}
	}
}

func TestVersionsAreIsolatedBetweenUsers(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"v1"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":"m","if_revision":1}`), http.StatusCreated)

	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")
	for _, req := range [][3]string{
		{"GET", base + "/versions", ""},
		{"GET", base + "/versions/1", ""},
		{"GET", base + "/versions/1/content/en", ""},
		{"POST", base + "/versions", `{"message":"m","if_revision":1}`},
		{"POST", base + "/versions/1/restore", `{"if_revision":1}`},
		{"PUT", base + "/versions/1", `{"message":"m","if_revision":1}`},
		{"DELETE", base + "/draft?if_revision=1", ""},
		{"DELETE", base + "/versions/1?force=true", ""},
	} {
		if rec := hs.api(req[0], req[1], req[2]); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d %s", req[0], req[1], rec.Code, rec.Body)
		}
	}
}

func TestVersionListMarksVersionsIdenticalToDraft(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cv := decode[cvBody](t, hs.api("POST", "/api/v1/cvs", `{"title":"CV","primary_locale":"en","content":"one"}`), http.StatusCreated)
	base := "/api/v1/cvs/" + cv.ID
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":"1","if_revision":1}`), http.StatusCreated)
	decode[draftFull](t, hs.api("PUT", base+"/draft", `{"content":"two","if_revision":1}`), http.StatusOK)
	decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":"2","if_revision":2}`), http.StatusCreated)

	type item struct {
		Number  int `json:"number"`
		Locales []struct {
			SameAsDraft bool `json:"same_as_draft"`
		} `json:"locales"`
	}
	same := func() map[int]bool {
		list := decode[struct{ Items []item }](t, hs.api("GET", base+"/versions", ""), http.StatusOK)
		out := map[int]bool{}
		for _, v := range list.Items {
			out[v.Number] = v.Locales[0].SameAsDraft
		}
		return out
	}
	if got := same(); !got[2] || got[1] {
		t.Fatalf("after saving v2: %v", got)
	}
	// Restoring v1 makes the draft identical to v1, although its base stays v2.
	decode[draftFull](t, hs.api("POST", base+"/versions/1/restore", `{"if_revision":2}`), http.StatusOK)
	if got := same(); !got[1] || got[2] {
		t.Fatalf("after restoring v1: %v", got)
	}
}
