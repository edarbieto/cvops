package httpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/db/dbtest"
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
	t      *testing.T
	h      http.Handler
	idp    *fakeProvider
	cookie map[string]*http.Cookie
}

func newHarness(t *testing.T, mode config.SignupMode, allowlist ...string) *harness {
	pool := dbtest.New(t)
	pub, _ := url.Parse(publicURL)
	cfg := config.Config{PublicURL: pub, SignupMode: mode, SignupAllowlist: allowlist}
	idp := &fakeProvider{id: auth.Identity{Subject: "42", Email: "octo@example.org", EmailVerified: true, Name: "Octo"}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(Deps{
		Logger: logger, Auth: auth.NewService(pool, cfg, logger, idp), PublicOrigin: publicURL, Version: "test",
	})
	return &harness{t: t, h: h, idp: idp, cookie: map[string]*http.Cookie{}}
}

// do sends a request carrying the cookies collected so far (a minimal cookie jar).
func (hs *harness) do(method, target string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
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
	if strings.TrimSpace(rec.Body.String()) != `{"providers":["github"],"signup_mode":"allowlist","version":"test"}` {
		t.Fatalf("instance = %s", rec.Body)
	}
}
