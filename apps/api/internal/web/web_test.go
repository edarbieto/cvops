package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":                {Data: []byte("<!doctype html>app")},
		"assets/main-abc123.js":     {Data: []byte("js")},
		"manifest.webmanifest":      {Data: []byte("{}")},
		"third-party-licenses.json": {Data: []byte("[]")},
	}
	h := handler(dist, []byte("<!doctype html>app"))
	get := func(method, target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
		return rec
	}

	cases := []struct {
		target, body, cache, robots string
		code                        int
	}{
		{"/", "<!doctype html>app", "no-cache", "", 200},
		{"/cvs/0190-abc", "<!doctype html>app", "no-cache", "", 200},
		{"/s/AbCdEfGhIjKlMnOpQrStUv", "<!doctype html>app", "no-cache", "noindex, nofollow", 200},
		{"/assets/main-abc123.js", "js", "public, max-age=31536000, immutable", "", 200},
		{"/manifest.webmanifest", "{}", "no-cache", "", 200},
		{"/assets/old-build.js", "", "", "", 404},
		{"/missing.png", "", "", "", 404},
		{"/../index.html", "<!doctype html>app", "no-cache", "", 200},
	}
	for _, c := range cases {
		rec := get("GET", c.target)
		if rec.Code != c.code {
			t.Errorf("%s: code %d, want %d", c.target, rec.Code, c.code)
			continue
		}
		if c.code != 200 {
			continue
		}
		if rec.Body.String() != c.body || rec.Header().Get("Cache-Control") != c.cache || rec.Header().Get("X-Robots-Tag") != c.robots {
			t.Errorf("%s: body %q cache %q robots %q", c.target, rec.Body, rec.Header().Get("Cache-Control"), rec.Header().Get("X-Robots-Tag"))
		}
	}
	if rec := get("POST", "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d", rec.Code)
	}
	if rec := get("GET", "/"); rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("index content type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestHandlerWithoutBuild(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("no build: %d", rec.Code)
	}
}
