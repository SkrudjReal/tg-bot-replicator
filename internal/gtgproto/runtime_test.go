package gtgproto

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gtg "github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/testkit"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
)

func valueObject(t *testing.T, name string, fields map[string]tlpack.Value) *tlpack.Object {
	t.Helper()
	o, err := (&gtg.Client{}).BuildObject(name, fields)
	if err != nil {
		t.Fatal(name, err)
	}
	return o
}
func encoded(t *testing.T, o *tlpack.Object) []byte {
	t.Helper()
	b, err := tlpack.Encode(o)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func vectorOne(wire []byte) []byte {
	result := make([]byte, 8)
	binary.LittleEndian.PutUint32(result, 0x1cb5c415)
	binary.LittleEndian.PutUint32(result[4:], 1)
	return append(result, wire...)
}

func defaultFixtureResult(method string) ([]byte, error) { return testkit.DefaultResult(method) }
func pushObject(server *testkit.Server, o *tlpack.Object) error {
	wire, err := tlpack.Encode(o)
	if err != nil {
		return err
	}
	value, unknown, err := (&gtg.Client{}).ActiveSchema().Decode(wire)
	if err != nil {
		return err
	}
	if unknown != nil {
		return errors.New("test constructor missing")
	}
	return server.Push(value)
}

func TestRuntimeCommandsCallbacksAndEncryptedRestore(t *testing.T) {
	server, cfg, err := testkit.New()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	botUser := valueObject(t, "user", map[string]tlpack.Value{"id": tlpack.VInt64(11), "bot": tlpack.VTrue(), "bot_info_version": tlpack.VInt32(1), "username": tlpack.VString("test_bot")})
	user := valueObject(t, "user", map[string]tlpack.Value{"id": tlpack.VInt64(42), "access_hash": tlpack.VInt64(123), "first_name": tlpack.VString("Test")})
	peer := valueObject(t, "peerUser", map[string]tlpack.Value{"user_id": tlpack.VInt64(42)})
	state := valueObject(t, "updates.state", map[string]tlpack.Value{"pts": tlpack.VInt32(1), "qts": tlpack.VInt32(0), "date": tlpack.VInt32(100), "seq": tlpack.VInt32(0), "unread_count": tlpack.VInt32(0)})
	requests := make(chan tl.Dynamic, 32)
	authorized := false
	server.SetHandler(func(req tl.Dynamic) ([]byte, error) {
		switch req.Name {
		case "users.getUsers":
			if !authorized {
				return encoded(t, valueObject(t, "rpc_error", map[string]tlpack.Value{"error_code": tlpack.VInt32(401), "error_message": tlpack.VString("AUTH_KEY_UNREGISTERED")})), nil
			}
			return vectorOne(encoded(t, botUser)), nil
		case "auth.importBotAuthorization":
			authorized = true
			return encoded(t, valueObject(t, "auth.authorization", map[string]tlpack.Value{"user": tlpack.VObject(botUser)})), nil
		case "updates.getState":
			return encoded(t, state), nil
		case "updates.getDifference":
			return encoded(t, valueObject(t, "updates.differenceEmpty", map[string]tlpack.Value{"date": tlpack.VInt32(101), "seq": tlpack.VInt32(1)})), nil
		case "messages.sendMessage", "messages.editMessage":
			requests <- req
			return encoded(t, valueObject(t, "updateShortSentMessage", map[string]tlpack.Value{"id": tlpack.VInt32(20), "pts": tlpack.VInt32(3), "pts_count": tlpack.VInt32(1), "date": tlpack.VInt32(101)})), nil
		case "messages.setBotCallbackAnswer":
			requests <- req
			return encoded(t, valueObject(t, "boolTrue", nil)), nil
		default:
			// initConnection invokes help.getConfig before user RPCs.
			return defaultFixtureResult(req.Name)
		}
	})
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := openStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.account.Kind = 2
	s.account.DCID = 2
	s.account.AuthKey = append([]byte(nil), cfg.AuthKey...)
	s.account.ServerSalt = cfg.ServerSalt
	s.account.APIID = 123
	s.account.UserID = 11
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	s.close()
	commands := bot.Commands{}
	commands.Handle("start", func(context.Context, bot.Message) (bot.Reply, error) {
		return bot.Reply{Text: "ready", Keyboard: [][]bot.Button{{{Text: "Choose", Type: "inlineButtonTypeCallback", DataBase64: "b3B0aW9u", Style: &bot.ButtonStyle{BgSuccess: true, Icon: "9007199254740993"}}}}}, nil
	})
	commands.OnCallback(func(_ context.Context, msg bot.Message) (bot.Reply, error) {
		return bot.Reply{Text: "selected " + msg.Argument, Edit: true, CallbackText: "ok"}, nil
	})
	c := config.Config{Mode: "telegram", TelegramBackend: "gtg", StateDir: dir, APIID: 123, APIHash: strings.Repeat("a", 32), BotID: 11, BotToken: "11:synthetic", GTGDC: 2, GTGEndpoint: server.Addr(), GTGSchemaMode: "pinned"}
	start := func() (context.CancelFunc, <-chan error) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		ready := make(chan struct{}, 1)
		go func() {
			done <- Run(ctx, c, commands, func(value bool) {
				if value {
					select {
					case ready <- struct{}{}:
					default:
					}
				}
			})
		}()
		select {
		case <-ready:
		case err := <-done:
			cancel()
			t.Fatalf("runtime did not start: %v", err)
		case <-time.After(4 * time.Second):
			cancel()
			t.Fatal("runtime readiness timeout")
		}
		return cancel, done
	}
	cancel, done := start()
	message := valueObject(t, "message", map[string]tlpack.Value{"id": tlpack.VInt32(10), "peer_id": tlpack.VObject(peer), "from_id": tlpack.VObject(peer), "date": tlpack.VInt32(100), "message": tlpack.VString("/start")})
	update := valueObject(t, "updateNewMessage", map[string]tlpack.Value{"message": tlpack.VObject(message), "pts": tlpack.VInt32(2), "pts_count": tlpack.VInt32(1)})
	envelope := valueObject(t, "updates", map[string]tlpack.Value{"updates": tlpack.VList([]tlpack.Value{tlpack.VObject(update)}), "users": tlpack.VList([]tlpack.Value{tlpack.VObject(user)}), "chats": tlpack.VList(nil), "date": tlpack.VInt32(100), "seq": tlpack.VInt32(1)})
	if err = pushObject(server, envelope); err != nil {
		cancel()
		t.Fatal(err)
	}
	receive := func() tl.Dynamic {
		select {
		case req := <-requests:
			return req
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("bot did not respond")
			return tl.Dynamic{}
		}
	}
	request := receive()
	if request.Name != "messages.sendMessage" || request.Fields["message"] != "ready" {
		cancel()
		t.Fatalf("wrong reply: %s", request.Name)
	}
	markup, ok := request.Fields["reply_markup"].(tl.Dynamic)
	if !ok || markup.Name != "replyInlineMarkup" {
		cancel()
		t.Fatal("keyboard missing")
	}
	callback := valueObject(t, "updateBotCallbackQuery", map[string]tlpack.Value{"query_id": tlpack.VInt64(9007199254740993), "user_id": tlpack.VInt64(42), "peer": tlpack.VObject(peer), "msg_id": tlpack.VInt32(20), "chat_instance": tlpack.VInt64(1), "data": tlpack.VBytes([]byte("option"))})
	if err = pushObject(server, callback); err != nil {
		cancel()
		t.Fatal(err)
	}
	if req := receive(); req.Name != "messages.setBotCallbackAnswer" || req.Fields["query_id"] != int64(9007199254740993) {
		cancel()
		t.Fatal("callback answer missing")
	}
	if req := receive(); req.Name != "messages.editMessage" || req.Fields["message"] != "selected option" {
		cancel()
		t.Fatal("callback edit missing")
	}
	cancel()
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "gtg.session")); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("session is not private", err)
	}
	cancel, done = start()
	cancel()
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
