package welcome

import (
	"context"
	"encoding/json"
	"net/http"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/miniapp"
)

func Register(commands bot.Commands, api *http.ServeMux, miniAppURL string) {
	commands.Handle("start", func(context.Context, bot.Message) (bot.Reply, error) {
		return bot.Reply{Text: "Bot ready. Use /help to list commands.", MiniAppURL: miniAppURL}, nil
	})
	commands.Handle("help", func(context.Context, bot.Message) (bot.Reply, error) {
		return bot.Reply{Text: "/start — open the main menu\n/help — list commands"}, nil
	})
	RegisterAPI(api)
}

func RegisterAPI(api *http.ServeMux) {
	api.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		user, ok := miniapp.CurrentUser(r.Context())
		if !ok {
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(user)
	})
}
