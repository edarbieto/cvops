package httpserver

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/config"
)

func TestDeleteVersion(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(3)
	base := "/api/v1/cvs/" + cvID

	// Version 2 was sent with an application and has a pinned link; a "latest" link stays.
	job := decode[jobBody](t, hs.api("POST", "/api/v1/job-descriptions",
		`{"cv_id":"`+cvID+`","company":"Acme","title":"Dev","status":"applied","version":2,"locale":"en","description":"the JD"}`), http.StatusCreated)
	pinned := decode[linkBody](t, hs.api("POST", base+"/share-links", `{"locale":"en","version":2}`), http.StatusCreated)
	latest := decode[linkBody](t, hs.api("POST", base+"/share-links", `{"locale":"en","version":null}`), http.StatusCreated)

	list := decode[struct {
		Items []struct {
			Number       int
			Applications int `json:"applications"`
			ShareLinks   int `json:"share_links"`
		}
	}](t, hs.api("GET", base+"/versions", ""), http.StatusOK)
	if v2 := list.Items[1]; v2.Number != 2 || v2.Applications != 1 || v2.ShareLinks != 1 {
		t.Fatalf("v2 usage: %+v", v2)
	}

	rec := hs.api("DELETE", base+"/versions/2", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "VERSION_IN_USE") ||
		!strings.Contains(rec.Body.String(), `"applications":1`) || !strings.Contains(rec.Body.String(), `"share_links":1`) {
		t.Fatalf("delete in use: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("DELETE", base+"/versions/2?force=true", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("forced delete: %d %s", rec.Code, rec.Body)
	}
	if rec := hs.api("GET", base+"/versions/2", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted version: %d", rec.Code)
	}

	// The application keeps its status and job description, without a version, and can
	// still be edited; the pinned link is gone, the latest one stays.
	got := decode[jobBody](t, hs.api("PATCH", "/api/v1/job-descriptions/"+job.ID, `{"notes":"called back"}`), http.StatusOK)
	if got.Version != nil || got.Locale != nil || got.Status != "applied" || got.Notes == nil {
		t.Fatalf("application after delete: %+v", got)
	}
	links := decode[struct{ Items []linkBody }](t, hs.api("GET", base+"/share-links", ""), http.StatusOK)
	if len(links.Items) != 1 || links.Items[0].ID != latest.ID || links.Items[0].ID == pinned.ID {
		t.Fatalf("links after delete: %+v", links.Items)
	}
	// A new application past saved still needs a version.
	if rec := hs.api("POST", "/api/v1/job-descriptions", `{"cv_id":"`+cvID+`","company":"B","title":"T","status":"applied"}`); !strings.Contains(rec.Body.String(), "VERSION_REQUIRED") {
		t.Fatalf("new applied without version: %d %s", rec.Code, rec.Body)
	}

	// Deleting the draft's base rebases it on the newest version left; numbers are not reused.
	if rec := hs.api("DELETE", base+"/versions/3", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete v3: %d %s", rec.Code, rec.Body)
	}
	d := decode[draftFull](t, hs.api("GET", base+"/draft", ""), http.StatusOK)
	if d.BaseVersion == nil || *d.BaseVersion != 1 || !d.Dirty || !d.NewVersion {
		t.Fatalf("draft after deleting its base: %+v", d)
	}
	created := decode[struct{ Number int }](t, hs.api("POST", base+"/versions", `{"message":"again","if_revision":`+strconv.FormatInt(d.Revision, 10)+`}`), http.StatusCreated)
	if created.Number != 4 {
		t.Fatalf("next number = %d, want 4", created.Number)
	}

	// The last versions can go too: the draft is left without a base.
	hs.api("DELETE", base+"/versions/4", "")
	if rec := hs.api("DELETE", base+"/versions/1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete v1: %d", rec.Code)
	}
	if d := decode[draftFull](t, hs.api("GET", base+"/draft", ""), http.StatusOK); d.BaseVersion != nil {
		t.Fatalf("draft without versions: %+v", d)
	}
	if rec := hs.api("DELETE", base+"/versions/9", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown version: %d", rec.Code)
	}
}
