package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
	"tg-bot-replicator/internal/gtgproto"
	"tg-bot-replicator/internal/miniapp"
	"tg-bot-replicator/internal/modules/welcome"
	"tg-bot-replicator/internal/mtproto"
)

type transport func(context.Context, func(bool)) error

func Run(ctx context.Context, c config.Config, logger *slog.Logger) error {
	commands := bot.Commands{}
	api := http.NewServeMux()
	welcome.Register(commands, api, c.MiniAppURL)
	var telegram transport
	if c.Mode == "telegram" {
		telegram = func(ctx context.Context, ready func(bool)) error { return mtproto.Run(ctx, c, commands, ready) }
		if c.TelegramBackend == "gtg" {
			telegram = func(ctx context.Context, ready func(bool)) error { return gtgproto.Run(ctx, c, commands, ready) }
		}
	}
	ln, err := net.Listen("tcp", c.HTTPAddr)
	if err != nil {
		return err
	}
	logger.Info("HTTP listening", "mode", c.Mode, "address", ln.Addr().String())
	return serve(ctx, ln, miniapp.Protect(c.BotToken, api), telegram)
}

func serve(ctx context.Context, ln net.Listener, api http.Handler, telegram transport) error {
	var ready atomic.Bool
	ready.Store(telegram == nil)
	group, runCtx := errgroup.WithContext(ctx)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() || runCtx.Err() != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("/api/", api)
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	group.Go(func() error {
		err := server.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})
	if telegram != nil {
		group.Go(func() error {
			err := telegram(runCtx, ready.Store)
			ready.Store(false)
			if err == nil && runCtx.Err() == nil {
				return errors.New("Telegram runtime stopped unexpectedly")
			}
			if runCtx.Err() != nil && errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		})
	}
	group.Go(func() error {
		<-runCtx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	})
	return group.Wait()
}
