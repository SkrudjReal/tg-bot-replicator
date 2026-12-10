package gtgproto

import (
	"context"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/i-execute/GTG/tlpack"
	"tg-bot-replicator/internal/bot"
)

func (r *runtime) syncMenu(ctx context.Context) error {
	var menu bot.Menu
	if path := os.Getenv("BOT_COMMANDS_FILE"); path != "" {
		var err error
		menu, err = bot.LoadMenu(path)
		if err != nil {
			return err
		}
	} else {
		var names []string
		for name := range r.commands {
			if !strings.HasPrefix(name, "#") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			menu.Commands = append(menu.Commands, bot.MenuCommand{Command: name, Description: "Run /" + name})
		}
	}
	var commands []tlpack.Value
	for _, cmd := range menu.Commands {
		value, err := object(r.api, "botCommand", map[string]tlpack.Value{"command": tlpack.VString(cmd.Command), "description": tlpack.VString(cmd.Description)})
		if err != nil {
			return err
		}
		commands = append(commands, value)
	}
	var scopes []tlpack.Value
	for _, name := range []string{"botCommandScopeDefault", "botCommandScopeUsers"} {
		value, err := object(r.api, name, nil)
		if err != nil {
			return err
		}
		scopes = append(scopes, value)
	}
	if menu.ObserverUserID != "" {
		id, _ := strconv.ParseInt(menu.ObserverUserID, 10, 64)
		if hash, ok := r.data.hashes[id]; ok {
			peer, err := object(r.api, "inputPeerUser", map[string]tlpack.Value{"user_id": tlpack.VInt64(id), "access_hash": tlpack.VInt64(hash)})
			if err != nil {
				return err
			}
			scope, err := object(r.api, "botCommandScopePeer", map[string]tlpack.Value{"peer": peer})
			if err != nil {
				return err
			}
			scopes = append(scopes, scope)
		}
	}
	for _, scope := range scopes {
		if _, err := r.api.InvokeObject(ctx, "bots.setBotCommands", map[string]tlpack.Value{"scope": scope, "lang_code": tlpack.VString(""), "commands": tlpack.VList(commands)}); err != nil {
			return err
		}
	}
	return nil
}
