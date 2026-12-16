// Package exports serves export requests, task status (polling and SSE) and artifact
// downloads. Rendering happens in engine-worker (ADR-003); artifacts are shared by
// identical content, so a user reaches an artifact only through their own tasks.
package exports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

// HeartbeatInterval keeps idle SSE connections open through proxies.
var HeartbeatInterval = 15 * time.Second

var formats = map[string]string{
	"pdf": "pdf", "png": "png", "typst": "typ", "markdown": "md", "html": "html",
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Handlers implement /api/v1/exports, /api/v1/tasks and /api/v1/artifacts.
type Handlers struct {
	pool         *pgxpool.Pool
	q            *dbgen.Queries
	engine       *engine.Client
	events       *tasks.Events
	artifactsDir string
	ttl          time.Duration
	logger       *slog.Logger
}

// New creates the handlers.
func New(pool *pgxpool.Pool, e *engine.Client, events *tasks.Events, artifactsDir string, ttl time.Duration, logger *slog.Logger) *Handlers {
	return &Handlers{
		pool: pool, q: dbgen.New(pool), engine: e, events: events,
		artifactsDir: artifactsDir, ttl: ttl, logger: logger,
	}
}

// Register mounts the routes on mux, wrapped with auth.RequireUser.
func (h *Handlers) Register(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"POST /api/v1/exports":               h.create,
		"GET /api/v1/tasks/events":           h.stream,
		"GET /api/v1/tasks/{taskId}":         h.getTask,
		"GET /api/v1/artifacts/{artifactId}": h.download,
	} {
		mux.HandleFunc(pattern, auth.RequireUser(fn))
	}
}

func userID(r *http.Request) uuid.UUID {
	u, _ := auth.UserFrom(r.Context())
	return u.ID
}

func (h *Handlers) internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	h.logger.ErrorContext(r.Context(), msg, "error", err)
	httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
}

type exportRequest struct {
	CvID    uuid.UUID       `json:"cv_id"`
	Version json.RawMessage `json:"version"` // a number, or "draft"
	Locale  string          `json:"locale"`
	Format  string          `json:"format"`
}

// contentRef is the task payload's pointer to the YAML (api.md "Task payloads").
type contentRef struct {
	VersionID *uuid.UUID `json:"version_id,omitempty"`
	Locale    string     `json:"locale,omitempty"`
	Draft     *draftRef  `json:"draft,omitempty"`
}

type draftRef struct {
	CvID   uuid.UUID `json:"cv_id"`
	Locale string    `json:"locale"`
}

type exportPayload struct {
	UserID        uuid.UUID  `json:"user_id"`
	ContentSha256 string     `json:"content_sha256"`
	ContentRef    contentRef `json:"content_ref"`
	Format        string     `json:"format"`
	Filename      string     `json:"filename"`
}

