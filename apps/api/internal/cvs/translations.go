package cvs

import (
	"crypto/sha256"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

// Translations of saved versions (ADR-007). A version holds its base content and zero or
// more translations; each is made by machine on request or started by hand as a copy of
// the base, then edited freely and saved explicitly (no draft).

// translationTask is one enqueued translate task, as returned to the client.
type translationTask struct {
	ID     uuid.UUID `json:"id"`
	Locale string    `json:"locale"`
}

type translatePayload struct {
	CvID         uuid.UUID `json:"cv_id"`
	VersionID    uuid.UUID `json:"version_id"`
	SourceLocale string    `json:"source_locale"`
	TargetLocale string    `json:"target_locale"`
}

// translationJSON is one language of a version. Content is omitted while a machine
// translation is pending or failed.
type translationJSON struct {
	Locale            string    `json:"locale"`
	Origin            string    `json:"origin"` // base | machine | manual
	TranslationStatus string    `json:"translation_status"`
	Revision          int64     `json:"revision"`
	Provider          *string   `json:"provider"`
	UpdatedAt         time.Time `json:"updated_at"`
	Content           *string   `json:"content,omitempty"`
}

func contentJSON(locale string, c dbgen.GetVersionContentRow) translationJSON {
	return toTranslation(dbgen.CvVersionContent{
		Locale: locale, Content: c.Content, Origin: c.Origin, TranslationStatus: c.TranslationStatus,
		Revision: c.Revision, Provider: c.Provider, UpdatedAt: c.UpdatedAt,
	})
}

func toTranslation(c dbgen.CvVersionContent) translationJSON {
	out := translationJSON{
		Locale: c.Locale, Origin: c.Origin, TranslationStatus: c.TranslationStatus,
		Revision: c.Revision, UpdatedAt: c.UpdatedAt,
	}
	if c.Provider.Valid {
		out.Provider = &c.Provider.String
	}
	if c.Content.Valid {
		out.Content = &c.Content.String
	}
	return out
}

func translationNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "TRANSLATION_NOT_FOUND", "this version has no translation in that language")
}

func translationPending(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusConflict, "TRANSLATION_PENDING", "the machine translation has not finished yet")
}

// quotaExhausted writes 429 when the user has no translation characters left this month.
func (h *Handlers) quotaExhausted(w http.ResponseWriter, r *http.Request) bool {
	if h.translation.MonthlyChars <= 0 {
		return false
	}
	used, err := h.q.TranslationCharsThisMonth(r.Context(), pgtype.UUID{Bytes: userID(r), Valid: true})
	if err != nil {
		h.internalError(w, r, "translation usage", err)
		return true
	}
	if used >= h.translation.MonthlyChars {
		httpx.WriteErrorDetails(w, http.StatusTooManyRequests, "TRANSLATION_QUOTA_EXCEEDED",
			"the monthly translation quota is used up", map[string]any{"limit": h.translation.MonthlyChars, "used": used})
		return true
	}
	return false
}

// target is the version a translation request is about.
type target struct {
	cv        dbgen.GetCVRow
	number    int32
	versionID uuid.UUID
}

// translationTarget parses {cvId} and {n} and loads the user's CV and the version.
// It writes the error response and returns false when either is missing.
func (h *Handlers) translationTarget(w http.ResponseWriter, r *http.Request) (target, bool) {
	var t target
	id, ok := cvID(w, r)
	if !ok {
		return t, false
	}
	if t.number, ok = versionNumber(w, r); !ok {
		return t, false
	}
	var err error
	t.cv, err = h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return t, false
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return t, false
	}
	t.versionID, err = h.q.GetVersionID(r.Context(), dbgen.GetVersionIDParams{CvID: id, Number: t.number})
	if errors.Is(err, pgx.ErrNoRows) {
		versionNotFound(w)
		return t, false
	} else if err != nil {
		h.internalError(w, r, "get version", err)
		return t, false
	}
	return t, true
}

