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
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

// minDescriptionRunes is the shortest job description worth tailoring to.
const minDescriptionRunes = 80

// Limits of a tailoring request's lists.
const (
	maxConfirmed     = 20
	maxRequirements  = 15
	maxListItemRunes = 200
)

// tailorPayload is the payload of a tailor task (api.md "Task payloads").
type tailorPayload struct {
	CvID      uuid.UUID `json:"cv_id"`
	VersionID uuid.UUID `json:"version_id"`
	// JobDescriptionID names the job application tailored to; nil for an instruction,
	// which names the Locale to tailor instead.
	JobDescriptionID *uuid.UUID `json:"job_description_id,omitempty"`
	Locale           string     `json:"locale,omitempty"`
	Instruction      string     `json:"instruction,omitempty"`
	// Confirmed are skills the user confirms having beyond the CV; Requirements the list
	// of an earlier run, kept so the match stays comparable.
	Confirmed    []string `json:"confirmed,omitempty"`
	Requirements []string `json:"requirements,omitempty"`
}

// cleanList trims the items, drops empty ones and refuses lists or items over the limits.
func cleanList(items []string, max int) ([]string, bool) {
	out := []string{}
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > maxListItemRunes {
			return nil, false
		}
		out = append(out, s)
	}
	return out, len(out) <= max
}

// requestTailoring: POST /job-descriptions/{jdId}/tailor {confirmed?, requirements?}
// → 202 {task_id}. Adapts the version linked to the job application to its description
// with AI (ADR-014). The tailor task's result carries the YAML and the match for the user
// to review; nothing changes until applyTailoring.
func (h *Handlers) requestTailoring(w http.ResponseWriter, r *http.Request) {
	if !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "AI_DISABLED", "AI assistance is turned off on this instance")
		return
	}
	var req struct {
		Confirmed    []string `json:"confirmed"`
		Requirements []string `json:"requirements"`
	}
	if r.ContentLength != 0 && !httpx.DecodeJSON(w, r, 16384, &req) {
		return
	}
	confirmed, okConfirmed := cleanList(req.Confirmed, maxConfirmed)
	requirements, okRequirements := cleanList(req.Requirements, maxRequirements)
	if !okConfirmed || !okRequirements {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LIST_INVALID", "at most 20 confirmed skills and 15 requirements, 200 characters each")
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
	h.enqueueTailoring(w, r, tailorPayload{
		CvID: jd.CvID, VersionID: jd.CvVersionID.Bytes, JobDescriptionID: &jd.ID,
		Confirmed: confirmed, Requirements: requirements,
	})
}

// Length of a tailoring instruction, in characters.
const (
	minInstructionRunes = 3
	maxInstructionRunes = 1000
)

// requestInstructionTailoring: POST /cvs/{cvId}/versions/{n}/tailor {instruction, locale?}
// → 202 {task_id}. Adapts a saved version to the user's own instruction ("make it
// shorter"), in `locale` when the version has a finished translation in it, else in its
// base language. Reviewed and saved like a tailoring to a job application.
func (h *Handlers) requestInstructionTailoring(w http.ResponseWriter, r *http.Request) {
	if !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "AI_DISABLED", "AI assistance is turned off on this instance")
		return
	}
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok {
		return
	}
	var req struct {
		Instruction string `json:"instruction"`
		Locale      string `json:"locale"`
	}
	if !httpx.DecodeJSON(w, r, 8192, &req) {
		return
	}
	req.Instruction = strings.TrimSpace(req.Instruction)
	if l := utf8.RuneCountInString(req.Instruction); l < minInstructionRunes || l > maxInstructionRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "INSTRUCTION_INVALID", "the instruction must have 3 to 1000 characters")
		return
	}
	if req.Locale != "" && !supportedLocale(w, req.Locale) {
		return
	}
	if !h.ownsCV(r.Context(), w, r, cvID) {
		return
	}
	v, err := h.q.GetVersion(r.Context(), dbgen.GetVersionParams{CvID: cvID, Number: n})
	if errors.Is(err, pgx.ErrNoRows) {
		versionNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get version", err)
		return
	}
	h.enqueueTailoring(w, r, tailorPayload{
		CvID: cvID, VersionID: v.ID, Locale: req.Locale, Instruction: req.Instruction,
	})
}

