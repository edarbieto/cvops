package cvs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

const maxMessageRunes = 500

type versionJSON struct {
	Number          int32           `json:"number"`
	Message         string          `json:"message"`
	CommittedLocale string          `json:"committed_locale"`
	EngineVersion   string          `json:"engine_version"`
	CreatedAt       time.Time       `json:"created_at"`
	Locales         json.RawMessage `json:"locales"`
	Applications    *int32          `json:"applications,omitempty"` // job descriptions sent with it; list only
}

// errRequestHandled aborts a transaction after the handler already wrote a response.
var errRequestHandled = errors.New("response written")

func versionNumber(w http.ResponseWriter, r *http.Request) (int32, bool) {
	n, err := strconv.ParseInt(r.PathValue("n"), 10, 32)
	if err != nil || n < 1 {
		versionNotFound(w)
		return 0, false
	}
	return int32(n), true
}

func versionNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "VERSION_NOT_FOUND", "version not found")
}

func draftNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "DRAFT_NOT_FOUND", "no draft for this CV and locale")
}

func draftConflict(w http.ResponseWriter, revision int64) {
	httpx.WriteErrorDetails(w, http.StatusConflict, "DRAFT_CONFLICT",
		"the draft changed in another tab or device", map[string]any{"revision": revision})
}

// ownsCV writes 404 and returns false unless the signed-in user owns the CV.
func (h *Handlers) ownsCV(ctx context.Context, w http.ResponseWriter, r *http.Request, id uuid.UUID) bool {
	_, err := h.q.GetCV(ctx, dbgen.GetCVParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return false
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return false
	}
	return true
}

// withLockedDraft runs fn in a transaction holding the draft row lock, after checking
// ownership and, when ifRevision is set, that the client saw the current revision.
// fn returns errRequestHandled when it already wrote the response.
func (h *Handlers) withLockedDraft(
	w http.ResponseWriter, r *http.Request, cvID uuid.UUID, locale string, ifRevision *int64,
	fn func(tx pgx.Tx, q *dbgen.Queries, d dbgen.CvDraft) error,
) bool {
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		d, err := q.LockDraft(r.Context(), dbgen.LockDraftParams{CvID: cvID, Locale: locale, UserID: userID(r)})
		if errors.Is(err, pgx.ErrNoRows) {
			draftNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		if ifRevision != nil && *ifRevision != d.Revision {
			draftConflict(w, d.Revision)
			return errRequestHandled
		}
		return fn(tx, q, d)
	})
	if errors.Is(err, errRequestHandled) {
		return false
	} else if err != nil {
		h.internalError(w, r, "draft transaction", err)
		return false
	}
	return true
}

func (h *Handlers) respondDraft(w http.ResponseWriter, r *http.Request, cvID uuid.UUID, locale string) {
	d, err := h.q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: cvID, Locale: locale, UserID: userID(r)})
	if err != nil {
		h.internalError(w, r, "get draft", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toDraft(d))
}

