package cvs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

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

// enqueueTranslations marks the version's content in each target locale as pending and
// enqueues its translate task, inside tx. targets nil means every secondary locale.
// Nothing happens when translation is disabled.
func (h *Handlers) enqueueTranslations(
	ctx context.Context, tx pgx.Tx, q *dbgen.Queries, user, cvID, versionID uuid.UUID, primary string, targets []string,
) ([]translationTask, error) {
	queued := []translationTask{}
	if !h.translation.Enabled {
		return queued, nil
	}
	if targets == nil {
		var err error
		if targets, err = q.ListSecondaryLocales(ctx, cvID); err != nil {
			return nil, err
		}
	}
	for _, locale := range targets {
		if err := q.CreatePendingContent(ctx, dbgen.CreatePendingContentParams{VersionID: versionID, Locale: locale}); err != nil {
			return nil, err
		}
		task, err := tasks.Enqueue(ctx, tx, &user, tasks.KindTranslate, translatePayload{
			CvID: cvID, VersionID: versionID, SourceLocale: primary, TargetLocale: locale,
		})
		if err != nil {
			return nil, err
		}
		queued = append(queued, translationTask{ID: task.ID, Locale: locale})
	}
	return queued, nil
}

// quotaExhausted writes 429 when the user has no translation characters left this month.
func (h *Handlers) quotaExhausted(w http.ResponseWriter, r *http.Request) bool {
	if !h.translation.Enabled || h.translation.MonthlyChars <= 0 {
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

// addLocale: POST /cvs/{cvId}/locales {locale} → 201 {cv, tasks}
// The new locale's draft starts as a copy of the primary content; when a version exists
// and translation is enabled, that version is translated and the draft follows it.
func (h *Handlers) addLocale(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
		Locale string `json:"locale"`
	}
	if !httpx.DecodeJSON(w, r, 1024, &req) {
		return
	}
	if !localePattern.MatchString(req.Locale) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "locale must look like en, es or pt-BR")
		return
	}
	cv, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: cvID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return
	}
	if slices.Contains(cv.Locales, req.Locale) {
		httpx.WriteError(w, http.StatusConflict, "LOCALE_EXISTS", "the CV already has this locale")
		return
	}
	latest, err := h.q.GetLatestVersionContent(r.Context(), dbgen.GetLatestVersionContentParams{CvID: cvID, Locale: cv.PrimaryLocale})
	hasVersion := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		h.internalError(w, r, "get latest version", err)
		return
	}
	if hasVersion && h.quotaExhausted(w, r) {
		return
	}
	content := latest.Content.String
	if !hasVersion {
		d, err := h.q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: cvID, Locale: cv.PrimaryLocale, UserID: userID(r)})
		if err != nil {
			h.internalError(w, r, "get primary draft", err)
			return
		}
		content = d.Content
	}

	queued := []translationTask{}
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		if err := q.CreateCVLocale(r.Context(), dbgen.CreateCVLocaleParams{CvID: cvID, Locale: req.Locale}); err != nil {
			return err
		}
		if _, err := q.CreateDraft(r.Context(), dbgen.CreateDraftParams{CvID: cvID, Locale: req.Locale, Content: content}); err != nil {
			return err
		}
		if hasVersion {
			queued, err = h.enqueueTranslations(r.Context(), tx, q, userID(r), cvID, latest.ID, cv.PrimaryLocale, []string{req.Locale})
			if err != nil {
				return err
			}
		}
		return q.TouchCV(r.Context(), cvID)
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		httpx.WriteError(w, http.StatusConflict, "LOCALE_EXISTS", "the CV already has this locale")
		return
	} else if err != nil {
		h.internalError(w, r, "add locale", err)
		return
	}
	c, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: cvID, UserID: userID(r)})
	if err != nil {
		h.internalError(w, r, "get cv", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"cv": toCV(dbgen.Cv{
			ID: c.ID, UserID: c.UserID, Title: c.Title, PrimaryLocale: c.PrimaryLocale,
			ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		}, c.Locales, c.LatestVersion),
		"tasks": queued,
	})
}

// removeLocale: DELETE /cvs/{cvId}/locales/{locale} → 204
// The locale and its draft go; saved versions keep their content in it (history).
func (h *Handlers) removeLocale(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	locale := r.PathValue("locale")
	cv, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: cvID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return
	}
	if locale == cv.PrimaryLocale {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the primary locale cannot be removed")
		return
	}
	n, err := h.q.DeleteCVLocale(r.Context(), dbgen.DeleteCVLocaleParams{CvID: cvID, Locale: locale})
	if err != nil {
		h.internalError(w, r, "delete locale", err)
		return
	}
	if n == 0 {
		httpx.WriteError(w, http.StatusNotFound, "LOCALE_NOT_FOUND", "the CV has no such locale")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// retryTranslation: POST /cvs/{cvId}/versions/{n}/translations/{locale}/retry → 202 {task}
func (h *Handlers) retryTranslation(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok {
		return
	}
	locale := r.PathValue("locale")
	cv, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: cvID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return
	}
	if !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "TRANSLATION_DISABLED", "machine translation is turned off on this instance")
		return
	}
	if h.quotaExhausted(w, r) {
		return
	}
	var queued []translationTask
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		versionID, err := q.ResetFailedTranslation(r.Context(), dbgen.ResetFailedTranslationParams{CvID: cvID, Number: n, Locale: locale})
		if err != nil {
			return err
		}
		task, err := tasks.Enqueue(r.Context(), tx, ptr(userID(r)), tasks.KindTranslate, translatePayload{
			CvID: cvID, VersionID: versionID, SourceLocale: cv.PrimaryLocale, TargetLocale: locale,
		})
		queued = []translationTask{{ID: task.ID, Locale: locale}}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusConflict, "TRANSLATION_NOT_FAILED", "only a failed translation can be retried")
		return
	} else if err != nil {
		h.internalError(w, r, "retry translation", err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"task": queued[0]})
}

// reviewTranslation: POST /cvs/{cvId}/versions/{n}/translations/{locale}/review {paths}
// → {needs_review}: what is still flagged.
func (h *Handlers) reviewTranslation(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok {
		return
	}
	var req struct {
		Paths []string `json:"paths"`
	}
	if !httpx.DecodeJSON(w, r, 65536, &req) {
		return
	}
	if req.Paths == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "paths is required")
		return
	}
	if !h.ownsCV(r.Context(), w, r, cvID) {
		return
	}
	left, err := h.q.MarkReviewed(r.Context(), dbgen.MarkReviewedParams{
		Paths: req.Paths, CvID: cvID, Number: n, Locale: r.PathValue("locale"),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		versionNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "mark reviewed", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]json.RawMessage{"needs_review": left})
}

func ptr[T any](v T) *T { return &v }
