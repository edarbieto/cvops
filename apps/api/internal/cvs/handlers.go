// Package cvs serves CVs, their drafts and versions (ADR-006), and the translations of
// saved versions (ADR-007).
package cvs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

const maxTitleRunes = 200

// maxBody leaves room for JSON escaping of a full-size YAML document.
const maxBody = 2*engine.MaxContentBytes + 4096

// Locales are the languages a CV can be written or translated in (also a CHECK on
// cvs.primary_locale and the list the web app offers).
var Locales = []string{"en", "es", "de", "fr", "pt", "it"}

// supportedLocale writes 422 LOCALE_UNSUPPORTED and returns false for other languages.
func supportedLocale(w http.ResponseWriter, locale string) bool {
	if slices.Contains(Locales, locale) {
		return true
	}
	httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "LOCALE_UNSUPPORTED",
		"the language must be one of the supported ones", map[string]any{"supported": Locales})
	return false
}

// Handlers implement the /api/v1/cvs endpoints. Every route requires a signed-in user.
type Handlers struct {
	pool        *pgxpool.Pool
	q           *dbgen.Queries
	engine      *engine.Client
	logger      *slog.Logger
	translation Translation
}

// Translation configures machine translation of saved versions (ADR-008).
type Translation struct {
	Enabled bool // false for TRANSLATION_PROVIDER=none: translations are written by hand
	// MonthlyTokens is the per-user AI quota shared by every AI operation (ADR-014); 0
	// disables it.
	MonthlyTokens int64
}

// New creates the handlers.
func New(pool *pgxpool.Pool, e *engine.Client, t Translation, logger *slog.Logger) *Handlers {
	return &Handlers{pool: pool, q: dbgen.New(pool), engine: e, translation: t, logger: logger}
}

// Register mounts the routes on mux, wrapped with auth.RequireUser.
func (h *Handlers) Register(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/cvs":                                              h.list,
		"POST /api/v1/cvs":                                             h.create,
		"POST /api/v1/format":                                          h.format,
		"POST /api/v1/cvs/import":                                      h.importYAML,
		"POST /api/v1/cvs/import/ai":                                   h.importWithAI,
		"POST /api/v1/job-descriptions/{jdId}/tailor":                  h.requestTailoring,
		"POST /api/v1/cvs/{cvId}/tailorings/{taskId}/apply":            h.applyTailoring,
		"POST /api/v1/cvs/{cvId}/versions/{n}/tailor":                  h.requestInstructionTailoring,
		"GET /api/v1/cvs/{cvId}":                                       h.get,
		"PATCH /api/v1/cvs/{cvId}":                                     h.update,
		"DELETE /api/v1/cvs/{cvId}":                                    h.delete,
		"GET /api/v1/cvs/{cvId}/draft":                                 h.getDraft,
		"PUT /api/v1/cvs/{cvId}/draft":                                 h.saveDraft,
		"DELETE /api/v1/cvs/{cvId}/draft":                              h.discardDraft,
		"POST /api/v1/cvs/{cvId}/draft/new-version":                    h.startNewVersion,
		"GET /api/v1/cvs/{cvId}/versions":                              h.listVersions,
		"POST /api/v1/cvs/{cvId}/versions":                             h.createVersion,
		"GET /api/v1/cvs/{cvId}/versions/{n}":                          h.getVersion,
		"DELETE /api/v1/cvs/{cvId}/versions/{n}":                       h.deleteVersion,
		"PUT /api/v1/cvs/{cvId}/versions/{n}":                          h.overwriteVersion,
		"GET /api/v1/cvs/{cvId}/versions/{n}/content/{locale}":         h.getVersionContent,
		"POST /api/v1/cvs/{cvId}/versions/{n}/restore":                 h.restoreVersion,
		"POST /api/v1/cvs/{cvId}/versions/{n}/translations":            h.createTranslation,
		"PUT /api/v1/cvs/{cvId}/versions/{n}/translations/{locale}":    h.saveTranslation,
		"DELETE /api/v1/cvs/{cvId}/versions/{n}/translations/{locale}": h.deleteTranslation,
	} {
		mux.HandleFunc(pattern, auth.RequireUser(fn))
	}
}

