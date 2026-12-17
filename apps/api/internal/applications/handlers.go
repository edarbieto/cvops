// Package applications serves job descriptions: the jobs a user tracks, each linked to the
// exact CV version and locale sent (db-schema "job_descriptions").
package applications

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

const (
	maxNameRunes       = 200
	maxURLBytes        = 2048
	maxDescriptionByte = 50 * 1024
	maxNotesBytes      = 10 * 1024
	maxBody            = 2*(maxDescriptionByte+maxNotesBytes) + 16*1024
)

var statuses = map[string]bool{
	"saved": true, "applied": true, "interviewing": true, "offer": true, "rejected": true, "withdrawn": true,
}

// Handlers implement /api/v1/job-descriptions. Every route requires a signed-in user.
type Handlers struct {
	pool   *pgxpool.Pool
	q      *dbgen.Queries
	logger *slog.Logger
}

// New creates the handlers.
func New(pool *pgxpool.Pool, logger *slog.Logger) *Handlers {
	return &Handlers{pool: pool, q: dbgen.New(pool), logger: logger}
}

// Register mounts the routes on mux, wrapped with auth.RequireUser.
func (h *Handlers) Register(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/job-descriptions":         h.list,
		"POST /api/v1/job-descriptions":        h.create,
		"GET /api/v1/job-descriptions/{id}":    h.get,
		"PATCH /api/v1/job-descriptions/{id}":  h.update,
		"DELETE /api/v1/job-descriptions/{id}": h.delete,
	} {
		mux.HandleFunc(pattern, auth.RequireUser(fn))
	}
}

