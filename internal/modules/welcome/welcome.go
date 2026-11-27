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
		return bot.Reply{Text: "Бот готов. Список команд — /help.", MiniAppURL: miniAppURL}, nil
	})
	commands.Handle("help", func(context.Context, bot.Message) (bot.Reply, error) {
		return bot.Reply{Text: "/start — открыть главное меню\n/help — список команд"}, nil
	})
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
