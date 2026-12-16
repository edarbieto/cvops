package auth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

// Identity is what a provider tells us about the person who signed in.
type Identity struct {
	Subject       string // stable provider user id
	Email         string
	EmailVerified bool
	Name          string
	AvatarURL     string
}

// Provider is one external identity provider (ADR-005).
type Provider interface {
	Name() string
	// AuthURL is where the browser is sent to sign in.
	AuthURL(state, verifier, nonce string) string
	// Exchange turns the callback code into a verified identity.
	Exchange(ctx context.Context, code, verifier, nonce string) (Identity, error)
}

// googleProvider implements OpenID Connect against Google.
type googleProvider struct {
	oauth    oauth2.Config
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
}

// NewGoogle discovers Google's OIDC configuration (network call) and builds the provider.
func NewGoogle(ctx context.Context, clientID, clientSecret, redirectURL string) (Provider, error) {
	p, err := oidc.NewProvider(ctx, "https://accounts.google.com")
	if err != nil {
		return nil, fmt.Errorf("google oidc discovery: %w", err)
	}
	return &googleProvider{
		oauth: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			Endpoint:     p.Endpoint(),
			RedirectURL:  redirectURL,
			Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		},
		provider: p,
		verifier: p.Verifier(&oidc.Config{ClientID: clientID}),
	}, nil
}

func (g *googleProvider) Name() string { return "google" }

// selectAccount makes the provider ask which of its accounts to use on every sign-in,
// instead of reusing the one picked last time: people switch accounts on shared browsers.
var selectAccount = oauth2.SetAuthURLParam("prompt", "select_account")

func (g *googleProvider) AuthURL(state, verifier, nonce string) string {
	return g.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce), selectAccount)
}

func (g *googleProvider) Exchange(ctx context.Context, code, verifier, nonce string) (Identity, error) {
	tok, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("google token exchange: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return Identity{}, errors.New("google: no id_token in token response")
	}
	idt, err := g.verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("google: verify id_token: %w", err)
	}
	if idt.Nonce != nonce {
		return Identity{}, errors.New("google: nonce mismatch")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := idt.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("google: claims: %w", err)
	}
	// Some accounts (Google Workspace, depending on the organisation) get an ID token
	// without the profile claims; the userinfo endpoint still has them. Best effort: a
	// failure here costs the photo, not the sign-in.
	if claims.Picture == "" || claims.Name == "" {
		if info, err := g.provider.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil && info.Subject == idt.Subject {
			var profile struct {
				Name    string `json:"name"`
				Picture string `json:"picture"`
			}
			if info.Claims(&profile) == nil {
				claims.Name = cmp.Or(claims.Name, profile.Name)
				claims.Picture = cmp.Or(claims.Picture, profile.Picture)
			}
		}
	}
	return Identity{
		Subject:       idt.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
		AvatarURL:     claims.Picture,
	}, nil
}

// githubProvider implements GitHub sign-in. GitHub has no OIDC for user login: it is
// OAuth2 plus the REST API for the profile and verified emails.
type githubProvider struct {
	oauth   oauth2.Config
	apiBase string
}

// NewGitHub builds the GitHub provider.
func NewGitHub(clientID, clientSecret, redirectURL string) Provider {
	return &githubProvider{
		oauth: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			Endpoint:     github.Endpoint,
			RedirectURL:  redirectURL,
			Scopes:       []string{"read:user", "user:email"},
		},
		apiBase: "https://api.github.com",
	}
}

func (g *githubProvider) Name() string { return "github" }

func (g *githubProvider) AuthURL(state, verifier, _ string) string {
	return g.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), selectAccount)
}

func (g *githubProvider) Exchange(ctx context.Context, code, verifier, _ string) (Identity, error) {
	tok, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("github token exchange: %w", err)
	}
	client := g.oauth.Client(ctx, tok)

	var user struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := g.get(ctx, client, "/user", &user); err != nil {
		return Identity{}, err
	}
	if user.ID == 0 {
		return Identity{}, errors.New("github: user without id")
	}

	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := g.get(ctx, client, "/user/emails", &emails); err != nil {
		return Identity{}, err
	}

	id := Identity{Subject: strconv.FormatInt(user.ID, 10), Name: user.Name, AvatarURL: user.AvatarURL}
	if id.Name == "" {
		id.Name = user.Login
	}
	for _, e := range emails {
		if e.Primary && e.Verified {
			id.Email, id.EmailVerified = e.Email, true
			break
		}
	}
	return id, nil
}

func (g *githubProvider) get(ctx context.Context, client *http.Client, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.apiBase+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("github %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github %s: status %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("github %s: decode: %w", path, err)
	}
	return nil
}
