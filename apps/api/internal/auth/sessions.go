package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

const (
	sessionCookie = "cvops_session"
	sessionTTL    = 30 * 24 * time.Hour
	// Sliding expiry is refreshed at most this often to avoid a write per request.
	sessionTouchInterval = time.Hour
)

// User is the authenticated user attached to a request context.
type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	AvatarURL   string
	// UILocale is the interface language chosen on the account page; "" follows the browser.
	UILocale string
	// EditorView is the view a CV opens in: "yaml" or "form".
	EditorView string
	// YAMLWrap soft-wraps long lines in the YAML editor.
	YAMLWrap bool
	// DiffView shows diffs side by side ("split") or in one column ("unified").
	DiffView string
}

type ctxKey struct{}

// UserFrom returns the authenticated user, if any.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// createSession stores a new session and returns the raw token for the cookie.
func (s *Service) createSession(ctx context.Context, userID uuid.UUID, userAgent string) (string, error) {
	token := randomToken(32)
	err := s.q.CreateSession(ctx, dbgen.CreateSessionParams{
		TokenHash: hashToken(token),
		UserID:    userID,
		ExpiresAt: time.Now().Add(sessionTTL),
		UserAgent: text(userAgent),
	})
	return token, err
}

func (s *Service) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode,
	})
}

// Authenticate attaches the session user to the request context when the session
// cookie is valid. It never rejects a request; use RequireUser for that.
func (s *Service) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		hash := hashToken(c.Value)
		row, err := s.q.GetSessionUser(r.Context(), hash)
		if errors.Is(err, pgx.ErrNoRows) {
			s.clearSessionCookie(w)
			next.ServeHTTP(w, r)
			return
		}
		if err != nil {
			s.logger.ErrorContext(r.Context(), "session lookup", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
			return
		}
		if time.Since(row.SessionLastSeenAt) > sessionTouchInterval {
			if err := s.q.TouchSession(r.Context(), dbgen.TouchSessionParams{
				TokenHash: hash, ExpiresAt: time.Now().Add(sessionTTL),
			}); err != nil {
				s.logger.WarnContext(r.Context(), "session touch", "error", err)
			}
		}
		u := User{ID: row.ID, Email: row.Email, DisplayName: row.DisplayName.String, AvatarURL: row.AvatarUrl.String, UILocale: row.UiLocale.String,
			EditorView: row.EditorView, YAMLWrap: row.YamlWrap, DiffView: row.DiffView}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// RequireUser rejects requests without an authenticated user with 401 AUTH_REQUIRED.
func RequireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := UserFrom(r.Context()); !ok {
			httpx.WriteError(w, http.StatusUnauthorized, "AUTH_REQUIRED", "sign in required")
			return
		}
		next(w, r)
	}
}

// PurgeExpiredSessions deletes expired sessions; call it periodically.
func (s *Service) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	return s.q.DeleteExpiredSessions(ctx)
}