// createTranslation: POST /cvs/{cvId}/versions/{n}/translations {locale, method, replace}
// method "machine" enqueues a translate task → 202 {translation, task}; "copy" starts a
// manual translation as a copy of the base content → 201 {translation}. An existing
// translation is only replaced with replace: true (409 TRANSLATION_EXISTS otherwise).
func (h *Handlers) createTranslation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Locale  string `json:"locale"`
		Method  string `json:"method"`
		Replace bool   `json:"replace"`
	}
	if !httpx.DecodeJSON(w, r, 1024, &req) {
		return
	}
	if req.Method != "machine" && req.Method != "copy" {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "method must be machine or copy")
		return
	}
	if !supportedLocale(w, req.Locale) {
		return
	}
	t, ok := h.translationTarget(w, r)
	if !ok {
		return
	}
	cv, versionID := t.cv, t.versionID
	if req.Locale == cv.PrimaryLocale {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the CV's base language cannot be a translation")
		return
	}
	machine := req.Method == "machine"
	if machine && !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "TRANSLATION_DISABLED", "machine translation is turned off on this instance")
		return
	}
	if machine && h.quotaExhausted(w, r) {
		return
	}

	var task *translationTask
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		existing, err := q.LockVersionContent(r.Context(), dbgen.LockVersionContentParams{VersionID: versionID, Locale: req.Locale})
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if exists && existing.TranslationStatus == "pending" {
			translationPending(w)
			return errRequestHandled
		}
		if exists && !req.Replace {
			httpx.WriteError(w, http.StatusConflict, "TRANSLATION_EXISTS", "this version already has a translation in that language; send replace: true to overwrite it")
			return errRequestHandled
		}
		if machine {
			if exists {
				err = q.RequeueTranslation(r.Context(), dbgen.RequeueTranslationParams{VersionID: versionID, Locale: req.Locale})
			} else {
				err = q.CreateTranslation(r.Context(), dbgen.CreateTranslationParams{
					VersionID: versionID, Locale: req.Locale, Origin: "machine", TranslationStatus: "pending",
				})
			}
			if err != nil {
				return err
			}
			queued, err := tasks.Enqueue(r.Context(), tx, ptr(userID(r)), tasks.KindTranslate, translatePayload{
				CvID: cv.ID, VersionID: versionID, SourceLocale: cv.PrimaryLocale, TargetLocale: req.Locale,
			})
			if err != nil {
				return err
			}
			task = &translationTask{ID: queued.ID, Locale: req.Locale}
		} else {
			base, err := q.GetVersionContentByID(r.Context(), dbgen.GetVersionContentByIDParams{VersionID: versionID, Locale: cv.PrimaryLocale})
			if err != nil {
				return err
			}
			sum := sha256.Sum256([]byte(base.String))
			if exists {
				err = q.ResetToCopy(r.Context(), dbgen.ResetToCopyParams{
					VersionID: versionID, Locale: req.Locale, Content: base, ContentSha256: sum[:],
				})
			} else {
				err = q.CreateTranslation(r.Context(), dbgen.CreateTranslationParams{
					VersionID: versionID, Locale: req.Locale, Content: base, ContentSha256: sum[:],
					Origin: "manual", TranslationStatus: "none",
				})
			}
			if err != nil {
				return err
			}
		}
		return q.TouchCV(r.Context(), cv.ID)
	})
	var pgErr *pgconn.PgError
	if errors.Is(err, errRequestHandled) {
		return
	} else if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		httpx.WriteError(w, http.StatusConflict, "TRANSLATION_EXISTS", "this version already has a translation in that language; send replace: true to overwrite it")
		return
	} else if err != nil {
		h.internalError(w, r, "create translation", err)
		return
	}
	c, err := h.q.GetVersionContent(r.Context(), dbgen.GetVersionContentParams{CvID: cv.ID, Number: t.number, Locale: req.Locale})
	if err != nil {
		h.internalError(w, r, "get translation", err)
		return
	}
	if machine {
		httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"translation": contentJSON(req.Locale, c), "task": task})
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"translation": contentJSON(req.Locale, c)})
}

