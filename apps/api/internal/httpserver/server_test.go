package httpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/applications"
	"github.com/edarbieto/cvops/apps/api/internal/assets"
	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbtest"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/exports"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/preview"
	"github.com/edarbieto/cvops/apps/api/internal/ratelimit"
	"github.com/edarbieto/cvops/apps/api/internal/shares"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
)

const publicURL = "http://cvops.test"

// fakeProvider accepts code "good" and returns a fixed identity.
type fakeProvider struct {
	id        auth.Identity
	lastNonce string
}

func (f *fakeProvider) Name() string { return "github" }

func (f *fakeProvider) AuthURL(state, _, nonce string) string {
	f.lastNonce = nonce
	return "https://idp.test/authorize?state=" + url.QueryEscape(state)
}

func (f *fakeProvider) Exchange(_ context.Context, code, verifier, nonce string) (auth.Identity, error) {
	if code != "good" || verifier == "" || nonce != f.lastNonce {
		return auth.Identity{}, io.ErrUnexpectedEOF
	}
	return f.id, nil
}

type harness struct {
	t           *testing.T
	h           http.Handler
	idp         *fakeProvider
	cookie      map[string]*http.Cookie
	engineCalls atomic.Int32
	engineDown  atomic.Bool

	pool         *pgxpool.Pool
	events       *tasks.Events
	artifactsDir string
	shareLimiter *ratelimit.Limiter
}

// newTranslation configures machine translation for a harness; tests of the disabled
// mode swap it.
var newTranslation = func() cvs.Translation { return cvs.Translation{Enabled: true, MonthlyChars: 1000} }

// newShareLimiter builds the per-IP limiter of public share endpoints; tests of the limit
// itself swap it for a tight one.
var newShareLimiter = func() *ratelimit.Limiter { return ratelimit.New(1000, 1000) }

