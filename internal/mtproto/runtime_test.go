package mtproto

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/session"
	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/gotdstate"
	"tg-bot-replicator/internal/privatestate"
)

func TestPrivateState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	lock, err := privatestate.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if second, err := privatestate.Lock(dir); err == nil {
		second.Close()
		t.Fatal("second writer obtained the lock")
	}
	f := gotdstate.SessionFile(filepath.Join(dir, "session.json"))
	ctx := context.Background()
	if _, err := f.LoadSession(ctx); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	for _, value := range []string{"first state", "next state"} {
		if err := f.StoreSession(ctx, []byte(value)); err != nil {
			t.Fatal(err)
		}
		data, err := f.LoadSession(ctx)
		if err != nil || string(data) != value {
			t.Fatal("session round trip failed", err)
		}
	}
	info, err := os.Stat(string(f))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("session mode %o", info.Mode().Perm())
	}
}

func TestReplayReply(t *testing.T) {
	first := replyRequest(10, 20, 30, 40, bot.Reply{Text: "open", MiniAppURL: "https://example.com/app/"})
	second := replyRequest(10, 20, 31, 40, bot.Reply{Text: "open"})
	if first.RandomID == 0 || first.RandomID != second.RandomID || first.RandomID == replyRequest(10, 21, 30, 40, bot.Reply{}).RandomID || first.RandomID == replyRequest(10, 20, 30, 41, bot.Reply{}).RandomID {
		t.Fatal("unstable or ambiguous replay ID")
	}
	peer := first.Peer.(*tg.InputPeerUser)
	if peer.UserID != 20 || peer.AccessHash != 30 {
		t.Fatal("wrong peer")
	}
	markup, ok := first.GetReplyMarkup()
	if !ok {
		t.Fatal("missing keyboard")
	}
	button := markup.(*tg.ReplyInlineMarkup).Rows[0].Buttons[0]
	if button.Type.(*tg.InlineButtonTypeWebView).URL != "https://example.com/app/" {
		t.Fatal("wrong WebView URL")
	}
	if _, ok := second.GetReplyMarkup(); ok {
		t.Fatal("unexpected keyboard")
	}
}

func TestPrivateCommands(t *testing.T) {
	ctx := context.Background()
	self := &tg.User{ID: 10, Username: "TestBot", Bot: true}
	commands := bot.Commands{}
	commands.Handle("hello", func(_ context.Context, m bot.Message) (bot.Reply, error) {
		if m.UserID != 20 || m.ID != 42 {
			t.Fatal("wrong message identity")
		}
		return bot.Reply{Text: "welcome"}, nil
	})
	hashReads, sends := 0, 0
	handle := privateCommands(self, commands, func(_ context.Context, botID, peerID int64) (int64, bool, error) {
		hashReads++
		return 123, true, nil
	}, func(_ context.Context, req *tg.MessagesSendMessageRequest) (tg.UpdatesClass, error) {
		sends++
		if req.Message != "welcome" || req.Peer.(*tg.InputPeerUser).AccessHash != 123 {
			t.Fatal("wrong reply")
		}
		return &tg.UpdateShortSentMessage{}, nil
	})
	msg := &tg.Message{ID: 42, PeerID: &tg.PeerUser{UserID: 20}, Message: "/hello@TestBot"}
	if err := handle(ctx, tg.Entities{}, &tg.UpdateNewMessage{Message: msg}); err != nil {
		t.Fatal(err)
	}
	if err := handle(ctx, tg.Entities{Users: map[int64]*tg.User{20: {ID: 20, AccessHash: 123}}}, &tg.UpdateNewMessage{Message: msg}); err != nil {
		t.Fatal(err)
	}
	msg.Out = true
	if err := handle(ctx, tg.Entities{}, &tg.UpdateNewMessage{Message: msg}); err != nil {
		t.Fatal(err)
	}
	msg.Out = false
	msg.PeerID = &tg.PeerChat{ChatID: 20}
	if err := handle(ctx, tg.Entities{}, &tg.UpdateNewMessage{Message: msg}); err != nil {
		t.Fatal(err)
	}
	if sends != 2 || hashReads != 1 {
		t.Fatalf("sent %d replies and read %d cached hashes", sends, hashReads)
	}
}