type cvJSON struct {
	ID            uuid.UUID  `json:"id"`
	Title         string     `json:"title"`
	PrimaryLocale string     `json:"primary_locale"`
	Locales       []string   `json:"locales"`
	ArchivedAt    *time.Time `json:"archived_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	LatestVersion *int32     `json:"latest_version"`
}

// optionalNumber maps the SQL "0 = none" convention for version numbers to null.
func optionalNumber(n int32) *int32 {
	if n == 0 {
		return nil
	}
	return &n
}

func toCV(c dbgen.Cv, locales []string, latestVersion int32) cvJSON {
	out := cvJSON{
		ID: c.ID, Title: c.Title, PrimaryLocale: c.PrimaryLocale, Locales: locales,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, LatestVersion: optionalNumber(latestVersion),
	}
	if out.Locales == nil {
		out.Locales = []string{c.PrimaryLocale}
	}
	if c.ArchivedAt.Valid {
		out.ArchivedAt = &c.ArchivedAt.Time
	}
	return out
}

type draftJSON struct {
	Locale      string    `json:"locale"`
	Content     string    `json:"content"`
	Revision    int64     `json:"revision"`
	BaseVersion *int32    `json:"base_version"` // the version the draft is tied to and compared with
	NewVersion  bool      `json:"new_version"`  // saving makes a new version (no base: always)
	Dirty       bool      `json:"dirty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toDraft(d dbgen.GetDraftRow) draftJSON {
	return draftJSON{
		Locale: d.Locale, Content: d.Content, Revision: d.Revision,
		BaseVersion: optionalNumber(d.BaseVersionNumber), NewVersion: d.NewVersion || !d.BaseVersionID.Valid, Dirty: d.Dirty, UpdatedAt: d.UpdatedAt,
	}
}

func userID(r *http.Request) uuid.UUID {
	u, _ := auth.UserFrom(r.Context())
	return u.ID
}

func cvNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "CV_NOT_FOUND", "CV not found")
}

func (h *Handlers) internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	h.logger.ErrorContext(r.Context(), msg, "error", err)
	httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
}

// cvID parses {cvId}; malformed IDs are indistinguishable from missing CVs.
func cvID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("cvId"))
	if err != nil {
		cvNotFound(w)
		return uuid.Nil, false
	}
	return id, true
}

func validTitle(w http.ResponseWriter, title string) (string, bool) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "TITLE_INVALID", "title must have 1 to 200 characters")
		return "", false
	}
	return title, true
}

func contentTooLarge(w http.ResponseWriter, content string) bool {
	if len(content) > engine.MaxContentBytes {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return true
	}
	return false
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.ListCVs(r.Context(), userID(r))
	if err != nil {
		h.internalError(w, r, "list cvs", err)
		return
	}
	out := make([]cvJSON, 0, len(rows))
	for _, c := range rows {
		out = append(out, toCV(dbgen.Cv{
			ID: c.ID, UserID: c.UserID, Title: c.Title, PrimaryLocale: c.PrimaryLocale,
			ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		}, c.Locales, c.LatestVersion))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title         string  `json:"title"`
		PrimaryLocale string  `json:"primary_locale"`
		Content       *string `json:"content"`
		Theme         string  `json:"theme"` // rendercv theme of the sample; ignored with content
	}
	if !httpx.DecodeJSON(w, r, maxBody, &req) {
		return
	}
	title, ok := validTitle(w, req.Title)
	if !ok {
		return
	}
	if !supportedLocale(w, req.PrimaryLocale) {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	var content string
	if req.Content != nil {
		if contentTooLarge(w, *req.Content) {
			return
		}
		formatted, err := h.engine.Format(r.Context(), *req.Content)
		if err != nil {
			h.engineError(w, r, err)
			return
		}
		content = formatted
	} else {
		sample, err := h.engine.Sample(r.Context(), user.DisplayName, req.PrimaryLocale, req.Theme)
		if errors.Is(err, engine.ErrThemeInvalid) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "THEME_INVALID", "unknown theme")
			return
		}
		if err != nil {
			h.logger.ErrorContext(r.Context(), "engine sample", "error", err)
			httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
			return
		}
		content = sample
	}

	cv, err := h.createCV(r.Context(), user.ID, title, req.PrimaryLocale, content)
	if err != nil {
		h.internalError(w, r, "create cv", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toCV(cv, nil, 0))
}

// createCV stores a CV and its draft, in the CV's base language, holding content.
func (h *Handlers) createCV(ctx context.Context, userID uuid.UUID, title, locale, content string) (dbgen.Cv, error) {
	var cv dbgen.Cv
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		var err error
		if cv, err = q.CreateCV(ctx, dbgen.CreateCVParams{
			ID: uuid.Must(uuid.NewV7()), UserID: userID, Title: title, PrimaryLocale: locale,
		}); err != nil {
			return err
		}
		_, err = q.CreateDraft(ctx, dbgen.CreateDraftParams{CvID: cv.ID, Content: content})
		return err
	})
	return cv, err
}

