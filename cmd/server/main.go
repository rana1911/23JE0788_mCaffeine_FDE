// Command server runs the Purchase Order Management Tool.
//
//	server [serve]   HTTP server: /api, /health and the embedded React app.
//	                 Applies pending migrations on startup.
//	server migrate   apply pending database migrations and exit
//	server seed      apply migrations, then create/update the seed users
//	                 (passwords from SEED_PASSWORD_* env vars) and exit
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/auth"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/config"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/seed"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/store"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/web"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "serve":
		err = serve(ctx)
	case "migrate":
		err = migrate(ctx, logger)
	case "seed":
		err = seedUsers(ctx, logger)
	default:
		err = fmt.Errorf("unknown command %q (want serve, migrate or seed)", cmd)
	}
	if err != nil {
		slog.Error("command failed", slog.String("command", cmd), slog.Any("error", err))
		os.Exit(1)
	}
}

func openDB(ctx context.Context) (*store.DB, error) {
	url, err := config.LoadDatabaseURL(os.Getenv)
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, url)
}

func migrate(ctx context.Context, logger *slog.Logger) error {
	db, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return runMigrations(ctx, logger, db)
}

func runMigrations(ctx context.Context, logger *slog.Logger, db *store.DB) error {
	applied, err := db.Migrate(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if len(applied) == 0 {
		logger.Info("database schema up to date")
	} else {
		logger.Info("migrations applied", slog.Any("versions", applied))
	}
	return nil
}

func seedUsers(ctx context.Context, logger *slog.Logger) error {
	users, err := seed.Users(os.Getenv) // validate env before touching the DB
	if err != nil {
		return err
	}
	db, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := runMigrations(ctx, logger, db); err != nil {
		return err
	}
	outcomes, err := seed.Run(ctx, db, users)
	for _, o := range outcomes {
		logger.Info("seed user", slog.String("username", o.Username), slog.String("result", string(o.Result)))
	}
	return err
}

func serve(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	// If the database is reachable, apply migrations now and refuse to start
	// on a broken migration. If it is not reachable, start anyway (/health
	// reports 503) and keep retrying migrations in the background.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	reachable := db.Check(pingCtx) == nil
	cancel()
	if reachable {
		logger.Info("database reachable")
		if err := runMigrations(ctx, logger, db); err != nil {
			return err
		}
	} else {
		logger.Warn("database not reachable at startup; will retry migrations in background")
		go retryMigrations(ctx, logger, db)
	}

	if _, err := exec.LookPath("pdftotext"); err != nil {
		logger.Warn("pdftotext not found on PATH; PDF extraction will fail")
	}
	auth.WarmUp()

	authSvc := &auth.Service{Users: db, Tokens: auth.NewTokens(cfg.JWTSecret), Log: logger}

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Port),
		Handler: httpapi.NewRouter(httpapi.Deps{
			Logger: logger,
			DB:     db,
			Auth:   authSvc,
			Static: web.DistFS(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second, // allows PDF uploads on slow links
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", slog.Int("port", cfg.Port))
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	logger.Info("server stopped")
	return nil
}

func retryMigrations(ctx context.Context, logger *slog.Logger, db *store.DB) {
	delay := 5 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		mctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := runMigrations(mctx, logger, db)
		cancel()
		if err == nil {
			return
		}
		logger.Error("background migration attempt failed", slog.Any("error", err))
		if delay < time.Minute {
			delay *= 2
		}
	}
}
