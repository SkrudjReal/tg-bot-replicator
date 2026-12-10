package userclient

import (
	"github.com/gotd/td/tg"
	"testing"
)

func TestViewButtonStyle(t *testing.T) {
	style := tg.KeyboardButtonStyle{BgPrimary: true, BgDanger: true, BgSuccess: true}
	style.SetIcon(9007199254740993)
	inline := tg.KeyboardInlineButton{Text: "Open", Type: &tg.InlineButtonTypeCallback{Data: []byte("open")}}
	inline.SetStyle(style)
	reply := tg.KeyboardButton{Text: "Open", Type: &tg.ButtonTypeDefault{}}
	reply.SetStyle(style)
	for _, markup := range []tg.ReplyMarkupClass{
		&tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{inline}}}},
		&tg.ReplyKeyboardMarkup{Rows: []tg.KeyboardButtonRow{{Buttons: []tg.KeyboardButton{reply}}}},
	} {
		got := view(&tg.Message{ReplyMarkup: markup}).Keyboard[0][0]["style"].(Object)
		if got["icon"] != "9007199254740993" || got["bg_primary"] != true || got["bg_danger"] != true || got["bg_success"] != true {
			t.Fatal(got)
		}
	}
}
