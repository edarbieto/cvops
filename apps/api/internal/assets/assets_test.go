package assets

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestHandler(t *testing.T) (http.Handler, *int) {
	t.Helper()
	var requested []string
	manifestCalls := 0
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		switch r.URL.Path {
		case "/internal/assets/manifest":
			manifestCalls++
			_, _ = w.Write([]byte(`{"engine_version":"2.8","packages":["preview/x/1.0.0/lib.typ"],"fonts":{"Source Sans 3":["A.ttf"]},"icon_family":"Font Awesome 7"}`))
		case "/internal/assets/fonts/Source Sans 3/A.ttf":
			w.Header().Set("Content-Type", "font/ttf")
			_, _ = w.Write([]byte("font-bytes"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(engine.Close)
	mux := http.NewServeMux()
	New(engine.URL, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	return mux, &manifestCalls
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

func TestManifestAndFiles(t *testing.T) {
	h, calls := newTestHandler(t)

	rec := get(h, "/api/v1/assets/typst/manifest")
	var m Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != 200 {
		t.Fatalf("manifest: %d %s", rec.Code, rec.Body)
	}
	if m.BaseURL != "/api/v1/assets/typst/2.8/" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("manifest: %+v cache=%q", m, rec.Header().Get("Cache-Control"))
	}

	rec = get(h, "/api/v1/assets/typst/2.8/fonts/Source%20Sans%203/A.ttf")
	if rec.Code != 200 || rec.Body.String() != "font-bytes" || rec.Header().Get("Content-Type") != "font/ttf" ||
		rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("file: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	if rec := get(h, "/api/v1/assets/typst/2.7/fonts/Source%20Sans%203/A.ttf"); rec.Code != 404 {
		t.Fatalf("old version = %d", rec.Code)
	}
	if rec := get(h, "/api/v1/assets/typst/2.8/fonts/missing.ttf"); rec.Code != 404 || rec.Header().Get("Cache-Control") != "" {
		t.Fatalf("missing = %d, cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if *calls != 1 {
		t.Fatalf("manifest fetched %d times, want 1 (cached)", *calls)
	}
}