// create: POST /exports {cv_id, version: n|"draft", locale, format}
// → 200 {task_id, artifact} when an identical export is cached, else 202 {task_id}.
// MaxActiveTasks is how many exports one user may have queued or running at once.
const MaxActiveTasks = 5

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	if !httpx.DecodeJSON(w, r, 4096, &req) {
		return
	}
	ext, ok := formats[req.Format]
	if !ok {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "FORMAT_INVALID", "format must be pdf, png, typst, markdown or html")
		return
	}
	ctx, user := r.Context(), userID(r)

	var (
		title, content, label string
		ref                   contentRef
	)
	if string(req.Version) == `"draft"` {
		d, err := h.q.GetOwnedDraftContent(ctx, dbgen.GetOwnedDraftContentParams{CvID: req.CvID, UserID: user, Locale: req.Locale})
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "DRAFT_NOT_FOUND", "the CV has no draft in that language")
			return
		} else if err != nil {
			h.internalError(w, r, "get draft", err)
			return
		}
		title, content, label = d.Title, d.Content, "draft"
		ref = contentRef{Draft: &draftRef{CvID: req.CvID, Locale: req.Locale}}
	} else {
		var n int32
		if err := json.Unmarshal(req.Version, &n); err != nil || n < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", `version must be a positive number or "draft"`)
			return
		}
		v, err := h.q.GetOwnedVersionContent(ctx, dbgen.GetOwnedVersionContentParams{CvID: req.CvID, UserID: user, Number: n, Locale: req.Locale})
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "VERSION_NOT_FOUND", "version not found")
			return
		} else if err != nil {
			h.internalError(w, r, "get version content", err)
			return
		}
		if !v.Content.Valid {
			httpx.WriteError(w, http.StatusConflict, "CONTENT_PENDING", "this translation is not ready")
			return
		}
		title, content, label = v.Title, v.Content.String, fmt.Sprintf("v%d", n)
		ref = contentRef{VersionID: &v.VersionID, Locale: req.Locale}
	}

	// Validating here gives the user diagnostics now instead of a failed task later, and
	// tells us the engine version that keys the artifact cache.
	check, err := h.engine.Validate(ctx, content)
	switch {
	case errors.Is(err, engine.ErrContentTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "YAML exceeds 256 KB")
		return
	case err != nil:
		h.logger.WarnContext(ctx, "engine validate", "error", err)
		httpx.WriteError(w, http.StatusBadGateway, "ENGINE_UNAVAILABLE", "the rendering engine did not respond")
		return
	case !check.Valid:
		httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "CV_INVALID", "the CV has errors",
			map[string]any{"diagnostics": check.Diagnostics})
		return
	}

	sum := sha256.Sum256([]byte(content))
	payload := exportPayload{
		UserID: user, ContentSha256: hex.EncodeToString(sum[:]), ContentRef: ref, Format: req.Format,
		Filename: filename(title, label, req.Locale, ext),
	}

	if a, err := h.q.ReuseArtifact(ctx, dbgen.ReuseArtifactParams{
		Ttl: pgtype.Interval{Microseconds: h.ttl.Microseconds(), Valid: true}, ContentSha256: sum[:],
		Format: req.Format, EngineVersion: check.EngineVersion,
	}); err == nil && h.fileExists(a.Path) {
		h.respondCached(w, r, user, payload, a)
		return
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		h.internalError(w, r, "reuse artifact", err)
		return
	}

	// One account cannot fill the shared queue: the worker renders one task at a time.
	if n, err := h.q.CountActiveUserTasks(ctx, user); err != nil {
		h.internalError(w, r, "count tasks", err)
		return
	} else if n >= MaxActiveTasks {
		httpx.WriteError(w, http.StatusTooManyRequests, "TOO_MANY_TASKS", "wait for your exports in progress to finish")
		return
	}

	var task dbgen.Task
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		task, err = tasks.Enqueue(ctx, tx, &user, tasks.KindExport, payload)
		return err
	})
	if err != nil {
		h.internalError(w, r, "enqueue export", err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"task_id": task.ID})
}

func (h *Handlers) respondCached(w http.ResponseWriter, r *http.Request, user uuid.UUID, payload exportPayload, a dbgen.Artifact) {
	body, err := json.Marshal(payload)
	if err != nil {
		h.internalError(w, r, "encode payload", err)
		return
	}
	result, _ := json.Marshal(map[string]string{"artifact_id": a.ID.String()})
	task, err := h.q.CreateDoneTask(r.Context(), dbgen.CreateDoneTaskParams{
		ID: uuid.Must(uuid.NewV7()), UserID: pgtype.UUID{Bytes: user, Valid: true},
		Kind: string(tasks.KindExport), Payload: body, Result: result,
	})
	if err != nil {
		h.internalError(w, r, "record cached export", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"task_id":  task.ID,
		"artifact": artifactJSON(a.ID, a.Format, a.MediaType, a.SizeBytes, payload.Filename),
	})
}

