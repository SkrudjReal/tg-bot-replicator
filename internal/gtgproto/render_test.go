package gtgproto

import (
	"context"
	"encoding/base64"
	"testing"

	gtg "github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/testkit"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"tg-bot-replicator/internal/bot"
)

func renderClient(t *testing.T, handler func(tl.Dynamic) ([]byte, error)) (*testkit.Server, *gtg.Client) {
	t.Helper()
	server, cfg, err := testkit.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	server.SetHandler(handler)
	x, err := gtg.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	return server, x
}

func TestRendererRetainsStylesEntitiesAndNoUpdate(t *testing.T) {
	requests := make(chan tl.Dynamic, 8)
	server, x := renderClient(t, func(req tl.Dynamic) ([]byte, error) {
		if req.Name == "messages.sendMessage" {
			requests <- req
			return encoded(t, valueObject(t, "updatesTooLong", nil)), nil
		}
		return testkit.DefaultResult(req.Name)
	})
	r := renderer{api: x}
	reply := bot.Reply{Text: "😀x", Entities: []bot.Entity{{Type: "messageEntityCustomEmoji", Offset: 0, Length: 2, DocumentID: "9007199254740993"}}, Keyboard: [][]bot.Button{{{Type: "inlineButtonTypeCallback", Text: "Choose", DataBase64: base64.StdEncoding.EncodeToString([]byte("test")), Style: &bot.ButtonStyle{BgDanger: true, Icon: "9007199254740993"}}}}}
	if err := r.send(context.Background(), 11, 42, 123, 10, 0, reply); err != nil {
		t.Fatal(err)
	}
	req := <-requests
	markup := req.Fields["reply_markup"].(tl.Dynamic)
	row := markup.Fields["rows"].([]any)[0].(tl.Dynamic)
	button := row.Fields["buttons"].([]any)[0].(tl.Dynamic)
	style := button.Fields["style"].(tl.Dynamic)
	if style.Fields["icon"] != int64(9007199254740993) || style.Fields["bg_danger"] != true {
		t.Fatal("button style lost")
	}
	entity := req.Fields["entities"].([]any)[0].(tl.Dynamic)
	if entity.Fields["length"] != int32(2) || entity.Fields["document_id"] != int64(9007199254740993) {
		t.Fatal("entity precision/bounds lost")
	}
	before := server.Requests.Load()
	if err := r.send(context.Background(), 11, 42, 123, 10, 20, bot.Reply{NoUpdate: true}); err != nil {
		t.Fatal(err)
	}
	if server.Requests.Load() != before {
		t.Fatal("NoUpdate edited/deleted keyboard")
	}
	if _, err := entities(x, bot.Reply{Text: "x", Entities: []bot.Entity{{Type: "messageEntityBold", Offset: 1, Length: 1}}}); err == nil {
		t.Fatal("invalid UTF-16 range accepted")
	}
}

func TestRendererPhotoUploadAndReuse(t *testing.T) {
	peer := valueObject(t, "peerUser", map[string]tlpack.Value{"user_id": tlpack.VInt64(42)})
	photo := valueObject(t, "photo", map[string]tlpack.Value{"id": tlpack.VInt64(100), "access_hash": tlpack.VInt64(200), "file_reference": tlpack.VBytes([]byte("synthetic-reference")), "date": tlpack.VInt32(1), "sizes": tlpack.VList(nil), "dc_id": tlpack.VInt32(2)})
	media := valueObject(t, "messageMediaPhoto", map[string]tlpack.Value{"photo": tlpack.VObject(photo)})
	message := valueObject(t, "message", map[string]tlpack.Value{"id": tlpack.VInt32(20), "peer_id": tlpack.VObject(peer), "date": tlpack.VInt32(1), "message": tlpack.VString("caption"), "media": tlpack.VObject(media)})
	update := valueObject(t, "updateNewMessage", map[string]tlpack.Value{"message": tlpack.VObject(message), "pts": tlpack.VInt32(2), "pts_count": tlpack.VInt32(1)})
	result := valueObject(t, "updates", map[string]tlpack.Value{"updates": tlpack.VList([]tlpack.Value{tlpack.VObject(update)}), "users": tlpack.VList(nil), "chats": tlpack.VList(nil), "date": tlpack.VInt32(1), "seq": tlpack.VInt32(1)})
	uploads := make(chan struct{}, 8)
	methods := make(chan string, 8)
	_, x := renderClient(t, func(req tl.Dynamic) ([]byte, error) {
		switch req.Name {
		case "upload.saveFilePart":
			uploads <- struct{}{}
			return encoded(t, valueObject(t, "boolTrue", nil)), nil
		case "messages.sendMedia":
			methods <- req.Fields["media"].(tl.Dynamic).Name
			return encoded(t, result), nil
		default:
			return testkit.DefaultResult(req.Name)
		}
	})
	r := renderer{api: x}
	reply := bot.Reply{Text: "caption", Photo: []byte("synthetic-photo")}
	if err := r.send(context.Background(), 11, 42, 123, 10, 0, reply); err != nil {
		t.Fatal(err)
	}
	if err := r.send(context.Background(), 11, 42, 123, 11, 0, reply); err != nil {
		t.Fatal(err)
	}
	if len(uploads) != 1 || <-methods != "inputMediaUploadedPhoto" || <-methods != "inputMediaPhoto" {
		t.Fatal("photo upload/cache behavior incorrect")
	}
}
