// Package preview serves live-preview rendering by proxying to the engine (ADR-004).
package preview

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/ratelimit"
)

// Handlers render CV YAML for signed-in users.
type Handlers struct {
	engine  *engine.Client
	limiter *ratelimit.Limiter
	logger  *slog.Logger
}

// New creates the handlers. The limiter is shared by preview and validation requests.
func New(e *engine.Client, limiter *ratelimit.Limiter, logger *slog.Logger) *Handlers {
	return &Handlers{engine: e, limiter: limiter, logger: logger}
}

type request struct {
	Content string `json:"content"`
	Seq     int64  `json:"seq"`
}

// decode reads and checks the request; it writes the error response and returns false
// when the request must not reach the engine.
func (h *Handlers) decode(w http.ResponseWriter, r *http.Request) (request, bool) {
	var req request
	user, _ := auth.UserFrom(r.Context())
	if !h.limiter.Allow(user.ID.String()) {
		w.Header().Set("Retry-After", "1")
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many requests")
		return req, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2*engine.MaxContentBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		} else {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "body must be JSON {content, seq}")
		}
		return req, false
	}
	if len(req.Content) > engine.MaxContentBytes {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return req, false
	}
	return req, true
}

func (h *Handlers) engineError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, engine.ErrContentTooLarge) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return
	}
	h.logger.ErrorContext(r.Context(), "engine call failed", "error", err)
	httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
}

// HandleTypst: POST /api/v1/render/typst {content, seq} → {typst, diagnostics, seq}
func (h *Handlers) HandleTypst(w http.ResponseWriter, r *http.Request) {
	req, ok := h.decode(w, r)
	if !ok {
		return
	}
	res, err := h.engine.RenderTypst(r.Context(), req.Content)
	if err != nil {
		h.engineError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"typst": res.Typst, "diagnostics": res.Diagnostics, "seq": req.Seq})
}

// HandleValidate: POST /api/v1/render/validate {content} → {valid, diagnostics}
func (h *Handlers) HandleValidate(w http.ResponseWriter, r *http.Request) {
	req, ok := h.decode(w, r)
	if !ok {
		return
	}
	res, err := h.engine.Validate(r.Context(), req.Content)
	if err != nil {
		h.engineError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
