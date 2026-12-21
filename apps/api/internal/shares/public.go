package shares

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

// retryAfter is how long visitors wait before asking again for files being generated.
const retryAfter = "3"

// failureBackoff: after a permanent export failure, visits do not queue the export again
// for this long (a hostile or broken CV would otherwise be recompiled on every poll).
const failureBackoff = 15 * time.Minute

type fileState int

const (
	fileReady fileState = iota
	fileGenerating
	fileUnavailable
)

// public wraps an unauthenticated endpoint: per-IP rate limit, and headers that keep
// shared CVs out of search engines, caches and Referer headers.
func (h *Handlers) public(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !h.opt.Limiter.Allow("share:" + h.opt.ClientIP(r).String()) {
			w.Header().Set("Retry-After", "10")
			httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many requests; try again shortly")
			return
		}
		next(w, r)
	}
}

// notFound is the single answer for unknown, disabled and malformed tokens alike.
func notFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "this link does not exist or was turned off")
}

func generating(w http.ResponseWriter) {
	w.Header().Set("Retry-After", retryAfter)
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "generating"})
}

func unavailable(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(failureBackoff.Seconds())))
	httpx.WriteError(w, http.StatusServiceUnavailable, "SHARE_UNAVAILABLE", "this CV cannot be shown right now")
}

// notReady answers for a file that is not ready.
func notReady(w http.ResponseWriter, st fileState) {
	if st == fileUnavailable {
		unavailable(w)
	} else {
		generating(w)
	}
}

// share loads the enabled link behind {token} and the version it shows now.
func (h *Handlers) share(w http.ResponseWriter, r *http.Request) (dbgen.GetPublicShareRow, bool) {
	token := r.PathValue("token")
	if len(token) != 22 {
		notFound(w)
		return dbgen.GetPublicShareRow{}, false
	}
	s, err := h.q.GetPublicShare(r.Context(), token)
	if errors.Is(err, pgx.ErrNoRows) {
		notFound(w)
		return s, false
	} else if err != nil {
		h.internalError(w, r, "get public share", err)
		return s, false
	}
	return s, true
}

// artifact returns the file of the shared version in format and its state. When it is
// missing it is queued for the owner, unless its last export failed recently. ok=false
// means an error response was written.
func (h *Handlers) artifact(w http.ResponseWriter, r *http.Request, s dbgen.GetPublicShareRow, format string) (a dbgen.Artifact, st fileState, ok bool) {
	ctx := r.Context()
	a, err := h.q.LatestArtifact(ctx, dbgen.LatestArtifactParams{
		Ttl: pgtype.Interval{Microseconds: h.opt.ArtifactTTL.Microseconds(), Valid: true}, ContentSha256: s.ContentSha256, Format: format,
	})
	if err == nil && h.fileExists(a.Path) {
		return a, fileReady, true
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		h.internalError(w, r, "find shared artifact", err)
		return a, 0, false
	}
	failed, err := h.q.RecentExportFailure(ctx, dbgen.RecentExportFailureParams{
		ContentSha256: hex.EncodeToString(s.ContentSha256), Format: format,
		Within: pgtype.Interval{Microseconds: failureBackoff.Microseconds(), Valid: true},
	})
	if err != nil {
		h.internalError(w, r, "check shared export", err)
		return a, 0, false
	} else if failed {
		return a, fileUnavailable, true
	}
	v := dbgen.ResolveShareVersionRow{ID: s.VersionID, Number: s.Number, ContentSha256: s.ContentSha256}
	if err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		return h.generate(ctx, tx, s.UserID, v, s.Locale)
	}); err != nil {
		h.internalError(w, r, "queue shared export", err)
		return a, 0, false
	}
	return a, fileGenerating, true
}

func (h *Handlers) fileExists(rel string) bool {
	info, err := os.Stat(h.path(rel))
	return err == nil && info.Mode().IsRegular()
}

func (h *Handlers) path(rel string) string {
	return filepath.Join(h.opt.ArtifactsDir, filepath.FromSlash(rel))
}

// pageCount is 1 for a single PNG, or the number of pages in a multi-page zip.
func (h *Handlers) pageCount(a dbgen.Artifact) (int, error) {
	if a.MediaType != "application/zip" {
		return 1, nil
	}
	zr, err := zip.OpenReader(h.path(a.Path))
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	return len(zr.File), nil
}

// view: GET /public/{token} → {version, locale, status: "ready", pages} or 202 generating.
// It counts one view per visitor and link every viewWindow.
func (h *Handlers) view(w http.ResponseWriter, r *http.Request) {
	s, ok := h.share(w, r)
	if !ok {
		return
	}
	if h.views.first(s.ID.String(), h.opt.ClientIP(r).String()) {
		if err := h.q.CountShareView(r.Context(), s.ID); err != nil {
			h.internalError(w, r, "count share view", err)
			return
		}
	}
	png, pngState, ok := h.artifact(w, r, s, "png")
	if !ok {
		return
	}
	_, pdfState, ok := h.artifact(w, r, s, "pdf")
	if !ok {
		return
	}
	if st := max(pngState, pdfState); st != fileReady {
		notReady(w, st)
		return
	}
	pages, err := h.pageCount(png)
	if err != nil {
		h.internalError(w, r, "count shared pages", err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ready", "version": s.Number, "locale": s.Locale, "pages": pages,
	})
}

// page: GET /public/{token}/pages/{n} → image/png of page n (1-based).
func (h *Handlers) page(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		notFound(w)
		return
	}
	s, ok := h.share(w, r)
	if !ok {
		return
	}
	a, st, ok := h.artifact(w, r, s, "png")
	if !ok {
		return
	} else if st != fileReady {
		notReady(w, st)
		return
	}
	if a.MediaType != "application/zip" {
		if n != 1 {
			notFound(w)
			return
		}
		h.serveFile(w, r, a.Path, "image/png", "")
		return
	}
	zr, err := zip.OpenReader(h.path(a.Path))
	if err != nil {
		h.internalError(w, r, "open shared pages", err)
		return
	}
	defer zr.Close()
	f, err := zr.Open(fmt.Sprintf("page-%d.png", n))
	if err != nil {
		notFound(w)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		h.internalError(w, r, "read shared page", err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, "", a.CreatedAt, bytes.NewReader(data))
}

// downloadPDF: GET /public/{token}/download → the PDF, as cv-v<n>-<locale>.pdf.
func (h *Handlers) downloadPDF(w http.ResponseWriter, r *http.Request) {
	s, ok := h.share(w, r)
	if !ok {
		return
	}
	a, st, ok := h.artifact(w, r, s, "pdf")
	if !ok {
		return
	} else if st != fileReady {
		notReady(w, st)
		return
	}
	h.serveFile(w, r, a.Path, "application/pdf", fmt.Sprintf("cv-v%d-%s.pdf", s.Number, sanitize(s.Locale)))
}

func (h *Handlers) serveFile(w http.ResponseWriter, r *http.Request, rel, mediaType, attachment string) {
	f, err := os.Open(h.path(rel))
	if errors.Is(err, os.ErrNotExist) {
		notFound(w)
		return
	} else if err != nil {
		// Not a 404: an unreadable file is the server's fault, and a visitor told the
		// link does not exist would not try again.
		h.internalError(w, r, "open shared file", err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		h.internalError(w, r, "stat shared file", err)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	if attachment != "" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+attachment+`"`)
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// sanitize keeps locale tags (letters, digits, '-') safe inside a header value.
func sanitize(s string) string {
	out := make([]rune, 0, len(s))
	for _, c := range s {
		if c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			out = append(out, c)
		}
	}
	return string(out)
}
