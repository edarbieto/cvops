// Package httpserver wires HTTP routes and middleware for the API.
package httpserver

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/edarbieto/cvops/apps/api/internal/applications"
	"github.com/edarbieto/cvops/apps/api/internal/assets"
	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
	"github.com/edarbieto/cvops/apps/api/internal/exports"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/preview"
	"github.com/edarbieto/cvops/apps/api/internal/ratelimit"
	"github.com/edarbieto/cvops/apps/api/internal/shares"
	"github.com/edarbieto/cvops/apps/api/internal/web"
)

// Deps are the collaborators the HTTP layer needs.
type Deps struct {
	Logger       *slog.Logger
	Auth         *auth.Service
	Preview      *preview.Handlers
	CVs          *cvs.Handlers
	Exports      *exports.Handlers
	Applications *applications.Handlers
	Shares       *shares.Handlers
	Assets       *assets.Handlers
	PublicOrigin string // scheme://host[:port] browsers send as Origin
	Translation  bool   // machine translation of saved versions is enabled
	Version      string
	SourceURL    string // this instance's source code (AGPL-3.0 §13)
	Contact      string // how to reach the operator; may be empty
	Web          web.Options
	// Writes limits each signed-in user's state-changing API requests; nil means no limit.
	Writes *ratelimit.Limiter
}

// NewHandler returns the root HTTP handler.
func NewHandler(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"providers":   d.Auth.ProviderNames(),
			"locales":     cvs.Locales,
			"signup_mode": d.Auth.SignupMode(),
			"translation": map[string]bool{"enabled": d.Translation},
			// The AI features share the translation provider (ADR-014).
			"ai":         map[string]bool{"enabled": d.Translation},
			"version":    d.Version,
			"source_url": d.SourceURL,
			"contact":    d.Contact,
		})
	})

	mux.HandleFunc("GET /api/v1/auth/{provider}/login", d.Auth.HandleLogin)
	mux.HandleFunc("GET /api/v1/auth/{provider}/callback", d.Auth.HandleCallback)
	mux.HandleFunc("POST /api/v1/auth/logout", d.Auth.HandleLogout)
	mux.HandleFunc("GET /api/v1/me", auth.RequireUser(d.Auth.HandleMe))
	mux.HandleFunc("PATCH /api/v1/me", auth.RequireUser(d.Auth.HandleUpdateMe))
	mux.HandleFunc("DELETE /api/v1/me", auth.RequireUser(d.Auth.HandleDeleteAccount))
	mux.HandleFunc("GET /api/v1/me/export", auth.RequireUser(d.Auth.HandleExport))
	mux.HandleFunc("DELETE /api/v1/me/identities/{provider}", auth.RequireUser(d.Auth.HandleUnlink))

	mux.HandleFunc("POST /api/v1/render/typst", auth.RequireUser(d.Preview.HandleTypst))
	mux.HandleFunc("POST /api/v1/render/validate", auth.RequireUser(d.Preview.HandleValidate))
	d.CVs.Register(mux)
	d.Exports.Register(mux)
	d.Applications.Register(mux)
	d.Shares.Register(mux)
	d.Assets.Register(mux)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "no such endpoint")
	})
	// Everything else is the web app (embedded in release builds).
	mux.Handle("/", web.Handler(d.Web))

	var h http.Handler = mux
	h = limitWrites(d.Writes, h)
	h = d.Auth.Authenticate(h)
	h = checkOrigin(d.PublicOrigin, h)
	h = securityHeaders(strings.HasPrefix(d.PublicOrigin, "https://"), h)
	h = logRequests(d.Logger, h)
	return h
}

// The web's Content Security Policy: its own scripts, styles, workers and API; avatars
// from the sign-in providers; never framed. Public pages get the strict one. The app and
// its scripts (a worker takes the policy of its own script) also allow eval: the Typst
// compiler used by the live preview builds functions at run time (wasm-bindgen glue).
const (
	cspRest = "style-src 'self' 'unsafe-inline'; img-src 'self' blob: data: https:; font-src 'self' data:; " +
		"connect-src 'self' blob: data:; worker-src 'self' blob:; object-src 'none'; base-uri 'none'; " +
		"form-action 'self'; frame-ancestors 'none'"
	cspPublic = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; " + cspRest
	cspApp    = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' 'unsafe-eval'; " + cspRest
)

// publicPage reports whether path is a page anyone can open, which needs no eval.
func publicPage(path string) bool {
	switch path {
	case "/", "/about", "/privacy", "/terms", "/login":
		return true
	}
	return strings.HasPrefix(path, "/s/")
}

// securityHeaders sets the browser protections every response carries. HSTS covers this
// host only: the instance may share its parent domain with sites it does not control.
func securityHeaders(https bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/"):
		case publicPage(r.URL.Path):
			h.Set("Content-Security-Policy", cspPublic)
		default:
			h.Set("Content-Security-Policy", cspApp)
		}
		next.ServeHTTP(w, r)
	})
}

// limitWrites caps how fast one signed-in user can change things, so a single account
// cannot flood the database or the job queue. Reads are not limited here.
func limitWrites(l *ratelimit.Limiter, next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if u, ok := auth.UserFrom(r.Context()); ok && strings.HasPrefix(r.URL.Path, "/api/") && !l.Allow(u.ID.String()) {
				w.Header().Set("Retry-After", "1")
				httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many requests; try again shortly")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// checkOrigin rejects state-changing API requests not coming from our own web app
// (CSRF defense in depth on top of SameSite=Lax cookies, ADR-005).
func checkOrigin(publicOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("Origin") != publicOrigin {
				httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "cross-origin request rejected")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach Flush on the real writer (SSE).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.LogAttrs(r.Context(), slog.LevelInfo, "http request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Duration("duration", time.Since(start)),
		)
	})
}