// createVersion: POST /cvs/{cvId}/versions {locale, message, if_revision}
// Commits the draft as the next version; the draft content is untouched and its base
// becomes the new version (ADR-006). The draft must be valid for the pinned engine.
func (h *Handlers) createVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
		Locale     string `json:"locale"`
		Message    string `json:"message"`
		IfRevision *int64 `json:"if_revision"`
	}
	if !httpx.DecodeJSON(w, r, 8192, &req) {
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" || utf8.RuneCountInString(req.Message) > maxMessageRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "MESSAGE_INVALID", "message must have 1 to 500 characters")
		return
	}
	if req.IfRevision == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision is required")
		return
	}

	// Validate outside the transaction (engine calls can take a while); the revision
	// check under the row lock guarantees the validated content is what gets committed.
	d, err := h.q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: cvID, Locale: req.Locale, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		if h.ownsCV(r.Context(), w, r, cvID) {
			draftNotFound(w)
		}
		return
	} else if err != nil {
		h.internalError(w, r, "get draft", err)
		return
	}
	if d.Revision != *req.IfRevision {
		draftConflict(w, d.Revision)
		return
	}
	if !d.Dirty {
		httpx.WriteError(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE", "the draft has no changes since its base version")
		return
	}
	cv, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: cvID, UserID: userID(r)})
	if err != nil {
		h.internalError(w, r, "get cv", err)
		return
	}
	secondary := req.Locale != cv.PrimaryLocale

	// A secondary locale is checked against the primary content of the latest version,
	// which the new version carries over (ADR-007).
	var base dbgen.GetLatestVersionContentRow
	if secondary {
		base, err = h.q.GetLatestVersionContent(r.Context(), dbgen.GetLatestVersionContentParams{CvID: cvID, Locale: cv.PrimaryLocale})
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusConflict, "NO_BASE_VERSION", "save a version in the primary locale first")
			return
		} else if err != nil {
			h.internalError(w, r, "get latest version", err)
			return
		}
	}
	var check engine.ValidateResult
	if secondary {
		check, err = h.engine.ValidateLocale(r.Context(), d.Content, base.Content.String)
	} else {
		check, err = h.engine.Validate(r.Context(), d.Content)
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
		return
	}
	if !check.Valid {
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "CV_INVALID",
			"fix the errors in the draft before saving a version", map[string]any{"diagnostics": check.Diagnostics})
		return
	}
	if secondary && !check.Structure.Valid {
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "LOCALE_STRUCTURE_MISMATCH",
			"only translatable text can differ from the primary locale", map[string]any{"diagnostics": check.Structure.Diagnostics})
		return
	}
	var memory dbgen.RememberManualTranslationsParams
	if secondary {
		if memory, err = manualTranslations(cvID, req.Locale, check.Structure.Translations); err != nil {
			h.logger.ErrorContext(r.Context(), "engine translations", "error", err)
			httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
			return
		}
	}

	var created dbgen.CvVersion
	queued := []translationTask{}
	ok = h.withLockedDraft(w, r, cvID, req.Locale, req.IfRevision, func(tx pgx.Tx, q *dbgen.Queries, locked dbgen.CvDraft) error {
		if err := q.LockCVForVersion(r.Context(), cvID); err != nil {
			return err
		}
		if secondary {
			latest, err := q.GetLatestVersionContent(r.Context(), dbgen.GetLatestVersionContentParams{CvID: cvID, Locale: cv.PrimaryLocale})
			if err != nil {
				return err
			}
			if latest.ID != base.ID {
				httpx.WriteError(w, http.StatusConflict, "VERSION_CONFLICT", "a newer version was saved meanwhile; try again")
				return errRequestHandled
			}
		}
		n, err := q.NextVersionNumber(r.Context(), cvID)
		if err != nil {
			return err
		}
		if created, err = q.CreateVersion(r.Context(), dbgen.CreateVersionParams{
			ID: uuid.Must(uuid.NewV7()), CvID: cvID, Number: n, Message: req.Message,
			CommittedLocale: req.Locale, EngineVersion: check.EngineVersion,
		}); err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(locked.Content))
		if err := q.CreateVersionContent(r.Context(), dbgen.CreateVersionContentParams{
			VersionID: created.ID, Locale: req.Locale, Content: pgtype.Text{String: locked.Content, Valid: true},
			ContentSha256: sum[:], Origin: "manual", TranslationStatus: "none",
		}); err != nil {
			return err
		}
		if !secondary {
			// The other locales follow through machine translation (ADR-007).
			if queued, err = h.enqueueTranslations(r.Context(), tx, q, userID(r), cvID, created.ID, cv.PrimaryLocale, nil); err != nil {
				return err
			}
		}
		if secondary {
			// Other locales are carried over unchanged; no back-translation.
			if err := q.CarryVersionContents(r.Context(), dbgen.CarryVersionContentsParams{
				ToVersionID: created.ID, CvID: cvID, FromVersionID: base.ID, ExceptLocale: req.Locale,
			}); err != nil {
				return err
			}
			if err := q.RememberManualTranslations(r.Context(), memory); err != nil {
				return err
			}
		}
		if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{
			BaseVersionID: pgtype.UUID{Bytes: created.ID, Valid: true}, CvID: cvID, Locale: req.Locale,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"number": created.Number, "tasks": queued})
}

// manualTranslations turns the engine's changed leaves into memory rows. A source text
// used at several paths keeps one translation: the last one in document order.
func manualTranslations(cvID uuid.UUID, locale string, leaves []engine.Translation) (dbgen.RememberManualTranslationsParams, error) {
	p := dbgen.RememberManualTranslationsParams{
		CvID: cvID, Locale: locale, SourceHashes: [][]byte{}, SourceTexts: []string{}, TargetTexts: []string{},
	}
	index := map[string]int{}
	for _, t := range leaves {
		hash, err := hex.DecodeString(t.SourceHash)
		if err != nil || len(hash) != sha256.Size {
			return p, fmt.Errorf("bad source hash for %s", t.Path)
		}
		if i, seen := index[t.SourceHash]; seen {
			p.SourceTexts[i], p.TargetTexts[i] = t.SourceText, t.Text
			continue
		}
		index[t.SourceHash] = len(p.SourceHashes)
		p.SourceHashes = append(p.SourceHashes, hash)
		p.SourceTexts = append(p.SourceTexts, t.SourceText)
		p.TargetTexts = append(p.TargetTexts, t.Text)
	}
	return p, nil
}

