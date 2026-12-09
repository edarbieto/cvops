package auth

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

var unsafeName = regexp.MustCompile(`[^a-z0-9]+`)

// cvFolder names a CV's folder in the export: a slug of its title plus the start of its id.
func cvFolder(id uuid.UUID, title string) string {
	slug := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	short := id.String()[:8]
	if slug == "" {
		return "cvs/" + short
	}
	return "cvs/" + slug + "-" + short
}

// HandleExport: GET /api/v1/me/export. A ZIP of everything the account holds:
// account.json (user, identities, job applications) and, per CV, cv.json (metadata,
// versions, share links), draft.yaml and v<n>.<locale>.yaml for each saved content.
func (s *Service) HandleExport(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	ctx := r.Context()
	// One snapshot for the whole archive.
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.internalError(w, r, "begin export", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	account, err := q.ExportAccount(ctx, u.ID)
	if err != nil {
		s.internalError(w, r, "export account", err)
		return
	}
	cvs, err := q.ExportCVs(ctx, u.ID)
	if err != nil {
		s.internalError(w, r, "export cvs", err)
		return
	}
	contents, err := q.ExportVersionContents(ctx, u.ID)
	if err != nil {
		s.internalError(w, r, "export contents", err)
		return
	}

	now := time.Now().UTC()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cvops-export-%s.zip"`, now.Format("2006-01-02")))
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	type file struct {
		name string
		body []byte
	}
	files := []file{{"account.json", indent(account)}}
	folders := make(map[uuid.UUID]string, len(cvs))
	for _, c := range cvs {
		folders[c.ID] = cvFolder(c.ID, c.Title)
		files = append(files, file{folders[c.ID] + "/cv.json", indent(c.Meta)})
		if c.Draft.Valid {
			files = append(files, file{folders[c.ID] + "/draft.yaml", []byte(c.Draft.String)})
		}
	}
	for _, c := range contents {
		name := fmt.Sprintf("%s/v%d.%s.yaml", folders[c.CvID], c.Number, c.Locale)
		files = append(files, file{name, []byte(c.Content)})
	}
	for _, f := range files {
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: now})
		if err == nil {
			_, err = fw.Write(f.body)
		}
		if err != nil {
			// Headers are sent: the client sees a truncated archive.
			s.logger.ErrorContext(ctx, "write export", "error", err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		s.logger.ErrorContext(ctx, "close export", "error", err)
	}
}

func indent(raw []byte) []byte {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return raw
	}
	return append(out, '\n')
}

// HandleDeleteAccount: DELETE /api/v1/me {confirm}. confirm must be the account's email
// (case-insensitive), so a stray request cannot delete it. Deletes the user and,
// by cascade, everything they own; generated files only they used expire at once.
// → 204 and the session cookie is cleared.
func (s *Service) HandleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	var req struct {
		Confirm string `json:"confirm"`
	}
	if !httpx.DecodeJSON(w, r, 4<<10, &req) {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.Confirm), u.Email) {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "CONFIRMATION_INVALID",
			"type the account's email to confirm")
		return
	}
	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.internalError(w, r, "begin delete account", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if err := q.ExpireUserArtifacts(ctx, pgtype.UUID{Bytes: u.ID, Valid: true}); err != nil {
		s.internalError(w, r, "expire artifacts", err)
		return
	}
	if _, err := q.DeleteUser(ctx, u.ID); err != nil {
		s.internalError(w, r, "delete user", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.internalError(w, r, "commit delete account", err)
		return
	}
	s.logger.InfoContext(ctx, "account deleted", "user_id", u.ID)
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) internalError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	s.logger.ErrorContext(r.Context(), msg, "error", err)
	httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
}
