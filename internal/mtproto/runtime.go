// Package mtproto connects the private-chat command router to Telegram through gotd.
package mtproto

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/telegram/updates/hook"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"golang.org/x/sync/errgroup"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
	"tg-bot-replicator/internal/gotdstate"
	"tg-bot-replicator/internal/privatestate"
)

func Run(ctx context.Context, c config.Config, commands bot.Commands, ready func(bool)) error {
	lock, err := privatestate.Lock(c.StateDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	state := updates.NewFileStorage(filepath.Join(c.StateDir, "updates.json"))
	dispatcher := tg.NewUpdateDispatcher()
	manager := updates.New(updates.Config{
		Handler: dispatcher, Storage: state, AccessHasher: state,
		BeforeRun: updates.BeforeRunBuffer, StopOnApplyError: true,
	})
	results := make(rpcResults, 256)
	var mu sync.Mutex
	var connected, started bool
	client := telegram.NewClient(c.APIID, c.APIHash, telegram.Options{
		SessionStorage: gotdstate.SessionFile(filepath.Join(c.StateDir, "session.json")),
		UpdateHandler:  manager,
		Middlewares:    []telegram.Middleware{hook.UpdateHook(results.enqueue)},
		OnConnectionState: func(s telegram.ConnectionState) {
			mu.Lock()
			defer mu.Unlock()
			connected = s == telegram.ConnectionStateReady
			ready(connected && started)
		},
	})
	identityMismatch := errors.New("authorized session belongs to a different account")
	err = client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		self := status.User
		if !status.Authorized {
			auth, err := client.Auth().Bot(ctx, c.BotToken)
			if err != nil {
				return err
			}
			self, _ = auth.User.(*tg.User)
		}
		if self == nil || !self.Bot || self.ID != c.BotID {
			return identityMismatch
		}
		if path := os.Getenv("BOT_COMMANDS_FILE"); path != "" {
			if err := syncCommandMenu(ctx, client.API(), path, func(id int64) (int64, bool, error) { return state.GetUserAccessHash(ctx, self.ID, id) }); err != nil {
				if rpc, ok := tgerr.As(err); ok {
					slog.Warn("Source command menu sync failed", "rpc_type", rpc.Type, "retry_after_seconds", rpc.Argument)
				} else {
					slog.Warn("Source command menu sync failed", "error_type", fmt.Sprintf("%T", err))
				}
			}
		}
		renderer := &flowRenderer{api: client.API(), client: client}
		dispatcher.OnNewMessage(privateCommands(self, commands, state.GetUserAccessHash, client.API().MessagesSendMessage,
			func(ctx context.Context, userID, hash int64, eventID int, reply bot.Reply) error {
				return renderer.send(ctx, self.ID, userID, hash, eventID, 0, reply)
			}))
		dispatcher.OnBotCallbackQuery(callbackFlow(self, commands, renderer, state.GetUserAccessHash))
		group, ctx := errgroup.WithContext(ctx)
		group.Go(func() error {
			return manager.Run(ctx, client.API(), self.ID, updates.AuthOptions{IsBot: true, OnStart: func(context.Context) {
				mu.Lock()
				defer mu.Unlock()
				started = true
				ready(connected)
			}})
		})
		group.Go(func() error { return results.drain(ctx, manager.Handle) })
		return group.Wait()
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, identityMismatch):
		return identityMismatch
	case errors.Is(err, errBacklogFull):
		return errBacklogFull
	}
	// Only log Telegram's RPC error class. Requests and nested transport errors can contain private data.
	if rpc, ok := tgerr.As(err); ok {
		if rpc.Type == "FLOOD_WAIT" {
			return fmt.Errorf("Telegram FLOOD_WAIT: retry after %d seconds", rpc.Argument)
		}
		return fmt.Errorf("Telegram RPC failed: %s (%d)", rpc.Type, rpc.Code)
	}
	return fmt.Errorf("Telegram runtime failed (%T); check connectivity and private state files", err)
}

func privateCommands(self *tg.User, commands bot.Commands,
	loadHash func(context.Context, int64, int64) (int64, bool, error),
	send func(context.Context, *tg.MessagesSendMessageRequest) (tg.UpdatesClass, error),
	respond ...func(context.Context, int64, int64, int, bot.Reply) error,
) tg.NewMessageHandler {
	return func(ctx context.Context, entities tg.Entities, up *tg.UpdateNewMessage) error {
		msg, ok := up.Message.(*tg.Message)
		if !ok || msg.Out || msg.Post {
			return nil
		}
		peer, ok := msg.PeerID.(*tg.PeerUser)
		if !ok || peer.UserID == self.ID {
			return nil
		}
		name := ""
		if user := entities.Users[peer.UserID]; user != nil {
			name = user.FirstName
		}
		reply, handled, err := commands.Dispatch(ctx, botUsername(self), msg.Message, bot.Message{UserID: peer.UserID, ID: msg.ID, FirstName: name, BotUsername: botUsername(self)})
		if err != nil || !handled {
			return err
		}
		var hash int64
		if user := entities.Users[peer.UserID]; user != nil && !user.Min {
			hash = user.AccessHash
		}
		if hash == 0 {
			hash, _, err = loadHash(ctx, self.ID, peer.UserID)
			if err != nil {
				return err
			}
		}
		if len(respond) > 0 {
			return respond[0](ctx, peer.UserID, hash, msg.ID, reply)
		}
		req := replyRequest(self.ID, peer.UserID, hash, msg.ID, reply)
		_, err = send(ctx, req)
		if tgerr.Is(err, "USER_IS_BLOCKED", "INPUT_USER_DEACTIVATED", "CHAT_WRITE_FORBIDDEN", "RANDOM_ID_DUPLICATE") {
			return nil
		}
		return err
	}
}

func replyRequest(botID, userID, accessHash int64, messageID int, reply bot.Reply) *tg.MessagesSendMessageRequest {
	// Replaying one command after a checkpoint failure must reuse its MTProto random_id.
	var key [24]byte
	binary.BigEndian.PutUint64(key[:8], uint64(botID))
	binary.BigEndian.PutUint64(key[8:16], uint64(userID))
	binary.BigEndian.PutUint64(key[16:], uint64(messageID))
	digest := sha256.Sum256(key[:])
	req := &tg.MessagesSendMessageRequest{
		Peer:     &tg.InputPeerUser{UserID: userID, AccessHash: accessHash},
		Message:  reply.Text,
		RandomID: int64(binary.BigEndian.Uint64(digest[:8])),
	}
	if reply.MiniAppURL != "" {
		button := tg.KeyboardInlineButton{Text: "Открыть приложение", Type: &tg.InlineButtonTypeWebView{URL: reply.MiniAppURL}}
		req.SetReplyMarkup(&tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{button}}}})
	}
	return req
}