func (h *Handlers) listVersions(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok || !h.ownsCV(r.Context(), w, r, cvID) {
		return
	}
	rows, err := h.q.ListVersions(r.Context(), cvID)
	if err != nil {
		h.internalError(w, r, "list versions", err)
		return
	}
	out := make([]versionJSON, 0, len(rows))
	for _, v := range rows {
		out = append(out, versionJSON{
			Number: v.Number, Message: v.Message, CommittedLocale: v.CommittedLocale,
			EngineVersion: v.EngineVersion, CreatedAt: v.CreatedAt, Locales: v.Locales,
			Applications: &v.Applications,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) getVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok || !h.ownsCV(r.Context(), w, r, cvID) {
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
	httpx.WriteJSON(w, http.StatusOK, versionJSON{
		Number: v.Number, Message: v.Message, CommittedLocale: v.CommittedLocale,
		EngineVersion: v.EngineVersion, CreatedAt: v.CreatedAt, Locales: v.Locales,
	})
}

func (h *Handlers) getVersionContent(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok || !h.ownsCV(r.Context(), w, r, cvID) {
		return
	}
	c, err := h.q.GetVersionContent(r.Context(), dbgen.GetVersionContentParams{CvID: cvID, Number: n, Locale: r.PathValue("locale")})
	if errors.Is(err, pgx.ErrNoRows) {
		versionNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get version content", err)
		return
	}
	if !c.Content.Valid {
		httpx.WriteErrorDetails(w, http.StatusConflict, "CONTENT_PENDING", "this locale is still being translated",
			map[string]any{"translation_status": c.TranslationStatus})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"content": c.Content.String})
}

// restoreVersion: POST /cvs/{cvId}/versions/{n}/restore {locale, if_revision}
// Copies the version's content into the draft. History is never rewritten: the draft
// keeps its base (the latest saved version), so the restore shows up as unsaved changes.
func (h *Handlers) restoreVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok {
		return
	}
	var req struct {
		Locale     string `json:"locale"`
		IfRevision *int64 `json:"if_revision"`
	}
	if !httpx.DecodeJSON(w, r, 4096, &req) {
		return
	}
	if req.IfRevision == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision is required")
		return
	}
	ok = h.withLockedDraft(w, r, cvID, req.Locale, req.IfRevision, func(_ pgx.Tx, q *dbgen.Queries, _ dbgen.CvDraft) error {
		c, err := q.GetVersionContent(r.Context(), dbgen.GetVersionContentParams{CvID: cvID, Number: n, Locale: req.Locale})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.Content.Valid) {
			versionNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		if _, err := q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{
			Content: c.Content.String, CvID: cvID, Locale: req.Locale,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if ok {
		h.respondDraft(w, r, cvID, req.Locale)
	}
}

// discardDraft: DELETE /cvs/{cvId}/drafts/{locale}?if_revision=N
// Resets the draft to its base version's content.
func (h *Handlers) discardDraft(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	locale := r.PathValue("locale")
	rev, err := strconv.ParseInt(r.URL.Query().Get("if_revision"), 10, 64)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision query parameter is required")
		return
	}
	ok = h.withLockedDraft(w, r, cvID, locale, &rev, func(_ pgx.Tx, q *dbgen.Queries, d dbgen.CvDraft) error {
		if !d.BaseVersionID.Valid {
			httpx.WriteError(w, http.StatusConflict, "NO_BASE_VERSION", "save a version before discarding changes")
			return errRequestHandled
		}
		content, err := q.GetVersionContentByID(r.Context(), dbgen.GetVersionContentByIDParams{
			VersionID: uuid.UUID(d.BaseVersionID.Bytes), Locale: locale,
		})
		if err != nil {
			return err
		}
		if _, err := q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{
			Content: content.String, CvID: cvID, Locale: locale,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if ok {
		h.respondDraft(w, r, cvID, locale)
	}
}
