package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"klyro/internal/shortener"
	"klyro/internal/store"
	"klyro/web"
)

func main() {
	addr := flag.String("addr", env("ADDR", ":8080"), "HTTP listen address")
	dbPath := flag.String("db", env("DB_PATH", "data/links.json"), "path file data JSON")
	baseURL := flag.String("base-url", env("BASE_URL", ""), "public base URL, e.g. https://s.example.com (empty = derived from Host header)")
	metricsAddr := flag.String("metrics-addr", env("METRICS_ADDR", ""), "listen address for /metrics (empty = disabled)")
	flag.Parse()
	// Secrets come from the environment only, so they never show up in `ps`.
	databaseURL := os.Getenv("DATABASE_URL")

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	st, backend, err := openStore(databaseURL, *dbPath)
	if err != nil {
		logger.Error("failed to open data store", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	app := shortener.New(st, *baseURL, logger)
	app.Token = os.Getenv("API_TOKEN")
	if app.Token == "" {
		logger.Warn("API_TOKEN is not set: the management API is unauthenticated")
	}

	if *metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", app.Metrics)
		go func() {
			ms := &http.Server{Addr: *metricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			if err := ms.ListenAndServe(); err != nil {
				logger.Error("metrics server error", "err", err)
			}
		}()
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           app.Routes(web.FS),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("klyro is running", "addr", *addr, "store", backend)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	logger.Info("shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

type closableStore interface {
	shortener.Store
	Close() error
}

// openStore picks PostgreSQL when a database URL is given, else the JSON file.
func openStore(databaseURL, path string) (closableStore, string, error) {
	if databaseURL == "" {
		st, err := store.Open(path)
		return st, path, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := store.OpenPostgres(ctx, databaseURL)
	return st, "postgres", err
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
