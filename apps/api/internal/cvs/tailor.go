package cvs

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

// minDescriptionRunes is the shortest job description worth tailoring to.
const minDescriptionRunes = 80

// tailorPayload is the payload of a tailor task (api.md "Task payloads").
type tailorPayload struct {
	CvID             uuid.UUID `json:"cv_id"`
	VersionID        uuid.UUID `json:"version_id"`
	JobDescriptionID uuid.UUID `json:"job_description_id"`
}

// requestTailoring: POST /job-descriptions/{jdId}/tailor → 202 {task_id}
// Adapts the version linked to the job application to its description with AI
// (ADR-014). The tailor task's result carries the YAML for the user to review; nothing
// changes until applyTailoring.
func (h *Handlers) requestTailoring(w http.ResponseWriter, r *http.Request) {
	if !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "AI_DISABLED", "AI assistance is turned off on this instance")
		return
	}
	jdID, err := uuid.Parse(r.PathValue("jdId"))
	if err != nil {
		jobDescriptionNotFound(w)
		return
	}
	jd, err := h.q.GetJobDescription(r.Context(), dbgen.GetJobDescriptionParams{ID: jdID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		jobDescriptionNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get job description", err)
		return
	}
	if !jd.CvVersionID.Valid {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VERSION_REQUIRED", "link a CV version to the job application first")
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(jd.Description.String)) < minDescriptionRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "DESCRIPTION_REQUIRED", "the job application needs a job description of at least 80 characters")
		return
	}
	if h.quotaExhausted(w, r) {
		return
	}
	// One tailoring at a time per user.
	if n, err := h.q.CountActiveUserTasksOfKind(r.Context(), dbgen.CountActiveUserTasksOfKindParams{
		UserID: userID(r), Kind: string(tasks.KindTailor),
	}); err != nil {
		h.internalError(w, r, "count tailorings", err)
		return
	} else if n > 0 {
		httpx.WriteError(w, http.StatusTooManyRequests, "TAILOR_IN_PROGRESS", "wait for your tailoring in progress to finish")
		return
	}
	var task dbgen.Task
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		task, err = tasks.Enqueue(r.Context(), tx, ptr(userID(r)), tasks.KindTailor, tailorPayload{
			CvID: jd.CvID, VersionID: jd.CvVersionID.Bytes, JobDescriptionID: jd.ID,
		})
		return err
	})
	if err != nil {
		h.internalError(w, r, "enqueue tailoring", err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"task_id": task.ID})
}