// enqueueTailoring queues a tailor task after the quota and one-at-a-time checks and
// writes 202 {task_id}, or the error.
func (h *Handlers) enqueueTailoring(w http.ResponseWriter, r *http.Request, payload tailorPayload) {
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
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		var err error
		task, err = tasks.Enqueue(r.Context(), tx, ptr(userID(r)), tasks.KindTailor, payload)
		return err
	})
	if err != nil {
		h.internalError(w, r, "enqueue tailoring", err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"task_id": task.ID})
}

// applyTailoring: POST /cvs/{cvId}/tailorings/{taskId}/apply {if_revision, message?, translate[], overwrite_draft?}
// → 201 {number, translations: [{id, locale}], job_description}. Saves a done tailoring
// as the next version, through the draft (which must have no unsaved changes, 409
// DRAFT_DIRTY, unless overwrite_draft), machine-translates it into the languages in `translate`, and links the
// job application it was made for to the new version: in the language it had when that
// one is the base or is being translated, else in the base language.
func (h *Handlers) applyTailoring(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
		IfRevision *int64   `json:"if_revision"`
		Message    string   `json:"message"`
		Translate  []string `json:"translate"`
		// OverwriteDraft replaces the draft's unsaved changes, which the user confirmed
		// losing; without it they refuse the save (409 DRAFT_DIRTY).
		OverwriteDraft bool `json:"overwrite_draft"`
		// YAML and BaseYAML replace the result's texts with the client's canonical layout
		// of them (the editor's formatting), so the saved version and the draft opened
		// from it compare equal. Validated like the result; the user could save the same
		// through the draft.
		YAML     *string `json:"yaml"`
		BaseYAML *string `json:"base_yaml"`
	}
	if !httpx.DecodeJSON(w, r, maxBody, &req) {
		return
	}
	for _, s := range []*string{req.YAML, req.BaseYAML} {
		if s != nil && len(*s) > engine.MaxContentBytes {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "the CV is too large")
			return
		}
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

	result, ok := h.tailoredContent(w, r, cvID)
	if !ok {
		return
	}
	if req.YAML != nil && strings.TrimSpace(*req.YAML) != "" {
		result.YAML = *req.YAML
	}
	if req.BaseYAML != nil && strings.TrimSpace(*req.BaseYAML) != "" && result.BaseYAML != "" {
		result.BaseYAML = *req.BaseYAML
	}
	// The draft takes the base content; a tailored translation is stored as it is.
	content := result.YAML
	if result.translated() {
		content = result.BaseYAML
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
	if d.Dirty && !req.OverwriteDraft {
		httpx.WriteError(w, http.StatusConflict, "DRAFT_DIRTY", "save or discard the draft's changes first, or overwrite them")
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
		if result.translated() && locale == result.Locale {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the tailored language is saved as it is")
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
	// Stored in the canonical layout, like every saved text.
	content = check.Formatted(content)
	if content == d.Content {
		httpx.WriteError(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE", "the tailored CV is the same as the draft")
		return
	}
	if result.translated() {
		if result.BaseLocale != d.Locale {
			httpx.WriteError(w, http.StatusConflict, "TAILORING_UNAVAILABLE", "the CV's base language changed; tailor again")
			return
		}
		if result.YAML, ok = h.validTailoring(w, r, result.YAML); !ok {
			return
		}
	}

	var created dbgen.CvVersion
	var linked map[string]any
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
		linkedLocales := translate
		if result.translated() {
			sum := sha256.Sum256([]byte(result.YAML))
			if err := q.CreateVersionContent(r.Context(), dbgen.CreateVersionContentParams{
				VersionID: created.ID, Locale: result.Locale, Content: pgtype.Text{String: result.YAML, Valid: true},
				ContentSha256: sum[:], Origin: "machine", TranslationStatus: "done",
			}); err != nil {
				return err
			}
			linkedLocales = append(slices.Clone(translate), result.Locale)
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
		if result.jdID != uuid.Nil {
			linked, err = linkApplication(r, q, result.jdID, cvID, created, locked.PrimaryLocale, linkedLocales)
			if err != nil {
				return err
			}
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
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"number": created.Number, "translations": queued, "job_description": linked,
	})
}

// linkApplication points the job application a tailoring was made for at the new
// version. It returns {id, version, locale}, or nil when the application is gone.
func linkApplication(
	r *http.Request, q *dbgen.Queries, jdID, cvID uuid.UUID, v dbgen.CvVersion, base string, translated []string,
) (map[string]any, error) {
	jd, err := q.GetJobDescription(r.Context(), dbgen.GetJobDescriptionParams{ID: jdID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && jd.CvID != cvID) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	locale := base
	if jd.Locale.Valid && slices.Contains(translated, jd.Locale.String) {
		locale = jd.Locale.String
	}
	if err := q.LinkJobDescriptionVersion(r.Context(), dbgen.LinkJobDescriptionVersionParams{
		CvVersionID: pgtype.UUID{Bytes: v.ID, Valid: true}, Locale: pgtype.Text{String: locale, Valid: true},
		ID: jdID, UserID: userID(r), CvID: cvID,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"id": jdID, "version": v.Number, "locale": locale}, nil
}

// tailored is a done tailoring: YAML holds the content tailored, in Locale; when that is a
// translation, BaseYAML holds the base content made from it.
type tailored struct {
	YAML       string `json:"yaml"`
	Valid      bool   `json:"valid"`
	Locale     string `json:"locale"`
	BaseLocale string `json:"base_locale"`
	BaseYAML   string `json:"base_yaml"`
	jdID       uuid.UUID
}

// translated reports whether the tailoring was made on a translation.
func (t tailored) translated() bool { return t.BaseYAML != "" && t.Locale != t.BaseLocale }

// tailoredContent returns the user's done tailor task for this CV, or writes 404 (no such
// task) or 409 TAILORING_UNAVAILABLE (failed, invalid or expired).
func (h *Handlers) tailoredContent(w http.ResponseWriter, r *http.Request, cvID uuid.UUID) (tailored, bool) {
	taskID, err := uuid.Parse(r.PathValue("taskId"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "task not found")
		return tailored{}, false
	}
	t, err := h.q.GetUserTask(r.Context(), dbgen.GetUserTaskParams{ID: taskID, UserID: pgtype.UUID{Bytes: userID(r), Valid: true}})
	var payload tailorPayload
	if err == nil && t.Kind == string(tasks.KindTailor) {
		err = json.Unmarshal(t.Payload, &payload)
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (t.Kind != string(tasks.KindTailor) || payload.CvID != cvID)) {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "task not found")
		return tailored{}, false
	} else if err != nil {
		h.internalError(w, r, "get tailor task", err)
		return tailored{}, false
	}
	var result tailored
	if t.Status != "done" || json.Unmarshal(t.Result, &result) != nil || result.YAML == "" || !result.Valid {
		httpx.WriteError(w, http.StatusConflict, "TAILORING_UNAVAILABLE", "this tailoring failed, has errors or expired; tailor again")
		return tailored{}, false
	}
	if payload.JobDescriptionID != nil {
		result.jdID = *payload.JobDescriptionID
	}
	return result, true
}

func jobDescriptionNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "JOB_DESCRIPTION_NOT_FOUND", "job description not found")
}

// validTailoring checks a tailored translation with the engine and returns it in the
// canonical layout, or writes the error.
func (h *Handlers) validTailoring(w http.ResponseWriter, r *http.Request, content string) (string, bool) {
	check, err := h.engine.Validate(r.Context(), content)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
		return "", false
	}
	if !check.Valid {
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "CV_INVALID",
			"the tailored CV has errors", map[string]any{"diagnostics": check.Diagnostics})
		return "", false
	}
	return check.Formatted(content), true
}
