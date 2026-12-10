// gtg-smoke is an opt-in, owner-restricted fixture for real Telegram testing.
// It is separate from the production module registry and never starts AI agents.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
	"tg-bot-replicator/internal/gtgproto"
)

func main() {
	c, err := config.Load()
	owner, e := strconv.ParseInt(os.Getenv("BOT_SMOKE_USER_ID"), 10, 64)
	if err != nil || e != nil || owner <= 0 || c.Mode != "telegram" || c.TelegramBackend != "gtg" {
		slog.Error("explicit GTG telegram configuration and BOT_SMOKE_USER_ID are required")
		os.Exit(1)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	quantity := 1
	awaiting := false
	keyboard := func() [][]bot.Button {
		return [][]bot.Button{{{Text: "Increase", Type: "inlineButtonTypeCallback", DataBase64: base64.StdEncoding.EncodeToString([]byte("inc")), Style: &bot.ButtonStyle{BgSuccess: true}}}, {{Text: "Custom quantity", Type: "inlineButtonTypeCallback", DataBase64: base64.StdEncoding.EncodeToString([]byte("custom")), Style: &bot.ButtonStyle{BgPrimary: true}}}}
	}
	screen := func() bot.Reply { return bot.Reply{Text: "Quantity: " + strconv.Itoa(quantity), Keyboard: keyboard()} }
	commands := bot.Commands{}
	commands.Handle("start", func(_ context.Context, msg bot.Message) (bot.Reply, error) {
		if msg.UserID != owner {
			return bot.Reply{NoUpdate: true}, nil
		}
		return screen(), nil
	})
	commands.Handle("help", func(_ context.Context, msg bot.Message) (bot.Reply, error) {
		if msg.UserID != owner {
			return bot.Reply{NoUpdate: true}, nil
		}
		return bot.Reply{Text: "/start — open menu\n/photo — show image"}, nil
	})
	commands.Handle("photo", func(_ context.Context, msg bot.Message) (bot.Reply, error) {
		if msg.UserID != owner {
			return bot.Reply{NoUpdate: true}, nil
		}
		img := image.NewRGBA(image.Rect(0, 0, 96, 96))
		for y := 0; y < 96; y++ {
			for x := 0; x < 96; x++ {
				img.SetRGBA(x, y, color.RGBA{R: uint8(x * 2), G: uint8(y * 2), B: 160, A: 255})
			}
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			return bot.Reply{}, err
		}
		return bot.Reply{Text: "Image", Photo: data.Bytes()}, nil
	})
	commands.OnCallback(func(_ context.Context, msg bot.Message) (bot.Reply, error) {
		if msg.UserID != owner {
			return bot.Reply{NoUpdate: true}, nil
		}
		if msg.Argument == "custom" {
			awaiting = true
			return bot.Reply{NoUpdate: true, CallbackText: "Send a number from 1 to 100"}, nil
		}
		if msg.Argument == "inc" {
			quantity++
			reply := screen()
			reply.Edit = true
			return reply, nil
		}
		return bot.Reply{NoUpdate: true}, nil
	})
	commands.OnText(func(_ context.Context, msg bot.Message) (bot.Reply, error) {
		if msg.UserID != owner || !awaiting {
			return bot.Reply{NoUpdate: true}, nil
		}
		value, err := strconv.Atoi(msg.Argument)
		if err != nil || value < 1 || value > 100 {
			return bot.Reply{Text: "Enter a number from 1 to 100"}, nil
		}
		quantity = value
		awaiting = false
		return screen(), nil
	})
	if err = gtgproto.Run(ctx, c, commands, func(ready bool) { slog.Info("test bot readiness", "ready", ready) }); err != nil && ctx.Err() == nil {
		slog.Error("GTG fixture stopped", "error", err)
		os.Exit(1)
	}
}
