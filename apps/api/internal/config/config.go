// Package config loads the API configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// SignupMode controls who may create an account (ADR-005).
type SignupMode string

const (
	SignupOpen      SignupMode = "open"
	SignupAllowlist SignupMode = "allowlist"
	SignupClosed    SignupMode = "closed"
)

// OAuthClient holds the credentials of one identity provider app.
type OAuthClient struct {
	ID     string
	Secret string
}

// Enabled reports whether both credentials are set.
func (c OAuthClient) Enabled() bool { return c.ID != "" && c.Secret != "" }

// DefaultSourceURL is the upstream repository, linked from every page of the web app.
const DefaultSourceURL = "https://github.com/edarbieto/cvops"

// Config holds runtime settings. Every field maps to one environment variable.
type Config struct {
	Addr            string        // CVOPS_ADDR, default ":8080"
	LogLevel        slog.Level    // CVOPS_LOG_LEVEL, default "info"
	ShutdownTimeout time.Duration // CVOPS_SHUTDOWN_TIMEOUT, default "10s"

	DatabaseURL string   // DATABASE_URL, required
	EngineURL   string   // ENGINE_URL, required: internal engine-http base URL
	PublicURL   *url.URL // PUBLIC_URL, required: the URL users open in the browser

	// SOURCE_URL, default DefaultSourceURL: where users get this instance's source code
	// (AGPL-3.0 §13). An instance running modified code must point at that code.
	SourceURL string

	SignupMode      SignupMode // SIGNUP_MODE, default "allowlist"
	SignupAllowlist []string   // SIGNUP_ALLOWLIST: comma-separated emails and/or "@domain" entries

	ArtifactsDir string        // ARTIFACTS_DIR, default "/data/artifacts": exports written by engine-worker
	ArtifactTTL  time.Duration // ARTIFACT_TTL, default "168h": how long an unused export is kept

	// TRUSTED_PROXIES: comma-separated IPs or CIDRs of reverse proxies whose
	// X-Forwarded-For is believed when telling visitors apart (per-IP rate limits).
	TrustedProxies []netip.Prefix

	// ALLOW_INDEXING, default false: let search engines index the public pages (landing,
	// About, privacy, terms). Off, robots.txt and every page ask them to stay away.
	AllowIndexing bool
	// OPERATOR_CONTACT, optional: how to reach whoever runs the instance (an email address
	// or a URL), shown on the privacy and terms pages.
	OperatorContact string

	Google OAuthClient // GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET
	GitHub OAuthClient // GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET

	// TRANSLATION_PROVIDER, "none" (default) or "openai": machine translation of saved versions
	// (ADR-008). engine-worker calls the provider; the API only enqueues.
	TranslationProvider string
	// AI_MONTHLY_TOKENS_PER_USER, default 200000; 0 disables the quota. Model tokens each
	// user may spend per calendar month on every AI operation together (ADR-014).
	AIMonthlyTokens int64
}

// TranslationEnabled reports whether saving a primary version enqueues translations.
func (c Config) TranslationEnabled() bool { return c.TranslationProvider != "none" }

// SecureCookies reports whether cookies must carry the Secure flag (HTTPS deployments).
func (c Config) SecureCookies() bool { return c.PublicURL.Scheme == "https" }

// PublicOrigin is the scheme://host[:port] browsers send in the Origin header.
func (c Config) PublicOrigin() string { return c.PublicURL.Scheme + "://" + c.PublicURL.Host }