// fakeEngine answers like engine-http: typst for any content except "bad".
func (hs *harness) fakeEngine() *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hs.engineCalls.Add(1)
		if hs.engineDown.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var req struct {
			Content, Name, Locale string
			PrimaryContent        *string `json:"primary_content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/internal/validate" {
			diagnostics := []any{}
			if req.Content == "bad" {
				diagnostics = append(diagnostics, map[string]any{"severity": "error", "path": "cv", "message": "nope", "line": 1})
			}
			body := map[string]any{"valid": req.Content != "bad", "diagnostics": diagnostics, "engine_version": "9.9"}
			if req.PrimaryContent != nil && req.Content != "bad" {
				body["structure"] = fakeStructure(req.Content, *req.PrimaryContent)
			}
			_ = json.NewEncoder(w).Encode(body)
			return
		}
		if r.URL.Path == "/internal/sample" {
			_ = json.NewEncoder(w).Encode(map[string]string{"content": "cv:\n  name: " + req.Name + " (" + req.Locale + ")\n"})
			return
		}
		if req.Content == "bad" {
			_, _ = w.Write([]byte(`{"typst":null,"diagnostics":[{"severity":"error","path":"cv","message":"nope"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"typst":"#set page()","diagnostics":[]}`))
	}))
	hs.t.Cleanup(srv.Close)
	return srv
}

// fakeStructure treats the whole primary content as one translatable leaf. Content
// containing "mismatch" breaks the structure; text after "#" is ignored, so a draft can
// change without changing its translation.
func fakeStructure(content, primary string) map[string]any {
	if strings.Contains(content, "mismatch") {
		return map[string]any{"valid": false, "translations": []any{},
			"diagnostics": []any{map[string]any{"severity": "error", "path": "cv.email", "message": "must be the same"}}}
	}
	text, _, _ := strings.Cut(content, "#")
	translations := []any{}
	if text != primary {
		sum := sha256.Sum256([]byte(primary))
		translations = append(translations, map[string]any{
			"path": "cv.headline", "source_text": primary, "source_hash": hex.EncodeToString(sum[:]), "text": text,
		})
	}
	return map[string]any{"valid": true, "diagnostics": []any{}, "translations": translations}
}

func newHarness(t *testing.T, mode config.SignupMode, allowlist ...string) *harness {
	pool := dbtest.New(t)
	pub, _ := url.Parse(publicURL)
	cfg := config.Config{PublicURL: pub, SignupMode: mode, SignupAllowlist: allowlist}
	idp := &fakeProvider{id: auth.Identity{Subject: "42", Email: "octo@example.org", EmailVerified: true, Name: "Octo"}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hs := &harness{t: t, idp: idp, cookie: map[string]*http.Cookie{}, pool: pool, artifactsDir: t.TempDir(), shareLimiter: newShareLimiter()}
	eng := engine.New(hs.fakeEngine().URL)
	translation := newTranslation()
	hs.events = tasks.NewEvents(pool, logger)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go hs.events.Run(ctx)
	hs.h = NewHandler(Deps{
		Logger:       logger,
		Auth:         auth.NewService(pool, cfg, logger, idp),
		Preview:      preview.New(eng, ratelimit.New(1, 3), logger),
		CVs:          cvs.New(pool, eng, translation, logger),
		Exports:      exports.New(pool, eng, hs.events, hs.artifactsDir, 24*time.Hour, logger),
		Applications: applications.New(pool, logger),
		Shares: shares.New(pool, shares.Options{
			PublicURL: publicURL, ArtifactsDir: hs.artifactsDir, ArtifactTTL: 24 * time.Hour,
			Limiter: hs.shareLimiter, ClientIP: httpx.ClientIP([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}),
		}, logger),
		Assets:       assets.New("http://127.0.0.1:1", logger),
		PublicOrigin: publicURL,
		Translation:  translation.Enabled,
		Version:      "test",
	})
	return hs
}

// do sends a request carrying the cookies collected so far (a minimal cookie jar).
func (hs *harness) do(method, target string, header map[string]string) *httptest.ResponseRecorder {
	return hs.doBody(method, target, "", header)
}

func (hs *harness) doBody(method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for _, c := range hs.cookie {
		req.AddCookie(c)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 {
			delete(hs.cookie, c.Name)
		} else {
			hs.cookie[c.Name] = c
		}
	}
	return rec
}

// login runs the full redirect dance and returns the final redirect location.
func (hs *harness) login(code string) string {
	rec := hs.do("GET", "/api/v1/auth/github/login?return_to=/cvs", nil)
	if rec.Code != http.StatusFound {
		hs.t.Fatalf("login status = %d", rec.Code)
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	state := loc.Query().Get("state")
	rec = hs.do("GET", "/api/v1/auth/github/callback?code="+code+"&state="+url.QueryEscape(state), nil)
	if rec.Code != http.StatusFound {
		hs.t.Fatalf("callback status = %d", rec.Code)
	}
	return rec.Header().Get("Location")
}

func TestHealthz(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	rec := hs.do("GET", "/healthz", nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("healthz: %d %s", rec.Code, rec.Body)
	}
}

func TestLoginFlow(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)

	if rec := hs.do("GET", "/api/v1/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me before login = %d", rec.Code)
	}

	if loc := hs.login("good"); loc != publicURL+"/cvs" {
		t.Fatalf("redirect after login = %q", loc)
	}
	session := hs.cookie["cvops_session"]
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", session)
	}

	rec := hs.do("GET", "/api/v1/me", nil)
	var me struct {
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		Identities  []struct {
			Provider string `json:"provider"`
		} `json:"identities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	if me.Email != "octo@example.org" || me.DisplayName != "Octo" || len(me.Identities) != 1 || me.Identities[0].Provider != "github" {
		t.Fatalf("me = %+v", me)
	}

	if rec := hs.do("POST", "/api/v1/auth/logout", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("logout without Origin = %d, want 403", rec.Code)
	}
	if rec := hs.do("POST", "/api/v1/auth/logout", map[string]string{"Origin": publicURL}); rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	if rec := hs.do("GET", "/api/v1/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout = %d", rec.Code)
	}
}