// saveTranslation: PUT /cvs/{cvId}/versions/{n}/translations/{locale} {content, if_revision}
// → 200 Translation. The content must be a valid CV (422 CV_INVALID); a stale revision is
// 409 TRANSLATION_CONFLICT. A translation sent with a job application cannot change.
func (h *Handlers) saveTranslation(w http.ResponseWriter, r *http.Request) {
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
	t, ok := h.translationTarget(w, r)
	if !ok {
		return
	}
	cv, versionID := t.cv, t.versionID
	locale := r.PathValue("locale")
	if locale == cv.PrimaryLocale {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the base content of a saved version cannot change")
		return
	}
	check, err := h.engine.Validate(r.Context(), *req.Content)
	if errors.Is(err, engine.ErrContentTooLarge) {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return
	} else if err != nil {
		h.logger.ErrorContext(r.Context(), "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
		return
	}
	if !check.Valid {
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "CV_INVALID",
			"fix the errors before saving the translation", map[string]any{"diagnostics": check.Diagnostics})
		return
	}

	var saved dbgen.CvVersionContent
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		current, err := q.LockVersionContent(r.Context(), dbgen.LockVersionContentParams{VersionID: versionID, Locale: locale})
		if errors.Is(err, pgx.ErrNoRows) {
			translationNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		if !current.Content.Valid {
			translationPending(w)
			return errRequestHandled
		}
		if current.Revision != *req.IfRevision {
			httpx.WriteErrorDetails(w, http.StatusConflict, "TRANSLATION_CONFLICT",
				"the translation changed in another tab or device", map[string]any{"revision": current.Revision})
			return errRequestHandled
		}
		usage, err := q.TranslationUsage(r.Context(), dbgen.TranslationUsageParams{VersionID: versionID, Locale: locale})
		if err != nil {
			return err
		}
		if usage.Applications > 0 {
			httpx.WriteErrorDetails(w, http.StatusConflict, "TRANSLATION_IN_USE",
				"this translation was sent with a job application and cannot change", map[string]any{"applications": usage.Applications})
			return errRequestHandled
		}
		sum := sha256.Sum256([]byte(*req.Content))
		if saved, err = q.SaveTranslation(r.Context(), dbgen.SaveTranslationParams{
			Content: pgtype.Text{String: *req.Content, Valid: true}, ContentSha256: sum[:],
			VersionID: versionID, Locale: locale, IfRevision: *req.IfRevision,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cv.ID)
	})
	if errors.Is(err, errRequestHandled) {
		return
	} else if err != nil {
		h.internalError(w, r, "save translation", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toTranslation(saved))
}

// deleteTranslation: DELETE /cvs/{cvId}/versions/{n}/translations/{locale} → 204.
// Refused (409 TRANSLATION_IN_USE) while a job application or a pinned share link uses it.
func (h *Handlers) deleteTranslation(w http.ResponseWriter, r *http.Request) {
	t, ok := h.translationTarget(w, r)
	if !ok {
		return
	}
	cv, versionID := t.cv, t.versionID
	locale := r.PathValue("locale")
	if locale == cv.PrimaryLocale {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the base content of a saved version cannot be deleted")
		return
	}
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		if _, err := q.LockVersionContent(r.Context(), dbgen.LockVersionContentParams{VersionID: versionID, Locale: locale}); errors.Is(err, pgx.ErrNoRows) {
			translationNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		usage, err := q.TranslationUsage(r.Context(), dbgen.TranslationUsageParams{VersionID: versionID, Locale: locale})
		if err != nil {
			return err
		}
		if usage.Applications > 0 || usage.ShareLinks > 0 {
			httpx.WriteErrorDetails(w, http.StatusConflict, "TRANSLATION_IN_USE",
				"a job application or a share link uses this translation", map[string]any{
					"applications": usage.Applications, "share_links": usage.ShareLinks,
				})
			return errRequestHandled
		}
		if _, err := q.DeleteTranslation(r.Context(), dbgen.DeleteTranslationParams{VersionID: versionID, Locale: locale}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cv.ID)
	})
	if errors.Is(err, errRequestHandled) {
		return
	} else if err != nil {
		h.internalError(w, r, "delete translation", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func ptr[T any](v T) *T { return &v }
