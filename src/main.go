// Command anusic serves an API of anime opening and ending themes, synced
// from AnimeThemes (https://animethemes.moe).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/eoussama/anusic/src/internal/animethemes"
	"github.com/eoussama/anusic/src/internal/api"
	"github.com/eoussama/anusic/src/internal/catalog"
	"github.com/eoussama/anusic/src/internal/config"
	"github.com/eoussama/anusic/src/internal/lyrics"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const repository = "https://github.com/eoussama/anusic"

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	if err := run(logger); err != nil {
		logger.Error("anusic stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return fmt.Errorf("loading .env: %w", err)
	}

	cfg, err := config.Load(os.Getenv, config.Config{
		Port:         8000,
		DataDir:      "data",
		SyncInterval: 24 * time.Hour,
		StaleAfter:   48 * time.Hour,
		UpstreamURL:  animethemes.DefaultEndpoint,
		UserAgent:    "anusic/" + version + " (+" + repository + ")",
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store := &catalog.Store{}
	syncer := &catalog.Syncer{
		Fetcher: &animethemes.Client{
			Endpoint:  cfg.UpstreamURL,
			UserAgent: cfg.UserAgent,
			Logger:    logger,
		},
		Store:    store,
		Path:     cfg.SnapshotPath(),
		Source:   cfg.UpstreamURL,
		Interval: cfg.SyncInterval,
		Logger:   logger,
	}

	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		syncer.Run(ctx)
	}()

	server := &http.Server{
		Addr: net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler: api.NewHandler(store, api.Options{
			Info: api.Info{
				Name:       "Anusic",
				Author:     "eoussama",
				Repository: repository,
				Release:    version,
			},
			StaleAfter: cfg.StaleAfter,
			Lyrics:     &lyrics.Service{Dir: filepath.Join(cfg.DataDir, "lyrics"), UserAgent: cfg.UserAgent, Logger: logger},
			Logger:     logger,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", server.Addr, "version", version)
		serveErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		stop()
		<-syncDone
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err = server.Shutdown(shutdownCtx)
	<-syncDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