// Load reads the configuration using the given lookup function (os.LookupEnv in production).
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(k string) string {
		v, _ := lookup(k)
		return strings.TrimSpace(v)
	}

	cfg := Config{
		Addr:                ":8080",
		LogLevel:            slog.LevelInfo,
		ShutdownTimeout:     10 * time.Second,
		SignupMode:          SignupAllowlist,
		ArtifactsDir:        "/data/artifacts",
		ArtifactTTL:         7 * 24 * time.Hour,
		TranslationProvider: "none",
		AIMonthlyTokens:     200000,
		SourceURL:           DefaultSourceURL,
		DatabaseURL:         get("DATABASE_URL"),
		EngineURL:           strings.TrimSuffix(get("ENGINE_URL"), "/"),
		Google:              OAuthClient{ID: get("GOOGLE_CLIENT_ID"), Secret: get("GOOGLE_CLIENT_SECRET")},
		GitHub:              OAuthClient{ID: get("GITHUB_CLIENT_ID"), Secret: get("GITHUB_CLIENT_SECRET")},
	}
	var errs []error

	if v := get("CVOPS_ADDR"); v != "" {
		cfg.Addr = v
	}
	if v := get("CVOPS_LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(strings.ToLower(v))); err != nil {
			errs = append(errs, fmt.Errorf("CVOPS_LOG_LEVEL: %w", err))
		}
	}
	if v := get("CVOPS_SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("CVOPS_SHUTDOWN_TIMEOUT: %w", err))
		}
		cfg.ShutdownTimeout = d
	}

	if v := get("ARTIFACTS_DIR"); v != "" {
		cfg.ArtifactsDir = v
	}
	if v := get("ARTIFACT_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("ARTIFACT_TTL must be a positive duration such as 168h, got %q", v))
		}
		cfg.ArtifactTTL = d
	}

	for _, entry := range strings.Split(get("TRUSTED_PROXIES"), ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		p, err := netip.ParsePrefix(entry)
		if err != nil {
			addr, aerr := netip.ParseAddr(entry)
			if aerr != nil {
				errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR", entry))
				continue
			}
			p = netip.PrefixFrom(addr, addr.BitLen())
		}
		cfg.TrustedProxies = append(cfg.TrustedProxies, p.Masked())
	}

	if v := get("TRANSLATION_PROVIDER"); v != "" {
		cfg.TranslationProvider = strings.ToLower(v)
	}
	if cfg.TranslationProvider != "none" && cfg.TranslationProvider != "openai" {
		errs = append(errs, fmt.Errorf("TRANSLATION_PROVIDER must be none or openai, got %q", cfg.TranslationProvider))
	}
	if v := get("AI_MONTHLY_TOKENS_PER_USER"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("AI_MONTHLY_TOKENS_PER_USER must be a number >= 0, got %q", v))
		}
		cfg.AIMonthlyTokens = n
	}

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if cfg.EngineURL == "" {
		errs = append(errs, errors.New("ENGINE_URL is required"))
	}

	if v := get("PUBLIC_URL"); v == "" {
		errs = append(errs, errors.New("PUBLIC_URL is required"))
	} else if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("PUBLIC_URL must be an absolute http(s) URL, got %q", v))
	} else {
		u.Path = strings.TrimSuffix(u.Path, "/")
		cfg.PublicURL = u
	}

	if v := get("ALLOW_INDEXING"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("ALLOW_INDEXING must be true or false, got %q", v))
		}
		cfg.AllowIndexing = b
	}
	cfg.OperatorContact = strings.TrimSpace(get("OPERATOR_CONTACT"))

	if v := get("SOURCE_URL"); v != "" {
		if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("SOURCE_URL must be an absolute http(s) URL, got %q", v))
		} else {
			cfg.SourceURL = strings.TrimSuffix(v, "/")
		}
	}

	if v := get("SIGNUP_MODE"); v != "" {
		cfg.SignupMode = SignupMode(strings.ToLower(v))
	}
	switch cfg.SignupMode {
	case SignupOpen, SignupAllowlist, SignupClosed:
	default:
		errs = append(errs, fmt.Errorf("SIGNUP_MODE must be open, allowlist or closed, got %q", cfg.SignupMode))
	}
	for _, entry := range strings.Split(get("SIGNUP_ALLOWLIST"), ",") {
		if entry = strings.ToLower(strings.TrimSpace(entry)); entry != "" {
			cfg.SignupAllowlist = append(cfg.SignupAllowlist, entry)
		}
	}

	for name, c := range map[string]OAuthClient{"GOOGLE": cfg.Google, "GITHUB": cfg.GitHub} {
		if (c.ID == "") != (c.Secret == "") {
			errs = append(errs, fmt.Errorf("%s_CLIENT_ID and %s_CLIENT_SECRET must be set together", name, name))
		}
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// FromEnv loads the configuration from the process environment.
func FromEnv() (Config, error) {
	return Load(os.LookupEnv)
}
