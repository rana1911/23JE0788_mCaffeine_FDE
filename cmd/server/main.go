// Command server runs the Purchase Order Management Tool: JSON API under
// /api, health check at /health, and the embedded React app everywhere else.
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

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/config"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/store"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server exited", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	// Bootstrap logger at INFO until config tells us the level.
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	// Report database reachability at startup but do not exit: /health will
	// return 503 until it recovers, which is what Render expects to see.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	if err := db.Check(pingCtx); err != nil {
		logger.Warn("database not reachable at startup", slog.Any("error", err))
	} else {
		logger.Info("database reachable")
	}
	cancel()

	if _, err := exec.LookPath("pdftotext"); err != nil {
		logger.Warn("pdftotext not found on PATH; PDF extraction will fail")
	}

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Port),
		Handler: httpapi.NewRouter(httpapi.Deps{
			Logger: logger,
			DB:     db,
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
