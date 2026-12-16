// Command cvops-api runs the CVOps HTTP API.
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/edarbieto/cvops/apps/api/internal/applications"
	"github.com/edarbieto/cvops/apps/api/internal/assets"
	"github.com/edarbieto/cvops/apps/api/internal/auth"
	"github.com/edarbieto/cvops/apps/api/internal/config"
	"github.com/edarbieto/cvops/apps/api/internal/cvs"
	"github.com/edarbieto/cvops/apps/api/internal/db"
	"github.com/edarbieto/cvops/apps/api/internal/engine"
	"github.com/edarbieto/cvops/apps/api/internal/exports"
	"github.com/edarbieto/cvops/apps/api/internal/httpserver"
	"github.com/edarbieto/cvops/apps/api/internal/httpx"
	"github.com/edarbieto/cvops/apps/api/internal/preview"
	"github.com/edarbieto/cvops/apps/api/internal/ratelimit"
	"github.com/edarbieto/cvops/apps/api/internal/shares"
	"github.com/edarbieto/cvops/apps/api/internal/tasks"
	"github.com/edarbieto/cvops/apps/api/internal/web"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

func main() {
	// `cvops-api healthcheck`: the container's health check (the image has no shell or curl).
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("fatal", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool, logger); err != nil {
		return err
	}

	var providers []auth.Provider
	if cfg.Google.Enabled() {
		g, err := auth.NewGoogle(ctx, cfg.Google.ID, cfg.Google.Secret, auth.CallbackURL(cfg.PublicURL, "google"))
		if err != nil {
			return err
		}
		providers = append(providers, g)
	}
	if cfg.GitHub.Enabled() {
		providers = append(providers, auth.NewGitHub(cfg.GitHub.ID, cfg.GitHub.Secret, auth.CallbackURL(cfg.PublicURL, "github")))
	}
	if len(providers) == 0 {
		logger.Warn("no identity provider configured: nobody can sign in (set GOOGLE_* or GITHUB_* credentials)")
	}
	authSvc := auth.NewService(pool, cfg, logger, providers...)
	engineClient := engine.New(cfg.EngineURL)
	go purgeSessions(ctx, authSvc, logger)
	taskEvents := tasks.NewEvents(pool, logger)
	go taskEvents.Run(ctx)

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpserver.NewHandler(httpserver.Deps{
			Logger: logger,
			Auth:   authSvc,
			// Preview requests are debounced at 400 ms by the editor (~2.5/s per user).
			Preview: preview.New(engineClient, ratelimit.New(5, 10), logger),
			CVs: cvs.New(pool, engineClient, cvs.Translation{
				Enabled: cfg.TranslationEnabled(), MonthlyChars: int32(min(cfg.TranslationMonthlyChars, math.MaxInt32)),
			}, logger),
			Exports:      exports.New(pool, engineClient, taskEvents, cfg.ArtifactsDir, cfg.ArtifactTTL, logger),
			Applications: applications.New(pool, logger),
			// Share-link visitors: a viewer loads the metadata, each page and the PDF.
			Shares: shares.New(pool, shares.Options{
				PublicURL: cfg.PublicURL.String(), ArtifactsDir: cfg.ArtifactsDir, ArtifactTTL: cfg.ArtifactTTL,
				Limiter: ratelimit.New(1, 60), ClientIP: httpx.ClientIP(cfg.TrustedProxies),
			}, logger),
			Assets:       assets.New(cfg.EngineURL, logger),
			PublicOrigin: cfg.PublicOrigin(),
			Translation:  cfg.TranslationEnabled(),
			Version:      version,
			SourceURL:    cfg.SourceURL,
			Contact:      cfg.OperatorContact,
			Web:          web.Options{PublicURL: cfg.PublicURL.String(), AllowIndexing: cfg.AllowIndexing},
			// Draft saves are debounced by the editor; this only stops runaway clients.
			Writes: ratelimit.New(5, 60),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		// Request bodies are small (CVs are capped at 256 KB). No write timeout: task
		// progress streams (SSE) stay open.
		ReadTimeout:    30 * time.Second,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 64 << 10,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", slog.String("addr", cfg.Addr), slog.String("public_url", cfg.PublicURL.String()),
			slog.Any("providers", authSvc.ProviderNames()), slog.String("signup_mode", string(cfg.SignupMode)))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func purgeSessions(ctx context.Context, svc *auth.Service, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := svc.PurgeExpiredSessions(ctx); err != nil {
				logger.Warn("purge sessions", "error", err)
			} else if n > 0 {
				logger.Info("purged expired sessions", "count", n)
			}
		}
	}
}

// healthcheck asks the running server's /healthz on its own port: 0 when it answers 200.
func healthcheck() int {
	addr := cmp.Or(os.Getenv("CVOPS_ADDR"), ":8080")
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
