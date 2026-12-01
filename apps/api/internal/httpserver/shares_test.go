package httpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
)

type linkBody struct {
	ID        string `json:"id"`
	Token     string `json:"token"`
	URL       string `json:"url"`
	Locale    string `json:"locale"`
	Version   *int   `json:"version"`
	Enabled   bool   `json:"enabled"`
	ViewCount int    `json:"view_count"`
}

// queuedExports lists "format:sha-prefix" of the queued export tasks.
func (hs *harness) queuedExports() []string {
	hs.t.Helper()
	rows, err := hs.pool.Query(context.Background(),
		`SELECT payload->>'format' || ':' || left(payload->>'content_sha256', 8) || ':' || (payload->>'filename')
		 FROM tasks WHERE kind = 'export' AND status = 'queued' ORDER BY created_at, payload->>'format'`)
	if err != nil {
		hs.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestShareLinkLifecycle(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(2)

	latest := decode[linkBody](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en","version":null}`), http.StatusCreated)
	if latest.Version != nil || !latest.Enabled || len(latest.Token) != 22 || latest.URL != publicURL+"/s/"+latest.Token {
		t.Fatalf("latest link: %+v", latest)
	}
	// The latest version's PNG and PDF are queued once.
	if got := hs.queuedExports(); len(got) != 2 || !strings.HasPrefix(got[0], "pdf:") || !strings.HasSuffix(got[0], ":cv-v2-en.pdf") || !strings.HasPrefix(got[1], "png:") {
		t.Fatalf("queued after create: %v", got)
	}
	// A second link to the same content queues nothing more.
	decode[linkBody](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en"}`), http.StatusCreated)
	if got := hs.queuedExports(); len(got) != 2 {
		t.Fatalf("duplicate exports queued: %v", got)
	}

	pinned := decode[linkBody](t, hs.api("PATCH", "/api/v1/share-links/"+latest.ID, `{"version":1}`), http.StatusOK)
	if *pinned.Version != 1 || pinned.Token != latest.Token {
		t.Fatalf("pinned: %+v", pinned)
	}
	if got := hs.queuedExports(); len(got) != 4 || !strings.HasSuffix(got[2], ":cv-v1-en.pdf") {
		t.Fatalf("queued after pin: %v", got)
	}
	disabled := decode[linkBody](t, hs.api("PATCH", "/api/v1/share-links/"+latest.ID, `{"enabled":false}`), http.StatusOK)
	if disabled.Enabled || *disabled.Version != 1 {
		t.Fatalf("disabled: %+v", disabled)
	}
	unpinned := decode[linkBody](t, hs.api("PATCH", "/api/v1/share-links/"+latest.ID, `{"version":null,"enabled":true}`), http.StatusOK)
	if unpinned.Version != nil || !unpinned.Enabled {
		t.Fatalf("unpinned: %+v", unpinned)
	}

	list := decode[struct{ Items []linkBody }](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/share-links", ""), http.StatusOK)
	if len(list.Items) != 2 || list.Items[1].ID != latest.ID {
		t.Fatalf("list: %+v", list.Items)
	}
	if rec := hs.api("DELETE", "/api/v1/share-links/"+latest.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := hs.api("PATCH", "/api/v1/share-links/"+latest.ID, `{"enabled":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("patch deleted: %d", rec.Code)
	}
}

func TestShareLinkValidation(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	empty := hs.newCV("no versions")
	for _, c := range []struct {
		cv, body string
		code     int
		err      string
	}{
		{cvID, `{"locale":"es"}`, http.StatusNotFound, "VERSION_NOT_FOUND"},
		{cvID, `{"locale":"es","version":1}`, http.StatusUnprocessableEntity, "LOCALE_INVALID"},
		{cvID, `{"locale":"en","version":7}`, http.StatusNotFound, "VERSION_NOT_FOUND"},
		{cvID, `{"locale":"en","version":0}`, http.StatusBadRequest, "REQUEST_INVALID"},
		{cvID, `{"locale":"en","version":"draft"}`, http.StatusBadRequest, "REQUEST_INVALID"},
		{empty, `{"locale":"en"}`, http.StatusNotFound, "VERSION_NOT_FOUND"},
		{uuid.NewString(), `{"locale":"en"}`, http.StatusNotFound, "CV_NOT_FOUND"},
		{"nope", `{"locale":"en"}`, http.StatusNotFound, "CV_NOT_FOUND"},
	} {
		rec := hs.api("POST", "/api/v1/cvs/"+c.cv+"/share-links", c.body)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.err) {
			t.Errorf("%s → %d %s, want %d %s", c.body, rec.Code, rec.Body, c.code, c.err)
		}
	}
}

func TestShareLinksAreIsolatedAndDeletedWithTheirCV(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	link := decode[linkBody](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en","version":1}`), http.StatusCreated)

	owner := hs.cookie
	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id = auth.Identity{Subject: "43", Email: "mallory@example.org", EmailVerified: true, Name: "Mallory"}
	hs.login("good")
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/v1/cvs/" + cvID + "/share-links", ""},
		{"POST", "/api/v1/cvs/" + cvID + "/share-links", `{"locale":"en"}`},
		{"PATCH", "/api/v1/share-links/" + link.ID, `{"enabled":false}`},
		{"DELETE", "/api/v1/share-links/" + link.ID, ""},
	} {
		if rec := hs.api(c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d", c.method, c.path, rec.Code)
		}
	}

	hs.cookie = owner
	if rec := hs.api("DELETE", "/api/v1/cvs/"+cvID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete cv: %d %s", rec.Code, rec.Body)
	}
	var left int
	if err := hs.pool.QueryRow(context.Background(), "SELECT count(*) FROM share_links").Scan(&left); err != nil || left != 0 {
		t.Fatalf("share links left: %d %v", left, err)
	}
}
