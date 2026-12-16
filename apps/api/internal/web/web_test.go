package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const index = "<html><head><title>CVOps</title></head><body>app</body></html>"

func newTestHandler(indexing bool) http.Handler {
	dist := fstest.MapFS{
		"index.html":            {Data: []byte(index)},
		"assets/main-abc123.js": {Data: []byte("js")},
		"manifest.webmanifest":  {Data: []byte("{}")},
		"og-image.png":          {Data: []byte("png")},
		"themes/classic.png":    {Data: []byte("theme")},
	}
	return handler(dist, []byte(index), Options{PublicURL: "https://cv.example.org", AllowIndexing: indexing})
}

func get(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestFiles(t *testing.T) {
	h := newTestHandler(true)
	cases := []struct {
		target, body, cache string
		code                int
	}{
		{"/assets/main-abc123.js", "js", "public, max-age=31536000, immutable", 200},
		{"/manifest.webmanifest", "{}", "no-cache", 200},
		{"/themes/classic.png", "theme", "public, max-age=86400", 200},
		{"/assets/old-build.js", "", "", 404},
		{"/missing.png", "", "", 404},
	}
	for _, c := range cases {
		rec := get(h, "GET", c.target)
		if rec.Code != c.code || (c.code == 200 && (rec.Body.String() != c.body || rec.Header().Get("Cache-Control") != c.cache)) {
			t.Errorf("%s: %d %q %q", c.target, rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
		}
	}
	for from, to := range map[string]string{
		"/account":                    "/app/account",
		"/applications?cv_id=1":       "/app/applications?cv_id=1",
		"/cvs/0190-abc/versions/2/es": "/app/cvs/0190-abc/versions/2/es",
	} {
		if rec := get(h, "GET", from); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != to {
			t.Errorf("%s: %d → %q", from, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := get(h, "GET", "/app/cvs/0190-abc"); rec.Code != 200 || rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("app page: %d %v", rec.Code, rec.Header())
	}
	if rec := get(h, "POST", "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d", rec.Code)
	}
}

func TestPages(t *testing.T) {
	h := newTestHandler(true)
	landing := get(h, "GET", "/")
	body := landing.Body.String()
	for _, want := range []string{
		"<title>CVOps: your CV, versioned</title>",
		`<meta name="robots" content="index, follow" />`,
		`<meta property="og:image" content="https://cv.example.org/og-image.png" />`,
		`<link rel="canonical" href="https://cv.example.org/" />`,
		`<meta name="twitter:card" content="summary_large_image" />`,
		"<body>app</body>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("landing lacks %s", want)
		}
	}
	if landing.Header().Get("X-Robots-Tag") != "" || landing.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("landing headers: %v", landing.Header())
	}
	if b := get(h, "GET", "/terms").Body.String(); !strings.Contains(b, `href="https://cv.example.org/terms"`) {
		t.Errorf("terms canonical: %s", b)
	}

	app := get(h, "GET", "/app/cvs/0190-abc")
	if !strings.Contains(app.Body.String(), `content="noindex, nofollow"`) || strings.Contains(app.Body.String(), "og:image") ||
		app.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("app page: %s %v", app.Body, app.Header())
	}
	share := get(h, "GET", "/s/AbCdEfGhIjKlMnOpQrStUv")
	if !strings.Contains(share.Body.String(), "Shared CV · CVOps") || share.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("share page: %s %v", share.Body, share.Header())
	}
	if !strings.Contains(get(h, "GET", "/robots.txt").Body.String(), "Sitemap: https://cv.example.org/sitemap.xml") {
		t.Error("robots.txt without sitemap")
	}
	if b := get(h, "GET", "/sitemap.xml").Body.String(); !strings.Contains(b, "<loc>https://cv.example.org/privacy</loc>") {
		t.Errorf("sitemap: %s", b)
	}
}

func TestNoIndexing(t *testing.T) {
	h := newTestHandler(false)
	landing := get(h, "GET", "/")
	if !strings.Contains(landing.Body.String(), `content="noindex, nofollow"`) || landing.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("landing must not be indexable: %v", landing.Header())
	}
	// Link previews still work.
	if !strings.Contains(landing.Body.String(), "og:image") {
		t.Error("landing lost its preview tags")
	}
	if b := get(h, "GET", "/robots.txt").Body.String(); b != "User-agent: *\nDisallow: /\n" {
		t.Errorf("robots.txt = %q", b)
	}
	if rec := get(h, "GET", "/sitemap.xml"); rec.Code != http.StatusNotFound {
		t.Errorf("sitemap = %d", rec.Code)
	}
}

func TestHandlerWithoutBuild(t *testing.T) {
	if rec := get(Handler(Options{}), "GET", "/"); rec.Code != http.StatusNotFound {
		t.Fatalf("no build: %d", rec.Code)
	}
}

func TestRevalidation(t *testing.T) {
	h := newTestHandler(true)
	for _, target := range []string{"/og-image.png", "/themes/classic.png", "/"} {
		first := get(h, "GET", target)
		etag := first.Header().Get("ETag")
		if first.Code != 200 || etag == "" {
			t.Fatalf("%s: %d, ETag %q", target, first.Code, etag)
		}
		req := httptest.NewRequest("GET", target, nil)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Errorf("%s revalidated: %d, %d bytes", target, rec.Code, rec.Body.Len())
		}
	}
}
