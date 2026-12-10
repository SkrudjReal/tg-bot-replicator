//go:build !gtgonly

package app

import (
	"context"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
	"tg-bot-replicator/internal/gtgproto"
	"tg-bot-replicator/internal/mtproto"
)

func runTelegram(ctx context.Context, c config.Config, commands bot.Commands, ready func(bool)) error {
	if c.TelegramBackend == "gtg" {
		return gtgproto.Run(ctx, c, commands, ready)
	}
	return mtproto.Run(ctx, c, commands, ready)
}
