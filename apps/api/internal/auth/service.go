// Package auth implements sign-in with external providers and cookie sessions (ADR-005).
package auth

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbgen"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
)

const (
	flowCookie     = "cvops_oauth"
	flowCookiePath = "/api/v1/auth/"
	flowTTLSeconds = 600
)

// Error codes passed to the web app as /login?error=<code>.
var (
	errSignupNotAllowed = errors.New("signup_not_allowed")
	errEmailUnverified  = errors.New("email_unverified")
	errEmailInUse       = errors.New("email_in_use")
	errLoginFailed      = errors.New("login_failed")
)

// Service owns providers, the signup policy and sessions.
type Service struct {
	pool          *pgxpool.Pool
	q             *dbgen.Queries
	logger        *slog.Logger
	providers     map[string]Provider
	publicURL     *url.URL
	secureCookies bool
	signupMode    config.SignupMode
	allowlist     []string
}

// NewService builds the auth service. Providers are keyed by Provider.Name().
func NewService(pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger, providers ...Provider) *Service {
	s := &Service{
		pool:          pool,
		q:             dbgen.New(pool),
		logger:        logger,
		providers:     map[string]Provider{},
		publicURL:     cfg.PublicURL,
		secureCookies: cfg.SecureCookies(),
		signupMode:    cfg.SignupMode,
		allowlist:     cfg.SignupAllowlist,
	}
	for _, p := range providers {
		s.providers[p.Name()] = p
	}
	return s
}

// CallbackURL is the redirect URI to register with each provider.
func CallbackURL(publicURL *url.URL, provider string) string {
	return publicURL.String() + "/api/v1/auth/" + provider + "/callback"
}

// ProviderNames lists enabled providers in stable order.
func (s *Service) ProviderNames() []string {
	names := make([]string, 0, len(s.providers))
	for n := range s.providers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// SignupMode exposes the configured mode for the instance endpoint.
func (s *Service) SignupMode() config.SignupMode { return s.signupMode }

// flowState travels in a short-lived cookie between login and callback.
type flowState struct {
	Provider string `json:"p"`
	State    string `json:"s"`
	Verifier string `json:"v"`
	Nonce    string `json:"n"`
	ReturnTo string `json:"r"`
}

// HandleLogin: GET /api/v1/auth/{provider}/login?return_to=/path
func (s *Service) HandleLogin(w http.ResponseWriter, r *http.Request) {
	p, ok := s.providers[r.PathValue("provider")]
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "unknown provider")
		return
	}
	st := flowState{
		Provider: p.Name(),
		State:    randomToken(24),
		Verifier: oauth2.GenerateVerifier(),
		Nonce:    randomToken(24),
		ReturnTo: safeReturnTo(r.URL.Query().Get("return_to")),
	}
	raw, _ := json.Marshal(st)
	http.SetCookie(w, &http.Cookie{
		Name:     flowCookie,
		Value:    base64.RawURLEncoding.EncodeToString(raw),
		Path:     flowCookiePath,
		MaxAge:   flowTTLSeconds,
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, p.AuthURL(st.State, st.Verifier, st.Nonce), http.StatusFound)
}

// HandleCallback: GET /api/v1/auth/{provider}/callback?code=…&state=…
func (s *Service) HandleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("provider")
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: "", Path: flowCookiePath, MaxAge: -1,
		HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode})

	st, err := readFlow(r)
	p, known := s.providers[name]
	q := r.URL.Query()
	if err != nil || !known || st.Provider != name || q.Get("state") == "" ||
		subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(st.State)) != 1 {
		s.logger.WarnContext(ctx, "oauth callback rejected", "provider", name, "reason", "state")
		s.redirectError(w, r, errLoginFailed)
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		s.logger.InfoContext(ctx, "oauth callback without code", "provider", name, "error", q.Get("error"))
		s.redirectError(w, r, errLoginFailed)
		return
	}

	id, err := p.Exchange(ctx, q.Get("code"), st.Verifier, st.Nonce)
	if err != nil {
		s.logger.WarnContext(ctx, "oauth exchange failed", "provider", name, "error", err)
		s.redirectError(w, r, errLoginFailed)
		return
	}

	userID, err := s.resolveUser(ctx, name, id)
	if err != nil {
		if !errors.Is(err, errSignupNotAllowed) && !errors.Is(err, errEmailUnverified) && !errors.Is(err, errEmailInUse) {
			s.logger.ErrorContext(ctx, "resolve user", "provider", name, "error", err)
			err = errLoginFailed
		}
		s.redirectError(w, r, err)
		return
	}

	token, err := s.createSession(ctx, userID, r.UserAgent())
	if err != nil {
		s.logger.ErrorContext(ctx, "create session", "error", err)
		s.redirectError(w, r, errLoginFailed)
		return
	}
	s.setSessionCookie(w, token)
	http.Redirect(w, r, s.publicURL.String()+st.ReturnTo, http.StatusFound)
}

