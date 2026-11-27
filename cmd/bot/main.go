package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"tg-bot-replicator/internal/app"
	"tg-bot-replicator/internal/config"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	c, err := config.Load()
	if err == nil {
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		err = app.Run(ctx, c, logger)
		cancel()
	}
	if err != nil {
		logger.Error("bot stopped", "error", err)
		os.Exit(1)
	}
}
