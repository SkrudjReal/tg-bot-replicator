//go:build gtgonly

package app

import (
	"context"
	"errors"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
	"tg-bot-replicator/internal/gtgproto"
)

// The optional gtgonly build keeps the production modules, health endpoints and
// Mini App server while excluding the gotd transport from the bot executable.
func runTelegram(ctx context.Context, c config.Config, commands bot.Commands, ready func(bool)) error {
	if c.TelegramBackend != "gtg" {
		return errors.New("this bot was built with gtgonly; TELEGRAM_BACKEND=gtg is required")
	}
	return gtgproto.Run(ctx, c, commands, ready)
}
