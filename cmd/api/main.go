package main

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"log/slog"
	"micro_anime/internal/app"
	"micro_anime/internal/config"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		slog.Error("service stopped", "internalError", err)
		os.Exit(1)
	}
}
func run() error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	if os.Getenv("GIN_MODE") == "" && c.LogLevel != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	var level slog.Level
	_ = level.UnmarshalText([]byte(c.LogLevel))
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})).With("service", c.Name)
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server, cleanup, err := app.Bootstrap(ctx, c, logger)
	if err != nil {
		return err
	}
	defer cleanup()
	failures := make(chan error, 1)
	go func() { logger.Info("service listening", "port", c.Port); failures <- server.ListenAndServe() }()
	select {
	case err = <-failures:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}