func readFlow(r *http.Request) (flowState, error) {
	var st flowState
	c, err := r.Cookie(flowCookie)
	if err != nil {
		return st, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(raw, &st)
	return st, err
}

func (s *Service) redirectError(w http.ResponseWriter, r *http.Request, err error) {
	http.Redirect(w, r, s.publicURL.String()+"/login?error="+url.QueryEscape(err.Error()), http.StatusFound)
}

// resolveUser finds the user for a provider identity or creates one if the signup
// policy allows it. Accounts are never linked automatically by email (ADR-005).
func (s *Service) resolveUser(ctx context.Context, provider string, id Identity) (uuid.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	existing, err := q.GetUserByIdentity(ctx, dbgen.GetUserByIdentityParams{Provider: provider, Subject: id.Subject})
	switch {
	case err == nil:
		if err := q.UpdateUserProfile(ctx, dbgen.UpdateUserProfileParams{
			ID: existing.ID, DisplayName: text(id.Name), AvatarUrl: text(id.AvatarURL),
		}); err != nil {
			return uuid.Nil, err
		}
		return existing.ID, tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, err
	}

	if !id.EmailVerified || id.Email == "" {
		return uuid.Nil, errEmailUnverified
	}
	if !signupAllowed(s.signupMode, s.allowlist, id.Email) {
		return uuid.Nil, errSignupNotAllowed
	}
	inUse, err := q.UserEmailExists(ctx, id.Email)
	if err != nil {
		return uuid.Nil, err
	}
	if inUse {
		return uuid.Nil, errEmailInUse
	}

	user, err := q.CreateUser(ctx, dbgen.CreateUserParams{
		ID: uuid.Must(uuid.NewV7()), Email: id.Email, DisplayName: text(id.Name), AvatarUrl: text(id.AvatarURL),
	})
	if err != nil {
		return uuid.Nil, err
	}
	if err := q.CreateIdentity(ctx, dbgen.CreateIdentityParams{
		ID: uuid.Must(uuid.NewV7()), UserID: user.ID, Provider: provider, Subject: id.Subject, Email: text(id.Email),
	}); err != nil {
		return uuid.Nil, err
	}
	return user.ID, tx.Commit(ctx)
}

// HandleLogout: POST /api/v1/auth/logout
func (s *Service) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.q.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			s.logger.ErrorContext(r.Context(), "delete session", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
			return
		}
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// HandleMe: GET /api/v1/me
func (s *Service) HandleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	ids, err := s.q.ListIdentitiesByUser(r.Context(), u.ID)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "list identities", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
		return
	}
	type identity struct {
		Provider string `json:"provider"`
		Email    string `json:"email,omitempty"`
	}
	out := make([]identity, 0, len(ids))
	for _, i := range ids {
		out = append(out, identity{Provider: i.Provider, Email: i.Email.String})
	}
	var uiLocale any // null follows the browser
	if u.UILocale != "" {
		uiLocale = u.UILocale
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id":           u.ID,
		"email":        u.Email,
		"display_name": u.DisplayName,
		"avatar_url":   u.AvatarURL,
		"ui_locale":    uiLocale,
		"editor_view":  u.EditorView,
		"yaml_wrap":    u.YAMLWrap,
		"identities":   out,
	})
}

// UILocales are the interface languages of the web app (ADR-012; also the CHECK on
// users.ui_locale and the web app's catalogues).
var UILocales = []string{"en", "es"}

// EditorViews are the views a CV can open in (also the CHECK on users.editor_view).
var EditorViews = []string{"yaml", "form"}

// HandleUpdateMe: PATCH /api/v1/me {ui_locale?, editor_view?, yaml_wrap?}. Fields left out
// keep their value; at least one is required. ui_locale is one of UILocales, or null to
// follow the browser; editor_view one of EditorViews; yaml_wrap a boolean.
// → 200 with the GET /me body.
func (s *Service) HandleUpdateMe(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	var req struct {
		UILocale   json.RawMessage `json:"ui_locale"`
		EditorView json.RawMessage `json:"editor_view"`
		YAMLWrap   json.RawMessage `json:"yaml_wrap"`
	}
	if !httpx.DecodeJSON(w, r, 4<<10, &req) {
		return
	}
	if len(req.UILocale) == 0 && len(req.EditorView) == 0 && len(req.YAMLWrap) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "nothing to update")
		return
	}
	if len(req.UILocale) > 0 {
		var locale *string
		if json.Unmarshal(req.UILocale, &locale) != nil {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "ui_locale must be a language code or null")
			return
		}
		if locale != nil && !slices.Contains(UILocales, *locale) {
			httpx.WriteErrorDetails(w, http.StatusUnprocessableEntity, "LOCALE_UNSUPPORTED",
				"unsupported interface language", map[string]any{"supported": UILocales})
			return
		}
		u.UILocale = ""
		if locale != nil {
			u.UILocale = *locale
		}
	}
	if len(req.EditorView) > 0 {
		var view string
		if json.Unmarshal(req.EditorView, &view) != nil || !slices.Contains(EditorViews, view) {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "editor_view must be yaml or form")
			return
		}
		u.EditorView = view
	}
	if len(req.YAMLWrap) > 0 {
		var wrap *bool // null decodes without error; it is not a boolean
		if json.Unmarshal(req.YAMLWrap, &wrap) != nil || wrap == nil {
			httpx.WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "yaml_wrap must be a boolean")
			return
		}
		u.YAMLWrap = *wrap
	}
	if err := s.q.SetUserSettings(r.Context(), dbgen.SetUserSettingsParams{
		ID: u.ID, UiLocale: text(u.UILocale), EditorView: u.EditorView, YamlWrap: u.YAMLWrap,
	}); err != nil {
		s.internalError(w, r, "set user settings", err)
		return
	}
	s.HandleMe(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
