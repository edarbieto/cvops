package config

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func lookupFrom(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func required(extra map[string]string) map[string]string {
	m := map[string]string{
		"DATABASE_URL": "postgres://localhost/cvops",
		"ENGINE_URL":   "http://engine:8000/",
		"PUBLIC_URL":   "http://localhost:5173/",
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(lookupFrom(required(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" || cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 10*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.SignupMode != SignupAllowlist {
		t.Fatalf("signup mode default = %q, want allowlist", cfg.SignupMode)
	}
	if cfg.PublicOrigin() != "http://localhost:5173" || cfg.SecureCookies() {
		t.Fatalf("origin = %q secure = %v", cfg.PublicOrigin(), cfg.SecureCookies())
	}
	if cfg.EngineURL != "http://engine:8000" {
		t.Fatalf("engine url = %q", cfg.EngineURL)
	}
	if cfg.Google.Enabled() || cfg.GitHub.Enabled() {
		t.Fatal("providers must be disabled without credentials")
	}
	if cfg.ArtifactsDir != "/data/artifacts" || cfg.ArtifactTTL != 168*time.Hour {
		t.Fatalf("artifacts: %q %v", cfg.ArtifactsDir, cfg.ArtifactTTL)
	}
	if cfg.SourceURL != DefaultSourceURL {
		t.Fatalf("source url = %q", cfg.SourceURL)
	}
	if cfg.AllowIndexing || cfg.OperatorContact != "" {
		t.Fatalf("indexing %v contact %q", cfg.AllowIndexing, cfg.OperatorContact)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(lookupFrom(required(map[string]string{
		"CVOPS_ADDR":             "127.0.0.1:9000",
		"CVOPS_LOG_LEVEL":        "DEBUG",
		"CVOPS_SHUTDOWN_TIMEOUT": "3s",
		"PUBLIC_URL":             "https://cv.example.org",
		"SIGNUP_MODE":            "Open",
		"SIGNUP_ALLOWLIST":       " Me@Example.org , @corp.example ,",
		"GITHUB_CLIENT_ID":       "id",
		"GITHUB_CLIENT_SECRET":   "secret",
		"ARTIFACTS_DIR":          "/tmp/a",
		"ARTIFACT_TTL":           "24h",
		"TRUSTED_PROXIES":        " 172.16.0.0/12, 10.0.0.7 ,::1",
		"SOURCE_URL":             "https://git.example.org/me/cvops-fork/",
		"ALLOW_INDEXING":         "true",
		"OPERATOR_CONTACT":       " admin@example.org ",
	})))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:9000" || cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 3*time.Second {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.SignupMode != SignupOpen || strings.Join(cfg.SignupAllowlist, "|") != "me@example.org|@corp.example" {
		t.Fatalf("signup: %q %q", cfg.SignupMode, cfg.SignupAllowlist)
	}
	if cfg.ArtifactsDir != "/tmp/a" || cfg.ArtifactTTL != 24*time.Hour {
		t.Fatalf("artifacts: %q %v", cfg.ArtifactsDir, cfg.ArtifactTTL)
	}
	if fmt.Sprint(cfg.TrustedProxies) != "[172.16.0.0/12 10.0.0.7/32 ::1/128]" {
		t.Fatalf("trusted proxies: %v", cfg.TrustedProxies)
	}
	if cfg.SourceURL != "https://git.example.org/me/cvops-fork" {
		t.Fatalf("source url = %q", cfg.SourceURL)
	}
	if !cfg.AllowIndexing || cfg.OperatorContact != "admin@example.org" {
		t.Fatalf("indexing %v contact %q", cfg.AllowIndexing, cfg.OperatorContact)
	}
	if !cfg.SecureCookies() || !cfg.GitHub.Enabled() || cfg.Google.Enabled() {
		t.Fatalf("secure=%v github=%v google=%v", cfg.SecureCookies(), cfg.GitHub.Enabled(), cfg.Google.Enabled())
	}
}

func TestLoadInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"log level":       required(map[string]string{"CVOPS_LOG_LEVEL": "loud"}),
		"timeout":         required(map[string]string{"CVOPS_SHUTDOWN_TIMEOUT": "soon"}),
		"no database":     {"PUBLIC_URL": "http://localhost", "ENGINE_URL": "http://e"},
		"no engine":       {"PUBLIC_URL": "http://localhost", "DATABASE_URL": "postgres://x"},
		"no public url":   {"DATABASE_URL": "postgres://x", "ENGINE_URL": "http://e"},
		"relative url":    required(map[string]string{"PUBLIC_URL": "/app"}),
		"signup mode":     required(map[string]string{"SIGNUP_MODE": "everyone"}),
		"half credential": required(map[string]string{"GOOGLE_CLIENT_ID": "id"}),
		"artifact ttl":    required(map[string]string{"ARTIFACT_TTL": "7d"}),
		"zero ttl":        required(map[string]string{"ARTIFACT_TTL": "0s"}),
		"trusted proxies": required(map[string]string{"TRUSTED_PROXIES": "10.0.0.0/8,proxy.local"}),
		"source url":      required(map[string]string{"SOURCE_URL": "github.com/me/fork"}),
		"allow indexing":  required(map[string]string{"ALLOW_INDEXING": "sometimes"}),
	}
	for name, env := range cases {
		if _, err := Load(lookupFrom(env)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestLoadTranslation(t *testing.T) {
	cfg, err := Load(lookupFrom(required(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TranslationEnabled() || cfg.TranslationProvider != "none" || cfg.TranslationMonthlyChars != 50000 {
		t.Fatalf("defaults: %q %d", cfg.TranslationProvider, cfg.TranslationMonthlyChars)
	}

	env := required(nil)
	env["TRANSLATION_PROVIDER"], env["TRANSLATION_MONTHLY_CHARS_PER_USER"] = "OpenAI", "0"
	if cfg, err = Load(lookupFrom(env)); err != nil || !cfg.TranslationEnabled() || cfg.TranslationMonthlyChars != 0 {
		t.Fatalf("openai: %+v %v", cfg, err)
	}

	for k, v := range map[string]string{
		"TRANSLATION_PROVIDER":               "deepl",
		"TRANSLATION_MONTHLY_CHARS_PER_USER": "-1",
	} {
		env := required(nil)
		env[k] = v
		if _, err := Load(lookupFrom(env)); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s=%s: %v", k, v, err)
		}
	}
}