type jobJSON struct {
	ID              uuid.UUID `json:"id"`
	CvID            uuid.UUID `json:"cv_id"`
	CvTitle         string    `json:"cv_title"`
	Version         *int32    `json:"version"`
	Locale          *string   `json:"locale"`
	Company         string    `json:"company"`
	Title           string    `json:"title"`
	URL             *string   `json:"url"`
	Description     *string   `json:"description"`
	Status          string    `json:"status"`
	StatusChangedAt time.Time `json:"status_changed_at"`
	Notes           *string   `json:"notes"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func text(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func toJSON(j dbgen.GetJobDescriptionRow) jobJSON {
	var version *int32
	if j.VersionNumber.Valid {
		version = &j.VersionNumber.Int32
	}
	return jobJSON{
		ID: j.ID, CvID: j.CvID, CvTitle: j.CvTitle, Version: version, Locale: text(j.Locale),
		Company: j.Company, Title: j.Title, URL: text(j.Url), Description: text(j.Description),
		Status: j.Status, StatusChangedAt: j.StatusChangedAt, Notes: text(j.Notes),
		CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt,
	}
}

func userID(r *http.Request) uuid.UUID {
	u, _ := auth.UserFrom(r.Context())
	return u.ID
}

func notFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "JOB_DESCRIPTION_NOT_FOUND", "job description not found")
}

func (h *Handlers) internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	h.logger.ErrorContext(r.Context(), msg, "error", err)
	httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
}

// fields is the full, validated state of a job description, as stored.
type fields struct {
	CvID        uuid.UUID
	VersionID   pgtype.UUID
	Locale      pgtype.Text
	Company     string
	Title       string
	URL         pgtype.Text
	Description pgtype.Text
	Status      string
	Notes       pgtype.Text
}

// input is a create or patch body. Pointers distinguish absent fields; version is raw so
// a PATCH can tell an explicit null (unlink) from an absent field.
type input struct {
	CvID        *uuid.UUID      `json:"cv_id"`
	Version     json.RawMessage `json:"version"`
	Locale      *string         `json:"locale"`
	Company     *string         `json:"company"`
	Title       *string         `json:"title"`
	URL         *string         `json:"url"`
	Description *string         `json:"description"`
	Status      *string         `json:"status"`
	Notes       *string         `json:"notes"`
}

func optionalText(s *string, keep pgtype.Text) pgtype.Text {
	if s == nil {
		return keep
	}
	v := strings.TrimSpace(*s)
	return pgtype.Text{String: v, Valid: v != ""}
}

func validName(w http.ResponseWriter, field, v string) bool {
	if v == "" || utf8.RuneCountInString(v) > maxNameRunes {
		httpx.WriteError(w, http.StatusUnprocessableEntity, strings.ToUpper(field)+"_INVALID", field+" must have 1 to 200 characters")
		return false
	}
	return true
}

// apply merges in into cur (the stored state, or zero for a create) and validates the
// result. It writes the error response and returns false when invalid.
func (h *Handlers) apply(w http.ResponseWriter, r *http.Request, cur fields, curVersion int32, in input) (fields, bool) {
	next := cur
	if in.CvID != nil {
		next.CvID = *in.CvID
	}
	if in.Company != nil {
		next.Company = strings.TrimSpace(*in.Company)
	}
	if in.Title != nil {
		next.Title = strings.TrimSpace(*in.Title)
	}
	if in.Status != nil {
		next.Status = *in.Status
	}
	next.URL = optionalText(in.URL, cur.URL)
	next.Description = optionalText(in.Description, cur.Description)
	next.Notes = optionalText(in.Notes, cur.Notes)

	if next.CvID == uuid.Nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "cv_id is required")
		return next, false
	}
	if !validName(w, "company", next.Company) || !validName(w, "title", next.Title) {
		return next, false
	}
	if !statuses[next.Status] {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "STATUS_INVALID", "status must be one of saved, applied, interviewing, offer, rejected, withdrawn")
		return next, false
	}
	if next.URL.Valid {
		u, err := url.Parse(next.URL.String)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(next.URL.String) > maxURLBytes {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "URL_INVALID", "url must be an http or https address")
			return next, false
		}
	}
	if len(next.Description.String) > maxDescriptionByte || len(next.Notes.String) > maxNotesBytes {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "description is limited to 50 KB and notes to 10 KB")
		return next, false
	}

	// The linked version: kept unless version, locale or the CV change.
	number, locale := curVersion, next.Locale.String
	if !next.Locale.Valid {
		number = 0
	}
	if in.Locale != nil {
		locale = strings.TrimSpace(*in.Locale)
	}
	switch v := bytes.TrimSpace(in.Version); {
	case len(v) == 0:
		if in.CvID != nil && *in.CvID != cur.CvID {
			number = 0 // another CV: the old version cannot apply
		}
	case bytes.Equal(v, []byte("null")):
		number = 0
	default:
		if err := json.Unmarshal(v, &number); err != nil || number < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "version must be a version number or null")
			return next, false
		}
	}
	next.VersionID, next.Locale = pgtype.UUID{}, pgtype.Text{}
	if number > 0 {
		if locale == "" {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "locale is required with a version")
			return next, false
		}
		ver, err := h.q.ResolveVersionLocale(r.Context(), dbgen.ResolveVersionLocaleParams{
			Locale: locale, CvID: next.CvID, Number: number, UserID: userID(r),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			if h.ownsCV(w, r, next.CvID) {
				httpx.WriteError(w, http.StatusNotFound, "VERSION_NOT_FOUND", "version not found")
			}
			return next, false
		} else if err != nil {
			h.internalError(w, r, "resolve version", err)
			return next, false
		}
		if !ver.HasLocale {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "LOCALE_INVALID", "the version has no content in that locale")
			return next, false
		}
		next.VersionID = pgtype.UUID{Bytes: ver.ID, Valid: true}
		next.Locale = pgtype.Text{String: locale, Valid: true}
	} else if !h.ownsCV(w, r, next.CvID) {
		return next, false
	}
	// An application whose version was deleted may stay past saved without one.
	versionDeleted := cur.Status != "" && cur.Status != "saved" && !cur.VersionID.Valid
	if next.Status != "saved" && !next.VersionID.Valid && !versionDeleted {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VERSION_REQUIRED", "pick the CV version and locale sent before moving past saved")
		return next, false
	}
	return next, true
}

// ownsCV reports whether the CV exists for this user, answering 404 CV_NOT_FOUND if not.
func (h *Handlers) ownsCV(w http.ResponseWriter, r *http.Request, id uuid.UUID) bool {
	_, err := h.q.GetCV(r.Context(), dbgen.GetCVParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, "CV_NOT_FOUND", "CV not found")
		return false
	} else if err != nil {
		h.internalError(w, r, "get cv", err)
		return false
	}
	return true
}

func (h *Handlers) respond(w http.ResponseWriter, r *http.Request, status int, id uuid.UUID) {
	j, err := h.q.GetJobDescription(r.Context(), dbgen.GetJobDescriptionParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		notFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get job description", err)
		return
	}
	httpx.WriteJSON(w, status, toJSON(j))
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	params := dbgen.ListJobDescriptionsParams{UserID: userID(r)}
	qs := r.URL.Query()
	if v := qs.Get("cv_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "cv_id must be a UUID")
			return
		}
		params.CvID = pgtype.UUID{Bytes: id, Valid: true}
	}
	if v := qs.Get("status"); v != "" {
		if !statuses[v] {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "STATUS_INVALID", "unknown status")
			return
		}
		params.Status = pgtype.Text{String: v, Valid: true}
	}
	if v := strings.TrimSpace(qs.Get("q")); v != "" {
		// ILIKE wildcards in the search text match literally.
		v = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
		params.Q = pgtype.Text{String: v, Valid: true}
	}
	rows, err := h.q.ListJobDescriptions(r.Context(), params)
	if err != nil {
		h.internalError(w, r, "list job descriptions", err)
		return
	}
	out := make([]jobJSON, 0, len(rows))
	for _, j := range rows {
		out = append(out, toJSON(dbgen.GetJobDescriptionRow(j)))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var in input
	if !httpx.DecodeJSON(w, r, maxBody, &in) {
		return
	}
	if in.Status == nil {
		in.Status = new(string)
		*in.Status = "saved"
	}
	f, ok := h.apply(w, r, fields{}, 0, in)
	if !ok {
		return
	}
	id := uuid.Must(uuid.NewV7())
	if err := h.q.CreateJobDescription(r.Context(), dbgen.CreateJobDescriptionParams{
		ID: id, UserID: userID(r), CvID: f.CvID, CvVersionID: f.VersionID, Locale: f.Locale,
		Company: f.Company, Title: f.Title, Url: f.URL, Description: f.Description,
		Status: f.Status, Notes: f.Notes,
	}); err != nil {
		h.internalError(w, r, "create job description", err)
		return
	}
	h.respond(w, r, http.StatusCreated, id)
}

func jobID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		notFound(w)
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	if id, ok := jobID(w, r); ok {
		h.respond(w, r, http.StatusOK, id)
	}
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	var in input
	if !httpx.DecodeJSON(w, r, maxBody, &in) {
		return
	}
	cur, err := h.q.GetJobDescription(r.Context(), dbgen.GetJobDescriptionParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		notFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get job description", err)
		return
	}
	f, ok := h.apply(w, r, fields{
		CvID: cur.CvID, VersionID: cur.CvVersionID, Locale: cur.Locale, Company: cur.Company,
		Title: cur.Title, URL: cur.Url, Description: cur.Description, Status: cur.Status, Notes: cur.Notes,
	}, cur.VersionNumber.Int32, in)
	if !ok {
		return
	}
	n, err := h.q.UpdateJobDescription(r.Context(), dbgen.UpdateJobDescriptionParams{
		ID: id, UserID: userID(r), CvID: f.CvID, CvVersionID: f.VersionID, Locale: f.Locale,
		Company: f.Company, Title: f.Title, Url: f.URL, Description: f.Description,
		Status: f.Status, Notes: f.Notes,
	})
	if err != nil {
		h.internalError(w, r, "update job description", err)
		return
	} else if n == 0 {
		notFound(w)
		return
	}
	h.respond(w, r, http.StatusOK, id)
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := jobID(w, r)
	if !ok {
		return
	}
	n, err := h.q.DeleteJobDescription(r.Context(), dbgen.DeleteJobDescriptionParams{ID: id, UserID: userID(r)})
	if err != nil {
		h.internalError(w, r, "delete job description", err)
		return
	} else if n == 0 {
		notFound(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
