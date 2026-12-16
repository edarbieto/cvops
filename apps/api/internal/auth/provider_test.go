package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

// fakeGitHub serves the token endpoint and the REST endpoints the provider calls.
func fakeGitHub(t *testing.T, emailsJSON string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("code") != "good-code" || r.PostForm.Get("code_verifier") != "the-verifier" {
			http.Error(w, "bad code", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"bearer"}`))
	})
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /user", auth(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":42,"login":"octo","name":"","avatar_url":"https://avatars.example/42"}`))
	}))
	mux.HandleFunc("GET /user/emails", auth(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(emailsJSON))
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newTestGitHub(srv *httptest.Server) *githubProvider {
	g := NewGitHub("client", "secret", "http://localhost/cb").(*githubProvider)
	g.oauth.Endpoint = oauth2.Endpoint{
		AuthURL:  srv.URL + "/login/oauth/authorize",
		TokenURL: srv.URL + "/login/oauth/access_token",
	}
	g.apiBase = srv.URL
	return g
}

func TestGitHubExchangePicksPrimaryVerifiedEmail(t *testing.T) {
	srv := fakeGitHub(t, `[
		{"email":"old@example.org","primary":false,"verified":true},
		{"email":"octo@example.org","primary":true,"verified":true}
	]`)
	id, err := newTestGitHub(srv).Exchange(context.Background(), "good-code", "the-verifier", "")
	if err != nil {
		t.Fatal(err)
	}
	want := Identity{Subject: "42", Email: "octo@example.org", EmailVerified: true, Name: "octo", AvatarURL: "https://avatars.example/42"}
	if id != want {
		t.Fatalf("identity = %+v, want %+v", id, want)
	}
}

func TestGitHubExchangeUnverifiedPrimary(t *testing.T) {
	srv := fakeGitHub(t, `[{"email":"octo@example.org","primary":true,"verified":false}]`)
	id, err := newTestGitHub(srv).Exchange(context.Background(), "good-code", "the-verifier", "")
	if err != nil {
		t.Fatal(err)
	}
	if id.EmailVerified || id.Email != "" {
		t.Fatalf("unverified email must not be used: %+v", id)
	}
}

func TestGitHubExchangeBadCode(t *testing.T) {
	srv := fakeGitHub(t, `[]`)
	if _, err := newTestGitHub(srv).Exchange(context.Background(), "bad", "the-verifier", ""); err == nil {
		t.Fatal("expected error")
	}
}

func TestGitHubAuthURLUsesPKCE(t *testing.T) {
	srv := fakeGitHub(t, `[]`)
	u, err := url.Parse(newTestGitHub(srv).AuthURL("st", "the-verifier", ""))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("state") != "st" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("auth url missing state/PKCE: %s", u)
	}
	if !strings.Contains(q.Get("scope"), "user:email") {
		t.Fatalf("scope = %q", q.Get("scope"))
	}
	if q.Get("prompt") != "select_account" {
		t.Fatalf("prompt = %q, want select_account", q.Get("prompt"))
	}
}