// applyTailoring: POST /cvs/{cvId}/tailorings/{taskId}/apply {if_revision, message?, translate[]}
// → 201 {number, translations: [{id, locale}]}. Saves a done tailoring as the next
// version, through the draft (which must have no unsaved changes, 409 DRAFT_DIRTY), and
// machine-translates it into the languages in `translate`.
func (h *Handlers) applyTailoring(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
		IfRevision *int64   `json:"if_revision"`
		Message    string   `json:"message"`
		Translate  []string `json:"translate"`
	}
	if !httpx.DecodeJSON(w, r, 8192, &req) {
		return
	}
	if req.IfRevision == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision is required")
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" {
		req.Message = "Tailored with AI"
	}
	if utf8.RuneCountInString(req.Message) > maxMessageRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "MESSAGE_INVALID", "message must have 1 to 500 characters")
		return
	}

	content, ok := h.tailoredContent(w, r, cvID)
	if !ok {
		return
	}
	d, err := h.q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: cvID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get draft", err)
		return
	}
	if d.Revision != *req.IfRevision {
		draftConflict(w, d.Revision)
		return
	}
	if d.Dirty {
		httpx.WriteError(w, http.StatusConflict, "DRAFT_DIRTY", "save or discard the draft's changes first")
		return
	}
	translate := slices.Compact(slices.Sorted(slices.Values(req.Translate)))
	for _, locale := range translate {
		if !supportedLocale(w, locale) {
			return
		}
		if locale == d.Locale {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the CV's base language cannot be a translation")
			return
		}
	}
	if len(translate) > 0 && !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "TRANSLATION_DISABLED", "machine translation is turned off on this instance")
		return
	}
	if len(translate) > 0 && h.quotaExhausted(w, r) {
		return
	}
	if content == d.Content {
		httpx.WriteError(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE", "the tailored CV is the same as the draft")
		return
	}
	check, err := h.engine.Validate(r.Context(), content)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
		return
	}
	if !check.Valid {
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "CV_INVALID",
			"the tailored CV has errors", map[string]any{"diagnostics": check.Diagnostics})
		return
	}

	var created dbgen.CvVersion
	queued := []translationTask{}
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		locked, err := q.LockDraft(r.Context(), dbgen.LockDraftParams{CvID: cvID, UserID: userID(r)})
		if err != nil {
			return err
		}
		if locked.Revision != *req.IfRevision {
			draftConflict(w, locked.Revision)
			return errRequestHandled
		}
		if _, err := q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{Content: content, CvID: cvID}); err != nil {
			return err
		}
		n, err := q.NextVersionNumber(r.Context(), cvID)
		if err != nil {
			return err
		}
		if created, err = q.CreateVersion(r.Context(), dbgen.CreateVersionParams{
			ID: uuid.Must(uuid.NewV7()), CvID: cvID, Number: n, Message: req.Message,
			CommittedLocale: locked.PrimaryLocale, EngineVersion: check.EngineVersion,
		}); err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(content))
		if err := q.CreateVersionContent(r.Context(), dbgen.CreateVersionContentParams{
			VersionID: created.ID, Locale: locked.PrimaryLocale, Content: pgtype.Text{String: content, Valid: true},
			ContentSha256: sum[:], Origin: "manual", TranslationStatus: "none",
		}); err != nil {
			return err
		}
		if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{
			BaseVersionID: pgtype.UUID{Bytes: created.ID, Valid: true}, CvID: cvID,
		}); err != nil {
			return err
		}
		for _, locale := range translate {
			if err := q.CreateTranslation(r.Context(), dbgen.CreateTranslationParams{
				VersionID: created.ID, Locale: locale, Origin: "machine", TranslationStatus: "pending",
			}); err != nil {
				return err
			}
			task, err := tasks.Enqueue(r.Context(), tx, ptr(userID(r)), tasks.KindTranslate, translatePayload{
				CvID: cvID, VersionID: created.ID, SourceLocale: locked.PrimaryLocale, TargetLocale: locale,
			})
			if err != nil {
				return err
			}
			queued = append(queued, translationTask{ID: task.ID, Locale: locale})
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if errors.Is(err, errRequestHandled) {
		return
	} else if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "apply tailoring", err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"number": created.Number, "translations": queued})
}

// tailoredContent returns the YAML of the user's done tailor task for this CV, or writes
// 404 (no such task) or 409 TAILORING_UNAVAILABLE (failed, invalid or expired).
func (h *Handlers) tailoredContent(w http.ResponseWriter, r *http.Request, cvID uuid.UUID) (string, bool) {
	taskID, err := uuid.Parse(r.PathValue("taskId"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "task not found")
		return "", false
	}
	t, err := h.q.GetUserTask(r.Context(), dbgen.GetUserTaskParams{ID: taskID, UserID: pgtype.UUID{Bytes: userID(r), Valid: true}})
	var payload tailorPayload
	if err == nil && t.Kind == string(tasks.KindTailor) {
		err = json.Unmarshal(t.Payload, &payload)
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (t.Kind != string(tasks.KindTailor) || payload.CvID != cvID)) {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "task not found")
		return "", false
	} else if err != nil {
		h.internalError(w, r, "get tailor task", err)
		return "", false
	}
	var result struct {
		YAML  string `json:"yaml"`
		Valid bool   `json:"valid"`
	}
	if t.Status != "done" || json.Unmarshal(t.Result, &result) != nil || result.YAML == "" || !result.Valid {
		httpx.WriteError(w, http.StatusConflict, "TAILORING_UNAVAILABLE", "this tailoring failed, has errors or expired; tailor again")
		return "", false
	}
	return result.YAML, true
}

func jobDescriptionNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "JOB_DESCRIPTION_NOT_FOUND", "job description not found")
}
