package cvs

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

// MaxImportFileBytes is the largest PDF or image the AI import reads (the engine's limit).
const MaxImportFileBytes = 5 << 20

// importMediaTypes are the files the engine reads, as http.DetectContentType names them.
var importMediaTypes = []string{"application/pdf", "image/png", "image/jpeg", "image/webp"}

// importWithAI: POST /cvs/import/ai, multipart with `file` (a PDF or an image of a CV) and
// `locale` (the base language to use when the model cannot tell). The engine reads the
// file and the model writes the YAML (ADR-014); the task's result carries it for the user
// to review and import through POST /cvs/import. The file is kept only until the task
// ends.
func (h *Handlers) importWithAI(w http.ResponseWriter, r *http.Request) {
	if !h.translation.Enabled {
		httpx.WriteError(w, http.StatusConflict, "AI_DISABLED", "AI assistance is turned off on this instance")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxImportFileBytes+64<<10)
	if err := r.ParseMultipartForm(MaxImportFileBytes + 64<<10); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is larger than 5 MB")
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "expected a multipart form with a file")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	locale := r.FormValue("locale")
	if !supportedLocale(w, locale) {
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "the form has no file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxImportFileBytes+1))
	if err != nil {
		h.internalError(w, r, "read upload", err)
		return
	}
	if len(data) > MaxImportFileBytes {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is larger than 5 MB")
		return
	}
	mediaType := http.DetectContentType(data)
	if len(data) == 0 || !slices.Contains(importMediaTypes, mediaType) {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, "FILE_UNSUPPORTED", "send a PDF, PNG, JPEG or WebP file")
		return
	}
	if h.quotaExhausted(w, r) {
		return
	}

	user, _ := auth.UserFrom(r.Context())
	// One import at a time per user: each one holds the file and calls the model.
	if n, err := h.q.CountActiveUserTasksOfKind(r.Context(), dbgen.CountActiveUserTasksOfKindParams{
		UserID: user.ID, Kind: string(tasks.KindImport),
	}); err != nil {
		h.internalError(w, r, "count imports", err)
		return
	} else if n > 0 {
		httpx.WriteError(w, http.StatusTooManyRequests, "IMPORT_IN_PROGRESS", "wait for your import in progress to finish")
		return
	}
	payload := map[string]string{
		"file": base64.StdEncoding.EncodeToString(data), "media_type": mediaType, "locale": locale,
	}
	var taskID string
	err = pgx.BeginFunc(r.Context(), h.pool, func(tx pgx.Tx) error {
		task, err := tasks.Enqueue(r.Context(), tx, &user.ID, tasks.KindImport, payload)
		taskID = task.ID.String()
		return err
	})
	if err != nil {
		h.internalError(w, r, "enqueue import", err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"task_id": taskID})
}
