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
	UpdatedAt       time.Time       `json:"updated_at"` // last saved: created or overwritten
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

type saveVersionRequest struct {
	Message    string `json:"message"`
	IfRevision *int64 `json:"if_revision"`
}

// decodeSaveVersion reads {message, if_revision}; false means a response was written.
func decodeSaveVersion(w http.ResponseWriter, r *http.Request) (saveVersionRequest, bool) {
	var req saveVersionRequest
	if !httpx.DecodeJSON(w, r, 8192, &req) {
		return req, false
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" || utf8.RuneCountInString(req.Message) > maxMessageRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "MESSAGE_INVALID", "message must have 1 to 500 characters")
		return req, false
	}
	if req.IfRevision == nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "if_revision is required")
		return req, false
	}
	return req, true
}

// validDraft loads the draft the client saw and validates it with the engine, outside any
// transaction (engine calls can take a while); the revision check under the row lock
// later guarantees the validated content is what gets saved. It returns the draft, its
// text in the canonical layout and the engine version; false means a response was written.
func (h *Handlers) validDraft(w http.ResponseWriter, r *http.Request, cvID uuid.UUID, ifRevision int64) (dbgen.GetDraftRow, string, string, bool) {
	d, err := h.q.GetDraft(r.Context(), dbgen.GetDraftParams{CvID: cvID, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		cvNotFound(w)
		return d, "", "", false
	} else if err != nil {
		h.internalError(w, r, "get draft", err)
		return d, "", "", false
	}
	if d.Revision != ifRevision {
		draftConflict(w, d.Revision)
		return d, "", "", false
	}
	check, err := h.engine.Validate(r.Context(), d.Content)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "rendering engine unavailable")
		return d, "", "", false
	}
	if !check.Valid {
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "CV_INVALID",
			"fix the errors in the draft before saving a version", map[string]any{"diagnostics": check.Diagnostics})
		return d, "", "", false
	}
	return d, check.Formatted(d.Content), check.EngineVersion, true
}

// nothingToSave answers 409 VERSION_NOTHING_TO_SAVE. A draft that differs from the version
// only in layout takes the formatted text first, so it is no longer dirty.
func (h *Handlers) nothingToSave(w http.ResponseWriter, r *http.Request, cvID uuid.UUID, ifRevision int64, d dbgen.GetDraftRow, content string) {
	if content == d.Content {
		httpx.WriteError(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE", "the draft has no changes since that version")
		return
	}
	var revision int64
	if !h.withLockedDraft(w, r, cvID, &ifRevision, func(q *dbgen.Queries, _ dbgen.LockDraftRow) error {
		var err error
		revision, err = q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{Content: content, CvID: cvID})
		return err
	}) {
		return
	}
	httpx.WriteErrorDetails(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE",
		"the draft differs from that version only in layout", map[string]any{"revision": revision})
}

// draftTakes gives the draft the saved text (when formatting changed it) and makes
// versionID its base. It returns the draft's revision after that.
func draftTakes(ctx context.Context, q *dbgen.Queries, cvID, versionID uuid.UUID, locked dbgen.LockDraftRow, content string) (int64, error) {
	revision := locked.Revision
	if content != locked.Content {
		var err error
		if revision, err = q.ReplaceDraftContent(ctx, dbgen.ReplaceDraftContentParams{Content: content, CvID: cvID}); err != nil {
			return 0, err
		}
	}
	if err := q.SetDraftBase(ctx, dbgen.SetDraftBaseParams{
		BaseVersionID: pgtype.UUID{Bytes: versionID, Valid: true}, CvID: cvID,
	}); err != nil {
		return 0, err
	}
	return revision, q.TouchCV(ctx, cvID)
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
	req, ok := decodeSaveVersion(w, r)
	if !ok {
		return
	}
	d, content, engineVersion, ok := h.validDraft(w, r, cvID, *req.IfRevision)
	if !ok {
		return
	}
	if !d.Dirty {
		httpx.WriteError(w, http.StatusConflict, "VERSION_NOTHING_TO_SAVE", "the draft has no changes since its base version")
		return
	}
	if d.BaseVersionID.Valid && content != d.Content {
		base, err := h.q.GetVersionContentByID(r.Context(), dbgen.GetVersionContentByIDParams{VersionID: d.BaseVersionID.Bytes, Locale: d.Locale})
		if err != nil {
			h.internalError(w, r, "get base content", err)
			return
		}
		if base.Valid && base.String == content {
			h.nothingToSave(w, r, cvID, *req.IfRevision, d, content)
			return
		}
	}

	var (
		created  dbgen.CvVersion
		revision int64
	)
	ok = h.withLockedDraft(w, r, cvID, req.IfRevision, func(q *dbgen.Queries, locked dbgen.LockDraftRow) error {
		n, err := q.NextVersionNumber(r.Context(), cvID)
		if err != nil {
			return err
		}
		if created, err = q.CreateVersion(r.Context(), dbgen.CreateVersionParams{
			ID: uuid.Must(uuid.NewV7()), CvID: cvID, Number: n, Message: req.Message,
			CommittedLocale: locked.PrimaryLocale, EngineVersion: engineVersion,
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
		revision, err = draftTakes(r.Context(), q, cvID, created.ID, locked, content)
		return err
	})
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"number": created.Number, "revision": revision})
}

