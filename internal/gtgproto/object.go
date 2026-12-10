package gtgproto

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"unicode/utf8"

	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/tlpack"
	"tg-bot-replicator/internal/bot"
)

type caller interface {
	BuildObject(string, map[string]tlpack.Value) (*tlpack.Object, error)
	InvokeObject(context.Context, string, map[string]tlpack.Value) (*client.ObjectResult, error)
}

func object(c caller, name string, fields map[string]tlpack.Value) (tlpack.Value, error) {
	o, err := c.BuildObject(name, fields)
	if err != nil {
		return tlpack.Value{}, err
	}
	return tlpack.VObject(o), nil
}
func field(o *tlpack.Object, name string) tlpack.Value    { v, _ := o.Field(name); return v }
func number(o *tlpack.Object, name string) int64          { v, _ := field(o, name).Int64(); return v }
func text(o *tlpack.Object, name string) string           { v, _ := field(o, name).String(); return v }
func nested(o *tlpack.Object, name string) *tlpack.Object { v, _ := field(o, name).Object(); return v }
func list(o *tlpack.Object, name string) []tlpack.Value   { v, _ := field(o, name).List(); return v }
func flag(o *tlpack.Object, name string) bool             { v, _ := field(o, name).True(); return v }

func randomID(botID, userID, eventID int64) int64 {
	var key [24]byte
	binary.BigEndian.PutUint64(key[:8], uint64(botID))
	binary.BigEndian.PutUint64(key[8:16], uint64(userID))
	binary.BigEndian.PutUint64(key[16:], uint64(eventID))
	hash := sha256.Sum256(key[:])
	return int64(binary.BigEndian.Uint64(hash[:8]))
}

func keyboard(c caller, reply bot.Reply) (tlpack.Value, bool, error) {
	rows := reply.Keyboard
	if len(rows) == 0 && reply.MiniAppURL != "" {
		rows = [][]bot.Button{{{Type: "inlineButtonTypeWebView", Text: "Открыть приложение", URL: reply.MiniAppURL}}}
	}
	if len(rows) == 0 {
		return tlpack.Value{}, false, nil
	}
	var encoded []tlpack.Value
	for _, row := range rows {
		var buttons []tlpack.Value
		for _, button := range row {
			fields := map[string]tlpack.Value{}
			kind := button.Type
			switch kind {
			case "inlineButtonTypeUrl", "inlineButtonTypeWebView":
				fields["url"] = tlpack.VString(button.URL)
			case "inlineButtonTypeCallback", "":
				kind = "inlineButtonTypeCallback"
				data, err := base64.StdEncoding.DecodeString(button.DataBase64)
				if err != nil {
					return tlpack.Value{}, false, err
				}
				fields["data"] = tlpack.VBytes(data)
			default:
				return tlpack.Value{}, false, errors.New("unsupported inline button type")
			}
			typ, err := object(c, kind, fields)
			if err != nil {
				return tlpack.Value{}, false, err
			}
			fields = map[string]tlpack.Value{"text": tlpack.VString(button.Text), "type": typ}
			if style := button.Style; style != nil {
				values := map[string]tlpack.Value{}
				if style.BgPrimary {
					values["bg_primary"] = tlpack.VTrue()
				}
				if style.BgDanger {
					values["bg_danger"] = tlpack.VTrue()
				}
				if style.BgSuccess {
					values["bg_success"] = tlpack.VTrue()
				}
				if style.Icon != "" {
					id, err := strconv.ParseInt(style.Icon, 10, 64)
					if err != nil {
						return tlpack.Value{}, false, err
					}
					values["icon"] = tlpack.VInt64(id)
				}
				styleObject, err := object(c, "keyboardButtonStyle", values)
				if err != nil {
					return tlpack.Value{}, false, err
				}
				fields["style"] = styleObject
			}
			value, err := object(c, "keyboardInlineButton", fields)
			if err != nil {
				return tlpack.Value{}, false, err
			}
			buttons = append(buttons, value)
		}
		r, err := object(c, "keyboardInlineButtonRow", map[string]tlpack.Value{"buttons": tlpack.VList(buttons)})
		if err != nil {
			return tlpack.Value{}, false, err
		}
		encoded = append(encoded, r)
	}
	value, err := object(c, "replyInlineMarkup", map[string]tlpack.Value{"rows": tlpack.VList(encoded)})
	return value, true, err
}

func entities(c caller, reply bot.Reply) (tlpack.Value, error) {
	var result []tlpack.Value
	if !utf8.ValidString(reply.Text) {
		return tlpack.Value{}, errors.New("reply text must be UTF-8")
	}
	textLength := 0
	for _, r := range reply.Text {
		textLength++
		if r > 0xffff {
			textLength++
		}
	}
	for _, entity := range reply.Entities {
		if entity.Offset < 0 || entity.Length <= 0 || entity.Offset > math.MaxInt32 || entity.Length > math.MaxInt32 || entity.Offset > textLength || entity.Length > textLength-entity.Offset {
			return tlpack.Value{}, errors.New("text entity exceeds UTF-16 reply bounds")
		}
		fields := map[string]tlpack.Value{"offset": tlpack.VInt32(int32(entity.Offset)), "length": tlpack.VInt32(int32(entity.Length))}
		kind := entity.Type
		switch kind {
		case "messageEntityBold", "messageEntityItalic", "messageEntityCode", "messageEntityBlockquote":
		case "messageEntityTextUrl", "messageEntityTextURL":
			kind = "messageEntityTextUrl"
			fields["url"] = tlpack.VString(entity.URL)
		case "messageEntityCustomEmoji":
			id, err := strconv.ParseInt(entity.DocumentID, 10, 64)
			if err != nil {
				return tlpack.Value{}, err
			}
			fields["document_id"] = tlpack.VInt64(id)
		default:
			return tlpack.Value{}, errors.New("unsupported text entity")
		}
		value, err := object(c, kind, fields)
		if err != nil {
			return tlpack.Value{}, err
		}
		result = append(result, value)
	}
	return tlpack.VList(result), nil
}