func (h *Handlers) fileExists(rel string) bool {
	info, err := os.Stat(filepath.Join(h.artifactsDir, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

// filename builds "<title>-<v3|draft>-<locale>.<ext>" from safe characters only.
func filename(title, label, locale, ext string) string {
	base := strings.Trim(unsafeName.ReplaceAllString(title, "-"), "-.")
	if base == "" {
		base = "cv"
	}
	if len(base) > 80 {
		base = base[:80]
	}
	return fmt.Sprintf("%s-%s-%s.%s", base, label, locale, ext)
}

func artifactJSON(id uuid.UUID, format, mediaType string, size int64, name string) map[string]any {
	return map[string]any{
		"id": id, "format": format, "media_type": mediaType, "size_bytes": size, "filename": name,
		"download_url": "/api/v1/artifacts/" + id.String(),
	}
}

// taskJSON is the shape of GET /tasks/{id} and of SSE event data.
func taskJSON(t dbgen.Task) map[string]any {
	out := map[string]any{"id": t.ID, "kind": t.Kind, "status": t.Status, "attempts": t.Attempts}
	if t.Error.Valid && t.Status == "failed" {
		out["error"] = t.Error.String
	}
	if len(t.Result) > 0 {
		var result map[string]any
		if json.Unmarshal(t.Result, &result) == nil {
			out["result"] = result
			if id, ok := result["artifact_id"].(string); ok {
				out["download_url"] = "/api/v1/artifacts/" + id
			}
		}
	}
	return out
}

func taskNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "task not found")
}

// getTask: GET /tasks/{taskId}
func (h *Handlers) getTask(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("taskId"))
	if err != nil {
		taskNotFound(w)
		return
	}
	t, err := h.q.GetUserTask(r.Context(), dbgen.GetUserTaskParams{ID: id, UserID: pgtype.UUID{Bytes: userID(r), Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		taskNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get task", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, taskJSON(t))
}

// stream: GET /tasks/events — SSE of the user's finished tasks.
func (h *Handlers) stream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	events, cancel := h.events.Subscribe(userID(r))
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil || rc.Flush() != nil {
		return
	}

	heartbeat := time.NewTicker(HeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		case t := <-events:
			name := "task.completed"
			if t.Status == "failed" {
				name = "task.failed"
			}
			data, _ := json.Marshal(taskJSON(t))
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data); err != nil {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}

func artifactNotFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "artifact not found or expired")
}

// download: GET /artifacts/{artifactId}
func (h *Handlers) download(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("artifactId"))
	if err != nil {
		artifactNotFound(w)
		return
	}
	a, err := h.q.GetUserArtifact(r.Context(), dbgen.GetUserArtifactParams{ID: id, UserID: userID(r)})
	if errors.Is(err, pgx.ErrNoRows) {
		artifactNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "get artifact", err)
		return
	}
	f, err := os.Open(filepath.Join(h.artifactsDir, filepath.FromSlash(a.Path)))
	if errors.Is(err, os.ErrNotExist) {
		artifactNotFound(w)
		return
	} else if err != nil {
		h.internalError(w, r, "open artifact", err)
		return
	}
	defer f.Close()

	name := a.Filename
	if name == "" {
		name = "cv." + formats[a.Format]
	}
	if a.MediaType == "application/zip" {
		name = strings.TrimSuffix(name, filepath.Ext(name)) + ".zip"
	}
	w.Header().Set("Content-Type", a.MediaType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", a.CreatedAt, f)
}

// EnqueueVersionExport queues an export of one locale of a version on behalf of user,
// unless an identical export is already queued or running. contentSHA is the content's
// SHA-256. Used for share links, whose files are generated ahead of visits.
func EnqueueVersionExport(ctx context.Context, tx pgx.Tx, user, versionID uuid.UUID, locale string, number int32, contentSHA []byte, format string) error {
	sha := hex.EncodeToString(contentSHA)
	q := dbgen.New(tx)
	busy, err := q.ActiveExportExists(ctx, dbgen.ActiveExportExistsParams{ContentSha256: sha, Format: format})
	if err != nil || busy {
		return err
	}
	_, err = tasks.Enqueue(ctx, tx, &user, tasks.KindExport, exportPayload{
		UserID: user, ContentSha256: sha, Format: format,
		ContentRef: contentRef{VersionID: &versionID, Locale: locale},
		Filename:   filename("cv", fmt.Sprintf("v%d", number), locale, formats[format]),
	})
	return err
}