// importYAML creates a CV from an uploaded rendercv YAML file. The content is checked by
// the engine and stored as the draft even when invalid, so it can be fixed in the editor;
// the response carries the validation report.
func (h *Handlers) importYAML(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title         string `json:"title"`
		PrimaryLocale string `json:"primary_locale"`
		Content       string `json:"content"`
	}
	if !httpx.DecodeJSON(w, r, maxBody, &req) {
		return
	}
	title, ok := validTitle(w, req.Title)
	if !ok {
		return
	}
	if !supportedLocale(w, req.PrimaryLocale) {
		return
	}
	content := normalizeYAML(req.Content)
	if contentTooLarge(w, content) {
		return
	}
	check, err := h.engine.Validate(r.Context(), content)
	if errors.Is(err, engine.ErrContentTooLarge) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return
	} else if err != nil {
		h.logger.ErrorContext(r.Context(), "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
		return
	}
	user, _ := auth.UserFrom(r.Context())
	cv, err := h.createCV(r.Context(), user.ID, title, req.PrimaryLocale, check.Formatted(content))
	if err != nil {
		h.internalError(w, r, "import cv", err)
		return
	}
	diagnostics := check.Diagnostics
	if len(diagnostics) == 0 {
		diagnostics = []byte("[]")
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"cv": toCV(cv, nil, 0), "valid": check.Valid, "diagnostics": diagnostics,
	})
}

// engineError writes the error of a failed engine call: 413 for content over its limit,
// else 502.
func (h *Handlers) engineError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, engine.ErrContentTooLarge) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return
	}
	h.logger.ErrorContext(r.Context(), "engine call", "error", err)
	httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
}

// format: POST /format {content} → {content}: the text in the canonical layout every
// saved CV text is stored in (the editor's Format button). Text that is not valid YAML
// comes back unchanged.
func (h *Handlers) format(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content *string `json:"content"`
	}
	if !httpx.DecodeJSON(w, r, maxBody, &req) {
		return
	}
	if req.Content == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "content is required")
		return
	}
	if contentTooLarge(w, *req.Content) {
		return
	}
	content, err := h.engine.Format(r.Context(), *req.Content)
	if err != nil {
		h.engineError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"content": content})
}

// normalizeYAML drops a UTF-8 byte order mark and converts CRLF/CR line endings to LF, as
// files saved on Windows often have them.
func normalizeYAML(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	id, ok := cvID(w, r)
	if !ok {
		return
	}
	c, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toCV(dbgen.Cv{
		ID: c.ID, UserID: c.UserID, Title: c.Title, PrimaryLocale: c.PrimaryLocale,
		ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}, c.Locales, c.LatestVersion))
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
		Title    *string `json:"title"`
		Archived *bool   `json:"archived"`
	}
	if !httpx.DecodeJSON(w, r, 4096, &req) {
		return
	}
	params := dbgen.UpdateCVParams{ID: id, UserID: userID(r)}
	if req.Title != nil {
		title, ok := validTitle(w, *req.Title)
		if !ok {
			return
		}
		params.Title = pgtype.Text{String: title, Valid: true}
	}
	if req.Archived != nil {
		params.Archived = pgtype.Bool{Bool: *req.Archived, Valid: true}
	}
	if _, err := h.q.UpdateCV(r.Context(), params); errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "update cv", err)
		return
	}
	h.get(w, r)
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := cvID(w, r)
	if !ok {
		return
	}
	n, err := h.q.DeleteCV(r.Context(), dbgen.DeleteCVParams{ID: id, UserID: userID(r)})
	if err != nil {
		h.internalError(w, r, "delete cv", err)
		return
	}
	if n == 0 {
		cvNotFound(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) loadDraft(ctx context.Context, w http.ResponseWriter, r *http.Request, id uuid.UUID) (dbgen.GetDraftRow, bool) {
	d, err := h.q.GetDraft(ctx, dbgen.GetDraftParams{CvID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return d, false
	} else if err != nil {
		h.internalError(w, r, "get draft", err)
		return d, false
	}
	return d, true
}

func (h *Handlers) getDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := cvID(w, r)
	if !ok {
		return
	}
	if d, ok := h.loadDraft(r.Context(), w, r, id); ok {
		httpx.WriteJSON(w, http.StatusOK, toDraft(d))
	}
}

func (h *Handlers) saveDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
		Content    *string `json:"content"`
		IfRevision *int64  `json:"if_revision"`
	}
	if !httpx.DecodeJSON(w, r, maxBody, &req) {
		return
	}
	if req.Content == nil || req.IfRevision == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "content and if_revision are required")
		return
	}
	if contentTooLarge(w, *req.Content) {
		return
	}

	var saved dbgen.GetDraftRow
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		if _, err := q.SaveDraft(r.Context(), dbgen.SaveDraftParams{
			Content: *req.Content, UserID: userID(r), CvID: id, IfRevision: *req.IfRevision,
		}); err != nil {
			return err
		}
		if err := q.TouchCV(r.Context(), id); err != nil {
			return err
		}
		var err error
		saved, err = q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: id, UserID: userID(r)})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Either the draft does not exist (404) or someone saved first (409).
		current, ok := h.loadDraft(r.Context(), w, r, id)
		if ok {
			httpx.WriteErrorDetails(w, http.StatusConflict, "DRAFT_CONFLICT",
				"the draft changed in another tab or device", map[string]any{
					"revision": current.Revision, "updated_at": current.UpdatedAt,
				})
		}
		return
	} else if err != nil {
		h.internalError(w, r, "save draft", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toDraft(saved))
}
