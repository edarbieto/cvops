package httpserver

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/ratelimit"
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

// visit makes an anonymous request from peer (ip:port), optionally through a proxy.
func (hs *harness) visit(path, peer, forwardedFor string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = peer
	if forwardedFor != "" {
		r.Header.Set("X-Forwarded-For", forwardedFor)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, r)
	return rec
}

// storeArtifact does what engine-worker does for an export of the CV's latest version in
// locale "en": writes the file and records the artifact.
func (hs *harness) storeArtifact(cvID, format, mediaType string, data []byte) {
	hs.t.Helper()
	rel := "sh/" + uuid.NewString() + "." + format
	if err := os.MkdirAll(filepath.Join(hs.artifactsDir, "sh"), 0o755); err != nil {
		hs.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hs.artifactsDir, rel), data, 0o644); err != nil {
		hs.t.Fatal(err)
	}
	_, err := hs.pool.Exec(context.Background(), `
		INSERT INTO artifacts (id, content_sha256, format, engine_version, path, media_type, size_bytes, expires_at)
		SELECT $1, vc.content_sha256, $2, '9.9', $3, $4, $5, now() + interval '1 day'
		FROM cv_versions v JOIN cv_version_contents vc ON vc.version_id = v.id AND vc.locale = 'en'
		WHERE v.cv_id = $6 ORDER BY v.number DESC LIMIT 1`, uuid.New(), format, rel, mediaType, len(data), cvID)
	if err != nil {
		hs.t.Fatal(err)
	}
}

