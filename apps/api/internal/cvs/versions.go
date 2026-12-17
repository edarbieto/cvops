package cvs

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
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
	ShareLinks      *int32          `json:"share_links,omitempty"`  // share links pinned to it; list only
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
	w http.ResponseWriter, r *http.Request, cvID uuid.UUID, ifRevision *int64,
	fn func(q *dbgen.Queries, d dbgen.LockDraftRow) error,
) bool {
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		d, err := q.LockDraft(r.Context(), dbgen.LockDraftParams{CvID: cvID, UserID: userID(r)})
		if errors.Is(err, pgx.ErrNoRows) {
			cvNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		if ifRevision != nil && *ifRevision != d.Revision {
			draftConflict(w, d.Revision)
			return errRequestHandled
		}
		return fn(q, d)
	})
	if errors.Is(err, errRequestHandled) {
		return false
	} else if err != nil {
		h.internalError(w, r, "draft transaction", err)
		return false
	}
	return true
}

func (h *Handlers) respondDraft(w http.ResponseWriter, r *http.Request, cvID uuid.UUID) {
	d, err := h.q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: cvID, UserID: userID(r)})
	if err != nil {
		h.internalError(w, r, "get draft", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toDraft(d))
}

// createVersion: POST /cvs/{cvId}/versions {message, if_revision}
// Commits the draft as the next version, in the CV's base language, in the canonical
// layout (the engine formats it while validating); the draft takes that same text and its
// base becomes the new version (ADR-006). The draft must be valid for
// the pinned engine. Translations are requested separately, per version (ADR-007).
func (h *Handlers) createVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	var req struct {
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
	if !d.Dirty {
		httpx.WriteError(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE", "the draft has no changes since its base version")
		return
	}
	check, err := h.engine.Validate(r.Context(), d.Content)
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
	content := check.Formatted(d.Content)

	// A draft that differs from its version only in layout has nothing to save: it takes
	// the formatted text, so it is no longer dirty.
	if d.BaseVersionID.Valid && content != d.Content {
		base, err := h.q.GetVersionContentByID(r.Context(), dbgen.GetVersionContentByIDParams{VersionID: d.BaseVersionID.Bytes, Locale: d.Locale})
		if err != nil {
			h.internalError(w, r, "get base content", err)
			return
		}
		if base.Valid && base.String == content {
			var revision int64
			if !h.withLockedDraft(w, r, cvID, req.IfRevision, func(q *dbgen.Queries, _ dbgen.LockDraftRow) error {
				revision, err = q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{Content: content, CvID: cvID})
				return err
			}) {
				return
			}
			httpx.WriteErrorDetails(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE",
				"the draft differs from its base version only in layout", map[string]any{"revision": revision})
			return
		}
	}

	var created dbgen.CvVersion
	revision := *req.IfRevision
	ok = h.withLockedDraft(w, r, cvID, req.IfRevision, func(q *dbgen.Queries, locked dbgen.LockDraftRow) error {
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
			ContentSha256: sum[:], Origin: "manual", TranslationStatus: "none", // reported as "base" (00009)
		}); err != nil {
			return err
		}
		if content != locked.Content {
			if revision, err = q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{Content: content, CvID: cvID}); err != nil {
				return err
			}
		}
		if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{
			BaseVersionID: pgtype.UUID{Bytes: created.ID, Valid: true}, CvID: cvID,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"number": created.Number, "revision": revision})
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
			Applications: &v.Applications, ShareLinks: &v.ShareLinks,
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
		httpx.WriteErrorDetails(w, http.StatusConflict, "CONTENT_PENDING", "this translation is not ready",
			map[string]any{"translation_status": c.TranslationStatus})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, contentJSON(r.PathValue("locale"), c))
}