// overwriteVersion: PUT /cvs/{cvId}/versions/{n} {message, if_revision}
// Replaces version n's base content with the draft and its message with message (ADR-006,
// 2026-12-21). The number, translations, job applications and share links stay: job
// applications and share links show the new content, and the translations are marked
// outdated. Refused while a machine translation of it is pending (409
// TRANSLATION_PENDING), since it may have read the old content. The draft takes the saved
// text, and n becomes its base.
func (h *Handlers) overwriteVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
	if !ok {
		return
	}
	n, ok := versionNumber(w, r)
	if !ok {
		return
	}
	req, ok := decodeSaveVersion(w, r)
	if !ok {
		return
	}
	d, content, engineVersion, ok := h.validDraft(w, r, cvID, *req.IfRevision)
	if !ok {
		return
	}
	current, err := h.q.GetVersionContent(r.Context(), dbgen.GetVersionContentParams{CvID: cvID, Number: n, Locale: d.Locale})
	if errors.Is(err, pgx.ErrNoRows) {
		versionNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get version content", err)
		return
	}
	if current.Content.Valid && current.Content.String == content {
		h.nothingToSave(w, r, cvID, *req.IfRevision, d, content)
		return
	}

	var revision int64
	ok = h.withLockedDraft(w, r, cvID, req.IfRevision, func(q *dbgen.Queries, locked dbgen.LockDraftRow) error {
		// Under the draft lock, which also serializes with deletes of the version.
		v, err := q.GetVersion(r.Context(), dbgen.GetVersionParams{CvID: cvID, Number: n})
		if errors.Is(err, pgx.ErrNoRows) {
			versionNotFound(w)
			return errRequestHandled
		} else if err != nil {
			return err
		}
		if pending, err := q.PendingTranslations(r.Context(), v.ID); err != nil {
			return err
		} else if pending > 0 {
			translationPending(w)
			return errRequestHandled
		}
		if err := q.OverwriteVersion(r.Context(), dbgen.OverwriteVersionParams{
			ID: v.ID, Message: req.Message, EngineVersion: engineVersion,
		}); err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(content))
		if err := q.OverwriteVersionBase(r.Context(), dbgen.OverwriteVersionBaseParams{
			Content: pgtype.Text{String: content, Valid: true}, ContentSha256: sum[:],
			VersionID: v.ID, Locale: locked.PrimaryLocale,
		}); err != nil {
			return err
		}
		if err := q.MarkTranslationsOutdated(r.Context(), dbgen.MarkTranslationsOutdatedParams{
			VersionID: v.ID, BaseLocale: locked.PrimaryLocale,
		}); err != nil {
			return err
		}
		revision, err = draftTakes(r.Context(), q, cvID, v.ID, locked, content)
		return err
	})
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"number": n, "revision": revision})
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
			EngineVersion: v.EngineVersion, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, Locales: v.Locales,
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
		EngineVersion: v.EngineVersion, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, Locales: v.Locales,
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
// Puts the version's base content on the workbench: the draft takes it and is tied to
// that version (its base, not a new version), so saving defaults to overwriting it.
// History is never rewritten by a restore.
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
		if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{
			BaseVersionID: pgtype.UUID{Bytes: c.VersionID, Valid: true}, NewVersion: false, CvID: cvID,
		}); err != nil {
			return err
		}
		return q.TouchCV(r.Context(), cvID)
	})
	if ok {
		h.respondDraft(w, r, cvID)
	}
}

// startNewVersion: POST /cvs/{cvId}/draft/new-version {if_revision}
// Puts the latest version's base content on the workbench for a new version: the draft
// takes it, its base becomes the latest version and saving makes a new version. A CV with
// no version is 409 NO_BASE_VERSION (its draft already makes the first one).
func (h *Handlers) startNewVersion(w http.ResponseWriter, r *http.Request) {
	cvID, ok := cvID(w, r)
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
		latest, err := q.LatestVersionID(r.Context(), cvID)
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusConflict, "NO_BASE_VERSION", "save a version first")
			return errRequestHandled
		} else if err != nil {
			return err
		}
		content, err := q.GetVersionContentByID(r.Context(), dbgen.GetVersionContentByIDParams{VersionID: latest, Locale: d.PrimaryLocale})
		if err != nil {
			return err
		}
		if content.String != d.Content {
			if _, err := q.ReplaceDraftContent(r.Context(), dbgen.ReplaceDraftContentParams{Content: content.String, CvID: cvID}); err != nil {
				return err
			}
		}
		if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{
			BaseVersionID: pgtype.UUID{Bytes: latest, Valid: true}, NewVersion: true, CvID: cvID,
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
			// The version it was tied to is gone: its work becomes a new version.
			if err := q.SetDraftBase(r.Context(), dbgen.SetDraftBaseParams{BaseVersionID: base, NewVersion: true, CvID: cvID}); err != nil {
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
