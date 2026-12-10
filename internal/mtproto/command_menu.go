package mtproto

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gotd/td/tg"
	"os"
	"strconv"
	"tg-bot-replicator/internal/bot"
)

func loadCommandMenu(path string) ([]tg.BotCommand, error) {
	menu, err := bot.LoadMenu(path)
	if err != nil {
		return nil, err
	}
	commands := make([]tg.BotCommand, 0, len(menu.Commands))
	for _, c := range menu.Commands {
		commands = append(commands, tg.BotCommand{Command: c.Command, Description: c.Description})
	}
	return commands, nil
}
func syncCommandMenu(ctx context.Context, api *tg.Client, path string, peerHash ...func(int64) (int64, bool, error)) error {
	commands, err := loadCommandMenu(path)
	if err != nil {
		return err
	}
	scopes := []tg.BotCommandScopeClass{&tg.BotCommandScopeDefault{}, &tg.BotCommandScopeUsers{}}
	if len(peerHash) > 0 {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var metadata struct {
			ObserverUserID string `json:"observer_user_id"`
		}
		if err = json.Unmarshal(data, &metadata); err != nil {
			return err
		}
		if metadata.ObserverUserID != "" {
			id, err := strconv.ParseInt(metadata.ObserverUserID, 10, 64)
			if err != nil || id <= 0 {
				return errors.New("invalid observer user ID")
			}
			hash, found, err := peerHash[0](id)
			if err != nil {
				return err
			}
			if found {
				scopes = append(scopes, &tg.BotCommandScopePeer{Peer: &tg.InputPeerUser{UserID: id, AccessHash: hash}})
			}
		}
	}
	for _, scope := range scopes {
		for _, lang := range []string{"", "ru", "en"} {
			accepted, err := api.BotsSetBotCommands(ctx, &tg.BotsSetBotCommandsRequest{Scope: scope, LangCode: lang, Commands: commands})
			if err != nil {
				return err
			}
			if !accepted {
				return errors.New("Telegram rejected the source command menu")
			}
		}
	}
	return nil
}