// restoreVersion: POST /cvs/{cvId}/versions/{n}/restore {if_revision}
// Copies the version's base content into the draft. History is never rewritten: the
// draft keeps its base (the latest saved version), so the restore is an unsaved change.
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
		IfRevision *int64 `json:"if_revision"`
	}
	if !httpx.DecodeJSON(w, r, 4096, &req) {
		return
	}
	if req.IfRevision == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision is required")
		return
	}
	ok = h.withLockedDraft(w, r, cvID, req.IfRevision, func(q *dbgen.Queries, d dbgen.LockDraftRow) error {
		c, err := q.GetVersionContent(r.Context(), dbgen.GetVersionContentParams{CvID: cvID, Number: n, Locale: d.PrimaryLocale})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.Content.Valid) {
			versionNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		if _, err := q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{
			Content: c.Content.String, CvID: cvID,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if ok {
		h.respondDraft(w, r, cvID)
	}
}

// deleteVersion: DELETE /cvs/{cvId}/versions/{n}?force=true
// Deletes a version with its translations. Job applications sent with it keep their status
// and job description but lose the link, and share links pinned to it are deleted: without
// force=true either is 409 VERSION_IN_USE with the counts, for the client to confirm. A
// draft based on it is rebased on the newest version left. Numbers are not reused.
func (h *Handlers) deleteVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok {
		return
	}
	force := r.URL.Query().Get("force") == "true"
	err := pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := h.q.WithTx(tx)
		// Serializes with saves, restores and discards; also checks the owner.
		d, err := q.LockDraft(r.Context(), dbgen.LockDraftParams{CvID: cvID, UserID: userID(r)})
		if errors.Is(err, pgx.ErrNoRows) {
			cvNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		v, err := q.GetVersion(r.Context(), dbgen.GetVersionParams{CvID: cvID, Number: n})
		if errors.Is(err, pgx.ErrNoRows) {
			versionNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		usage, err := q.VersionUsage(r.Context(), v.ID)
		if err != nil {
			return err
		}
		if (usage.Applications > 0 || usage.ShareLinks > 0) && !force {
			httpx.WriteErrorDetails(w, http.StatusConflict, "VERSION_IN_USE",
				"job applications or share links use this version", map[string]any{
					"applications": usage.Applications, "share_links": usage.ShareLinks,
				})
			return errRequestHandled
		}
		if err := q.UnlinkVersionApplications(r.Context(), v.ID); err != nil {
			return err
		}
		if err := q.DeleteVersionShareLinks(r.Context(), v.ID); err != nil {
			return err
		}
		if err := q.DeleteVersion(r.Context(), v.ID); err != nil {
			return err
		}
		if d.BaseVersionID.Valid && d.BaseVersionID.Bytes == v.ID {
			base := pgtype.UUID{}
			if latest, err := q.LatestVersionID(r.Context(), cvID); err == nil {
				base = pgtype.UUID{Bytes: latest, Valid: true}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{BaseVersionID: base, CvID: cvID}); err != nil {
				return err
			}
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if errors.Is(err, errRequestHandled) {
		return
	} else if err != nil {
		h.internalError(w, r, "delete version", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// discardDraft: DELETE /cvs/{cvId}/draft?if_revision=N
// Resets the draft to its base version's content.
func (h *Handlers) discardDraft(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	rev, err := strconv.ParseInt(r.URL.Query().Get("if_revision"), 10, 64)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision query parameter is required")
		return
	}
	ok = h.withLockedDraft(w, r, cvID, &rev, func(q *dbgen.Queries, d dbgen.LockDraftRow) error {
		if !d.BaseVersionID.Valid {
			httpx.WriteError(w, http.StatusConflict, "NO_BASE_VERSION", "save a version before discarding changes")
			return errRequestHandled
		}
		content, err := q.GetVersionContentByID(r.Context(), dbgen.GetVersionContentByIDParams{
			VersionID: uuid.UUID(d.BaseVersionID.Bytes), Locale: d.PrimaryLocale,
		})
		if err != nil {
			return err
		}
		if _, err := q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{
			Content: content.String, CvID: cvID,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if ok {
		h.respondDraft(w, r, cvID)
	}
}