func zipPages(t *testing.T, pages ...string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, p := range pages {
		f, _ := zw.CreateHeader(&zip.FileHeader{Name: "page-" + strconv.Itoa(i+1) + ".png", Method: zip.Store})
		_, _ = f.Write([]byte(p))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func checkPublicHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for k, want := range map[string]string{
		"X-Robots-Tag": "noindex, nofollow", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

const visitor = "203.0.113.9:5000"

func TestPublicShareViewer(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	link := decode[linkBody](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en"}`), http.StatusCreated)
	base := "/api/v1/public/" + link.Token

	// Files not generated yet: visitors wait.
	for _, p := range []string{base, base + "/pages/1", base + "/download"} {
		rec := hs.visit(p, visitor, "")
		if rec.Code != http.StatusAccepted || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "generating") {
			t.Fatalf("%s before generation: %d %s", p, rec.Code, rec.Body)
		}
		checkPublicHeaders(t, rec)
	}
	if got := hs.queuedExports(); len(got) != 2 {
		t.Fatalf("visits queued duplicates: %v", got)
	}

	hs.storeArtifact(cvID, "png", "application/zip", zipPages(t, "PNG-1", "PNG-2"))
	hs.storeArtifact(cvID, "pdf", "application/pdf", []byte("%PDF-shared"))

	ready := hs.visit(base, visitor, "")
	if ready.Code != http.StatusOK || ready.Body.String() != `{"locale":"en","pages":2,"status":"ready","version":1}`+"\n" {
		t.Fatalf("ready: %d %s", ready.Code, ready.Body)
	}
	checkPublicHeaders(t, ready)
	for n, want := range map[string]string{"1": "PNG-1", "2": "PNG-2"} {
		rec := hs.visit(base+"/pages/"+n, visitor, "")
		if rec.Code != http.StatusOK || rec.Body.String() != want || rec.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("page %s: %d %q %s", n, rec.Code, rec.Body, rec.Header().Get("Content-Type"))
		}
	}
	for _, p := range []string{"3", "0", "x"} {
		if rec := hs.visit(base+"/pages/"+p, visitor, ""); rec.Code != http.StatusNotFound {
			t.Errorf("page %s = %d", p, rec.Code)
		}
	}
	pdf := hs.visit(base+"/download", visitor, "")
	if pdf.Code != http.StatusOK || pdf.Body.String() != "%PDF-shared" ||
		pdf.Header().Get("Content-Disposition") != `attachment; filename="cv-v1-en.pdf"` {
		t.Fatalf("download: %d %q %v", pdf.Code, pdf.Body, pdf.Header())
	}

	// Only metadata visits count, and the owner sees them.
	links := decode[struct{ Items []linkBody }](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/share-links", ""), http.StatusOK)
	// One view per visitor: repeat visits, polling, pages and downloads do not add up.
	if links.Items[0].ViewCount != 1 {
		t.Errorf("view_count = %d, want 1", links.Items[0].ViewCount)
	}
	hs.visit(base, "198.51.100.20:1", "")
	hs.visit(base, "10.0.0.2:443", "198.51.100.21") // through the trusted proxy
	links = decode[struct{ Items []linkBody }](t, hs.api("GET", "/api/v1/cvs/"+cvID+"/share-links", ""), http.StatusOK)
	if links.Items[0].ViewCount != 3 {
		t.Errorf("view_count after two more visitors = %d, want 3", links.Items[0].ViewCount)
	}

	// A new version: the "latest" link follows it and queues its files.
	d := decode[draftBody](t, hs.api("PUT", "/api/v1/cvs/"+cvID+"/draft", `{"content":"v2","if_revision":1}`), http.StatusOK)
	hs.api("POST", "/api/v1/cvs/"+cvID+"/versions", `{"message":"m","if_revision":`+strconv.FormatInt(d.Revision, 10)+`}`)
	if rec := hs.visit(base, visitor, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("after v2: %d %s", rec.Code, rec.Body)
	}
	if got := hs.queuedExports(); len(got) != 4 || !strings.HasSuffix(got[2], "cv-v2-en.pdf") {
		t.Fatalf("queued after v2: %v", got)
	}

	// Disabled, unknown and malformed tokens are indistinguishable.
	hs.api("PATCH", "/api/v1/share-links/"+link.ID, `{"enabled":false}`)
	var bodies []string
	for _, p := range []string{base, base + "/download", "/api/v1/public/AAAAAAAAAAAAAAAAAAAAAA", "/api/v1/public/x';--"} {
		rec := hs.visit(p, visitor, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s = %d", p, rec.Code)
		}
		checkPublicHeaders(t, rec)
		bodies = append(bodies, rec.Body.String())
	}
	for _, b := range bodies[1:] {
		if b != bodies[0] {
			t.Errorf("404 bodies differ: %q vs %q", b, bodies[0])
		}
	}
}

func TestPublicShareRateLimitPerVisitor(t *testing.T) {
	defer func(f func() *ratelimit.Limiter) { newShareLimiter = f }(newShareLimiter)
	newShareLimiter = func() *ratelimit.Limiter { return ratelimit.New(0.001, 3) }
	hs := newHarness(t, config.SignupOpen)
	path := "/api/v1/public/AAAAAAAAAAAAAAAAAAAAAA"

	for i := 0; i < 3; i++ {
		hs.visit(path, visitor, "")
	}
	limited := hs.visit(path, visitor, "")
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") == "" {
		t.Fatalf("4th request: %d", limited.Code)
	}
	checkPublicHeaders(t, limited)
	// An untrusted peer cannot dodge the limit with a forged header…
	if rec := hs.visit(path, visitor, "198.51.100.7"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("forged X-Forwarded-For = %d", rec.Code)
	}
	// …while visitors behind the trusted proxy (10.0.0.0/8 in the harness) are told apart.
	for i := 0; i < 3; i++ {
		if rec := hs.visit(path, "10.0.0.2:443", "198.51.100.7"); rec.Code != http.StatusNotFound {
			t.Fatalf("proxied visitor request %d = %d", i, rec.Code)
		}
	}
	if rec := hs.visit(path, "10.0.0.2:443", "198.51.100.8"); rec.Code != http.StatusNotFound {
		t.Errorf("another proxied visitor = %d", rec.Code)
	}
}

func TestPublicShareStopsRetryingAFailedExport(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	link := decode[linkBody](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en"}`), http.StatusCreated)
	base := "/api/v1/public/" + link.Token
	exec := func(sql string) {
		if _, err := hs.pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	// The worker gives up on both files (e.g. the CV exceeds the compile budget).
	exec(`UPDATE tasks SET status = 'failed', error = 'the CV took too long to compile', updated_at = now() WHERE kind = 'export'`)

	for _, p := range []string{base, base + "/pages/1", base + "/download"} {
		rec := hs.visit(p, visitor, "")
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "SHARE_UNAVAILABLE") || rec.Header().Get("Retry-After") != "900" {
			t.Fatalf("%s after failure: %d %s", p, rec.Code, rec.Body)
		}
		checkPublicHeaders(t, rec)
	}
	if got := hs.queuedExports(); len(got) != 0 {
		t.Fatalf("visits re-queued a failed export: %v", got)
	}

	// After the back-off, a visit tries again.
	exec(`UPDATE tasks SET updated_at = now() - interval '16 minutes'`)
	if rec := hs.visit(base, visitor, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("after back-off: %d %s", rec.Code, rec.Body)
	}
	if got := hs.queuedExports(); len(got) != 2 {
		t.Fatalf("queued after back-off: %v", got)
	}
}

// A file the API cannot read is a server error, never "this link does not exist":
// engine-worker once wrote its files readable only by itself.
func TestPublicShareUnreadableFileIsAServerError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	cvID := hs.cvWithVersions(1)
	link := decode[linkBody](t, hs.api("POST", "/api/v1/cvs/"+cvID+"/share-links", `{"locale":"en"}`), http.StatusCreated)
	base := "/api/v1/public/" + link.Token

	hs.storeArtifact(cvID, "png", "image/png", []byte("PNG-1")) // one page: not zipped
	hs.storeArtifact(cvID, "pdf", "application/pdf", []byte("%PDF-shared"))
	files, _ := filepath.Glob(filepath.Join(hs.artifactsDir, "sh", "*"))
	for _, f := range files {
		if err := os.Chmod(f, 0o200); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{base + "/pages/1", base + "/download"} {
		if rec := hs.visit(p, visitor, ""); rec.Code != http.StatusInternalServerError {
			t.Errorf("%s = %d %s, want 500", p, rec.Code, rec.Body)
		}
	}
}
