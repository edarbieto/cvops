// Package assets serves the Typst packages and fonts the browser needs for the live
// preview (ADR-004), and the YAML editor's JSON schema, proxied from the engine. File URLs embed the engine version, so
// they are cached as immutable; only the manifest is revalidated.
package assets

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

const (
	prefix      = "/api/v1/assets/typst/"
	manifestTTL = time.Minute
)

// Manifest is the engine's asset list plus the URL prefix to fetch files from.
type Manifest struct {
	EngineVersion string              `json:"engine_version"`
	Packages      []string            `json:"packages"`
	Fonts         map[string][]string `json:"fonts"`
	IconFamily    string              `json:"icon_family"`
	Schema        string              `json:"schema"` // JSON schema of the engine's rendercv, a file under BaseURL
	// Licenses of the packages and fonts sent to the browser: a name and its notice files under BaseURL.
	Licenses []struct {
		Kind    string   `json:"kind"` // "typst-package" or "font"
		Name    string   `json:"name"`
		Version string   `json:"version,omitempty"`
		Files   []string `json:"files"`
	} `json:"licenses"`
	Themes  []string `json:"themes"` // rendercv themes a CV can use (design.theme)
	BaseURL string   `json:"base_url"`
}

// Handlers proxy /api/v1/assets/typst/… to the engine.
type Handlers struct {
	engineURL string
	client    *http.Client
	logger    *slog.Logger

	mu        sync.Mutex
	manifest  *Manifest
	fetchedAt time.Time
}

// New creates the handlers for the engine at engineURL.
func New(engineURL string, logger *slog.Logger) *Handlers {
	return &Handlers{engineURL: engineURL, client: &http.Client{Timeout: 30 * time.Second}, logger: logger}
}

// Register mounts the public asset routes.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+prefix+"manifest", h.handleManifest)
	mux.HandleFunc("GET "+prefix+"{version}/{path...}", h.handleFile)
}

func (h *Handlers) current(ctx context.Context) (*Manifest, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.manifest != nil && time.Since(h.fetchedAt) < manifestTTL {
		return h.manifest, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.engineURL+"/internal/assets/manifest", nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("engine manifest: status %d", resp.StatusCode)
	}
	var m Manifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, fmt.Errorf("engine manifest: %w", err)
	}
	m.BaseURL = prefix + url.PathEscape(m.EngineVersion) + "/"
	h.manifest, h.fetchedAt = &m, time.Now()
	return &m, nil
}

func (h *Handlers) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	h.logger.ErrorContext(r.Context(), "typst assets", "error", err)
	httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
}

func (h *Handlers) handleManifest(w http.ResponseWriter, r *http.Request) {
	m, err := h.current(r.Context())
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handlers) handleFile(w http.ResponseWriter, r *http.Request) {
	m, err := h.current(r.Context())
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	// Old versions are not kept: a stale page reloads the manifest instead.
	if r.PathValue("version") != m.EngineVersion {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "unknown asset version")
		return
	}
	segments := strings.Split(r.PathValue("path"), "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		h.engineURL+"/internal/assets/"+strings.Join(segments, "/"), nil)
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	resp, err := h.client.Do(req)
	if err != nil {
		h.unavailable(w, r, err)
		return
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "no such asset")
		return
	default:
		h.unavailable(w, r, fmt.Errorf("engine asset: status %d", resp.StatusCode))
		return
	}
	for _, k := range []string{"Content-Type", "Content-Length"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, resp.Body)
}