func TestSecondLoginReusesUser(t *testing.T) {
	type me struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	}
	fetchMe := func(hs *harness) me {
		var m me
		if err := json.Unmarshal(hs.do("GET", "/api/v1/me", nil).Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	first := fetchMe(hs)
	hs.cookie = map[string]*http.Cookie{}
	hs.idp.id.Name = "Octo Renamed"
	hs.login("good")
	second := fetchMe(hs)
	if first.ID == "" || first.ID != second.ID || second.DisplayName != "Octo Renamed" {
		t.Fatalf("expected same user with refreshed profile: %+v then %+v", first, second)
	}
}

func TestLoginRejections(t *testing.T) {
	cases := []struct {
		name  string
		mode  config.SignupMode
		allow []string
		setup func(*harness)
		code  string
		want  string
	}{
		{"closed signup", config.SignupClosed, nil, nil, "good", "signup_not_allowed"},
		{"not in allowlist", config.SignupAllowlist, []string{"@corp.example"}, nil, "good", "signup_not_allowed"},
		{"unverified email", config.SignupOpen, nil, func(h *harness) { h.idp.id.EmailVerified = false }, "good", "email_unverified"},
		{"exchange fails", config.SignupOpen, nil, nil, "bad", "login_failed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hs := newHarness(t, c.mode, c.allow...)
			if c.setup != nil {
				c.setup(hs)
			}
			if loc := hs.login(c.code); loc != publicURL+"/login?error="+c.want {
				t.Fatalf("redirect = %q", loc)
			}
			if _, ok := hs.cookie["cvops_session"]; ok {
				t.Fatal("no session must be created")
			}
		})
	}
}

func TestCallbackStateMismatch(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.do("GET", "/api/v1/auth/github/login", nil)
	rec := hs.do("GET", "/api/v1/auth/github/callback?code=good&state=forged", nil)
	if loc := rec.Header().Get("Location"); loc != publicURL+"/login?error=login_failed" {
		t.Fatalf("redirect = %q", loc)
	}
}

func TestOpenRedirectBlocked(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	rec := hs.do("GET", "/api/v1/auth/github/login?return_to=//evil.example", nil)
	loc, _ := url.Parse(rec.Header().Get("Location"))
	rec = hs.do("GET", "/api/v1/auth/github/callback?code=good&state="+url.QueryEscape(loc.Query().Get("state")), nil)
	if got := rec.Header().Get("Location"); got != publicURL+"/" {
		t.Fatalf("redirect = %q", got)
	}
}

func TestInstance(t *testing.T) {
	hs := newHarness(t, config.SignupAllowlist)
	rec := hs.do("GET", "/api/v1/instance", nil)
	if strings.TrimSpace(rec.Body.String()) != `{"providers":["github"],"signup_mode":"allowlist","translation":{"enabled":true},"version":"test"}` {
		t.Fatalf("instance = %s", rec.Body)
	}
}

func TestPreview(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	origin := map[string]string{"Origin": publicURL}
	post := func(body string) *httptest.ResponseRecorder {
		return hs.doBody("POST", "/api/v1/render/typst", body, origin)
	}

	if rec := post(`{"content":"cv: {}","seq":1}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous preview = %d", rec.Code)
	}
	hs.login("good")

	rec := post(`{"content":"cv: {}","seq":7}`)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"diagnostics":[],"seq":7,"typst":"#set page()"}` {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	rec = post(`{"content":"bad","seq":8}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"typst":null`) {
		t.Fatalf("invalid content: %d %s", rec.Code, rec.Body)
	}

	calls := hs.engineCalls.Load()
	big := `{"content":"` + strings.Repeat("x", engine.MaxContentBytes+1) + `"}`
	if rec := post(big); rec.Code != http.StatusRequestEntityTooLarge || hs.engineCalls.Load() != calls {
		t.Fatalf("oversized: %d, engine called: %v", rec.Code, hs.engineCalls.Load() != calls)
	}
	if rec := post(`{"content":"cv: {}"}`); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("4th request in burst of 3 = %d", rec.Code)
	}
}

func TestPreviewEngineDown(t *testing.T) {
	hs := newHarness(t, config.SignupOpen)
	hs.login("good")
	hs.engineDown.Store(true)
	rec := hs.doBody("POST", "/api/v1/render/validate", `{"content":"cv: {}"}`, map[string]string{"Origin": publicURL})
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "ENGINE_UNAVAILABLE") {
		t.Fatalf("engine down: %d %s", rec.Code, rec.Body)
	}
}
