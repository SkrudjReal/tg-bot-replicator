package userclient

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/agentmcp"
	"tg-bot-replicator/internal/tljson"
)

type invoke func(context.Context, bin.Encoder, bin.Decoder) error

func (f invoke) Invoke(c context.Context, in bin.Encoder, out bin.Decoder) error {
	return f(c, in, out)
}

func TestTargetAndRaw(t *testing.T) {
	ctx := context.Background()
	reads := 0
	s := &Service{target: &tg.User{ID: 7}}
	s.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		switch req := in.(type) {
		case *tg.MessagesGetMessagesRequest:
			reads++
			out.(*tg.MessagesMessagesBox).Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 42, Out: true, PeerID: &tg.PeerUser{UserID: 8}}}}
		case *tg.MessagesGetHistoryRequest:
			if req.Peer.(*tg.InputPeerUser).UserID != 7 || req.Limit != 3 {
				t.Fatal("wrong raw request")
			}
			b := &bin.Buffer{}
			if err := (&tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 2, PeerID: &tg.PeerUser{UserID: 7}, Message: "ok"}}}).Encode(b); err != nil {
				return err
			}
			return out.Decode(b)
		default:
			t.Fatalf("unexpected call %T", in)
		}
		return nil
	}))
	if _, err := s.Call(ctx, "delete_messages", agentmcp.Args{MessageIDs: []int{42}}); err == nil || reads != 1 {
		t.Fatal("cross-dialog mutation accepted")
	}
	args := agentmcp.Args{Method: "messages.getHistory", Params: map[string]json.RawMessage{
		"peer": json.RawMessage(`{"_":"$target"}`), "limit": json.RawMessage("3"),
		"offset_id": json.RawMessage("0"), "offset_date": json.RawMessage("0"),
		"add_offset": json.RawMessage("0"), "max_id": json.RawMessage("0"),
		"min_id": json.RawMessage("0"), "hash": json.RawMessage(`"0"`),
	}}
	v, err := s.Call(ctx, "raw_call", args)
	if err != nil || v.(Object)["_"] != "messages.messages" {
		t.Fatal("raw call failed", err)
	}
	args.Params["peer"] = json.RawMessage("9")
	if _, err := s.Call(ctx, "raw_call", args); err == nil {
		t.Fatal("invalid peer accepted")
	}
	if _, err := s.Call(ctx, "raw_call", agentmcp.Args{Method: "inputPeerSelf"}); err == nil {
		t.Fatal("constructor invoked as method")
	}
	d, err := describe("messages.getHistory")
	if err != nil || d["callable"] != true || len(d["fields"].([]tljson.Field)) == 0 {
		t.Fatal("missing TL schema")
	}
	for _, name := range []string{"inputPeerUser"} {
		d, err := describe(name)
		if err != nil || d["callable"] != false {
			t.Fatal(name, err)
		}
	}
	rawValue, err := tljson.Value(reflect.ValueOf(&tg.InputPeerUser{UserID: 7, AccessHash: 9007199254740993}), 0)
	if err != nil {
		t.Fatal(err)
	}
	raw := rawValue.(map[string]any)
	if raw["access_hash"] != "9007199254740993" {
		t.Fatalf("imprecise raw long: %v", raw)
	}
}
func TestFastReplyAndCallbackEdit(t *testing.T) {
	ctx := context.Background()
	j := NewJournal()
	s := &Service{target: &tg.User{ID: 7}, events: j}
	cursor := j.cursor()
	s.observe(&tg.UpdateShortMessage{UserID: 8, ID: 100, Message: "private"})
	s.observe(&tg.UpdateShortMessage{UserID: 7, Out: true, ID: 99, Message: "out"})
	s.observe(&tg.UpdateShortMessage{UserID: 7, ID: 42, Message: "first"})
	response, err := j.wait(ctx, cursor, 0, time.Second)
	if err != nil || response.(Event).Message.Text != "first" || response.(Event).Cursor != 1 {
		t.Fatal(response, err)
	}
	beforeClick := j.cursor()
	s.observe(&tg.UpdateShort{Update: &tg.UpdateEditMessage{Message: &tg.Message{ID: 42, PeerID: &tg.PeerUser{UserID: 7}, Message: "changed"}}})
	response, err = j.wait(ctx, beforeClick, 0, time.Second)
	if err != nil || response.(Event).Kind != "edit" || response.(Event).Message.ID != 42 {
		t.Fatal(response, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := j.wait(canceled, j.cursor(), 0, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal("wait ignored cancellation")
	}
	for i := 0; i < 130; i++ {
		j.add("new", Message{ID: 100 + i})
	}
	if _, _, _, err := j.read(1, 1); err == nil {
		t.Fatal("expired cursor was accepted")
	}
}
func TestStagedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "uploads"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "session.json"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../session.json", filepath.Join(dir, "uploads", "link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../session.json", "link", "/etc/hosts", ".secret"} {
		if f, _, err := staged(dir, name); err == nil {
			f.Close()
			t.Fatal("accepted", name)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "uploads", "example.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	f, size, err := staged(dir, "example.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if size != 5 {
		t.Fatal("wrong file size")
	}
}
func TestIdentityAliases(t *testing.T) {
	who := identity(&tg.User{ID: 123, Usernames: []tg.Username{{Username: "outdated"}, {Username: "example", Active: true}}})
	if who["username"] != "example" || who["id"] != "123" {
		t.Fatal(who)
	}
}

func TestCallbackRequest(t *testing.T) {
	s := &Service{target: &tg.User{ID: 7}}
	s.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		req, ok := in.(*tg.MessagesGetBotCallbackAnswerRequest)
		if !ok || req.Peer.(*tg.InputPeerUser).UserID != 7 || req.MsgID != 42 || string(req.Data) != "next" {
			t.Fatalf("incorrect callback: %T", in)
		}
		answer := out.(*tg.MessagesBotCallbackAnswer)
		answer.Message = "done"
		answer.Alert = true
		return nil
	}))
	m := &tg.Message{ID: 42, ReplyMarkup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{{Text: "Next", Type: &tg.InlineButtonTypeCallback{Data: []byte("next")}}}}}}}
	result, err := s.click(context.Background(), m, 0, 0)
	if err != nil || result.(Object)["message"] != "done" || result.(Object)["alert"] != true {
		t.Fatal(result, err)
	}
}

func TestUpdateGapInvalidatesCursor(t *testing.T) {
	j := NewJournal()
	before := j.cursor()
	j.gap()
	if _, _, _, err := j.read(before, 20); err == nil {
		t.Fatal("cursor from before connection gap accepted")
	}
	after := j.cursor()
	j.add("new", Message{ID: 1})
	events, _, _, err := j.read(after, 20)
	if err != nil || len(events) != 1 || events[0].Message.ID != 1 {
		t.Fatal(events, err)
	}
}
