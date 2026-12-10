package mtproto

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/bot"
)

type fixtureRPC func(context.Context, bin.Encoder, bin.Decoder) error

func TestQuantityPromptSendsWithoutEmptyMarkup(t *testing.T) {
	calls := 0
	api := tg.NewClient(fixtureRPC(func(_ context.Context, in bin.Encoder, _ bin.Decoder) error {
		switch req := in.(type) {
		case *tg.MessagesDeleteMessagesRequest:
			if len(req.ID) != 1 || req.ID[0] != 42 {
				t.Fatal("wrong origin deleted")
			}
		case *tg.MessagesSendMessageRequest:
			if _, ok := req.GetReplyMarkup(); ok {
				t.Fatal("text input prompt sent with empty inline markup")
			}
			if req.Message != "Enter an amount (minimum 1)." {
				t.Fatal(req.Message)
			}
		default:
			t.Fatalf("unexpected request %T", req)
		}
		calls++
		return nil
	}))
	if err := (&flowRenderer{api: api}).send(context.Background(), 1, 2, 3, 44, 42, bot.Reply{Text: "Enter an amount (minimum 1)."}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestReplyEntityVariants(t *testing.T) {
	for _, kind := range []string{"messageEntityBold", "messageEntityItalic", "messageEntityCode", "messageEntityBlockquote", "messageEntityTextUrl", "messageEntityTextURL", "messageEntityCustomEmoji"} {
		t.Run(kind, func(t *testing.T) {
			entities := []bot.Entity{{Type: kind, Offset: 0, Length: 2, URL: "https://example.com", DocumentID: "9007199254740993"}}
			got, err := entityList(bot.Reply{Entities: entities})
			if err != nil || len(got) != 1 {
				t.Fatal(got, err)
			}
		})
	}
}

func (f fixtureRPC) Invoke(c context.Context, in bin.Encoder, out bin.Decoder) error {
	return f(c, in, out)
}
func TestCallbackCoordinatesAndPrivatePeer(t *testing.T) {
	calls := 0
	api := tg.NewClient(fixtureRPC(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		switch req := in.(type) {
		case *tg.MessagesSetBotCallbackAnswerRequest:
			if req.QueryID != 55 {
				t.Fatal("wrong callback ID")
			}
			calls++
		case *tg.MessagesEditMessageRequest:
			if req.ID != 42 || req.Peer.(*tg.InputPeerUser).UserID != 20 || req.Message != "done" {
				t.Fatal("wrong edit")
			}
			calls++
		default:
			t.Fatalf("unexpected request %T", in)
		}
		return nil
	}))
	commands := bot.Commands{}
	commands.OnCallback(func(_ context.Context, m bot.Message) (bot.Reply, error) {
		if m.Argument != "menu:profile" {
			t.Fatal("wrong callback data")
		}
		return bot.Reply{Text: "done", Edit: true}, nil
	})
	fn := callbackFlow(&tg.User{ID: 10, Bot: true}, commands, &flowRenderer{api: api}, func(context.Context, int64, int64) (int64, bool, error) { return 99, true, nil })
	update := &tg.UpdateBotCallbackQuery{UserID: 20, Peer: &tg.PeerUser{UserID: 21}, MsgID: 42, QueryID: 55, Data: []byte("menu:profile")}
	if err := fn(context.Background(), tg.Entities{}, update); err != nil || calls != 0 {
		t.Fatal("cross-peer callback accepted", err)
	}
	update.Peer = &tg.PeerUser{UserID: 20}
	if err := fn(context.Background(), tg.Entities{}, update); err != nil || calls != 2 {
		t.Fatal(calls, err)
	}
}
func TestKeyboardAndCustomEmojiPrecision(t *testing.T) {
	reply := bot.Reply{Entities: []bot.Entity{{Type: "messageEntityCustomEmoji", Length: 2, DocumentID: "9007199254740993"}}, Keyboard: [][]bot.Button{{{Text: "Open", Type: "inlineButtonTypeCallback", DataBase64: base64.StdEncoding.EncodeToString([]byte("menu:profile"))}}}}
	entities, err := entityList(reply)
	if err != nil || entities[0].(*tg.MessageEntityCustomEmoji).DocumentID != 9007199254740993 {
		t.Fatal(entities, err)
	}
	keys, err := markup(reply)
	if err != nil || string(keys.(*tg.ReplyInlineMarkup).Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeCallback).Data) != "menu:profile" {
		t.Fatal(keys, err)
	}
}

func TestButtonStyleWireRoundTrip(t *testing.T) {
	for _, style := range []*bot.ButtonStyle{nil, {}, {BgPrimary: true, Icon: "9007199254740993"}, {BgDanger: true}, {BgSuccess: true}} {
		keys, err := markup(bot.Reply{Keyboard: [][]bot.Button{{{Text: "Open", Style: style}}}})
		if err != nil {
			t.Fatal(err)
		}
		var buf bin.Buffer
		if err := keys.Encode(&buf); err != nil {
			t.Fatal(err)
		}
		var decoded tg.ReplyInlineMarkup
		if err := decoded.Decode(&buf); err != nil {
			t.Fatal(err)
		}
		got, present := decoded.Rows[0].Buttons[0].GetStyle()
		if present != (style != nil) {
			t.Fatal("style presence lost")
		}
		if style == nil {
			continue
		}
		if got.BgPrimary != style.BgPrimary || got.BgDanger != style.BgDanger || got.BgSuccess != style.BgSuccess {
			t.Fatal(got)
		}
		icon, present := got.GetIcon()
		if present != (style.Icon != "") || present && icon != 9007199254740993 {
			t.Fatal("icon precision/presence lost")
		}
	}
	if _, err := markup(bot.Reply{Keyboard: [][]bot.Button{{{Style: &bot.ButtonStyle{Icon: "invalid"}}}}}); err == nil {
		t.Fatal("invalid icon accepted")
	}
}
