package userclient

import (
	"encoding/base64"
	"net/url"
	"strconv"

	"github.com/gotd/td/tg"
)

type Object = map[string]any

func decimal(v int64) string { return strconv.FormatInt(v, 10) }

func buttonStyle(s tg.KeyboardButtonStyle) Object {
	result := Object{"bg_primary": s.BgPrimary, "bg_danger": s.BgDanger, "bg_success": s.BgSuccess}
	if icon, ok := s.GetIcon(); ok {
		result["icon"] = decimal(icon)
	}
	return result
}

type Message struct {
	ID       int        `json:"id"`
	Out      bool       `json:"out"`
	Date     int        `json:"date"`
	EditDate int        `json:"edit_date,omitempty"`
	ReplyTo  int        `json:"reply_to,omitempty"`
	Text     string     `json:"text"`
	Entities []Object   `json:"entities,omitempty"`
	Keyboard [][]Object `json:"keyboard,omitempty"`
	Markup   string     `json:"markup,omitempty"`
	Media    Object     `json:"media,omitempty"`
}

func publicURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.User = nil
	return u.String()
}
func view(m *tg.Message) Message {
	v := Message{ID: m.ID, Out: m.Out, Date: m.Date, EditDate: m.EditDate, Text: m.Message}
	if r, ok := m.ReplyTo.(*tg.MessageReplyHeader); ok {
		v.ReplyTo = r.ReplyToMsgID
	}
	for _, e := range m.Entities {
		ent := Object{"type": e.TypeName(), "offset": e.GetOffset(), "length": e.GetLength()}
		switch x := e.(type) {
		case *tg.MessageEntityCustomEmoji:
			ent["document_id"] = decimal(x.DocumentID)
		case *tg.MessageEntityTextURL:
			ent["url"] = publicURL(x.URL)
		}
		v.Entities = append(v.Entities, ent)
	}
	if m.ReplyMarkup != nil {
		v.Markup = m.ReplyMarkup.TypeName()
	}
	switch k := m.ReplyMarkup.(type) {
	case *tg.ReplyInlineMarkup:
		for _, r := range k.Rows {
			row := []Object{}
			for _, b := range r.Buttons {
				info := Object{"text": b.Text, "type": b.Type.TypeName()}
				if style, ok := b.GetStyle(); ok {
					info["style"] = buttonStyle(style)
				}
				switch x := b.Type.(type) {
				case *tg.InlineButtonTypeCallback:
					info["data_base64"] = base64.StdEncoding.EncodeToString(x.Data)
					info["requires_password"] = x.RequiresPassword
				case *tg.InlineButtonTypeWebView:
					info["url"] = publicURL(x.URL)
				case *tg.InlineButtonTypeURL:
					info["url"] = publicURL(x.URL)
				}
				row = append(row, info)
			}
			v.Keyboard = append(v.Keyboard, row)
		}
	case *tg.ReplyKeyboardMarkup:
		for _, r := range k.Rows {
			row := []Object{}
			for _, b := range r.Buttons {
				info := Object{"text": b.Text, "type": b.Type.TypeName()}
				if style, ok := b.GetStyle(); ok {
					info["style"] = buttonStyle(style)
				}
				row = append(row, info)
			}
			v.Keyboard = append(v.Keyboard, row)
		}
	}
	if m.Media != nil {
		v.Media = Object{"type": m.Media.TypeName()}
		switch x := m.Media.(type) {
		case *tg.MessageMediaDocument:
			if d, ok := x.Document.(*tg.Document); ok {
				v.Media["document_id"] = decimal(d.ID)
				v.Media["size"] = d.Size
				v.Media["mime_type"] = d.MimeType
				for _, a := range d.Attributes {
					if name, ok := a.(*tg.DocumentAttributeFilename); ok {
						v.Media["filename"] = name.FileName
					}
				}
			}
		case *tg.MessageMediaPhoto:
			if p, ok := x.Photo.(*tg.Photo); ok {
				v.Media["photo_id"] = decimal(p.ID)
			}
		}
	}
	return v
}
func targetMessage(m tg.MessageClass, target int64) (*tg.Message, bool) {
	msg, ok := m.(*tg.Message)
	if !ok {
		return nil, false
	}
	p, ok := msg.PeerID.(*tg.PeerUser)
	return msg, ok && p.UserID == target
}

func (s *Service) observe(up tg.UpdatesClass) {
	s.observeLocal(up)
	s.watchMu.Lock()
	list := []*Service{}
	for _, c := range s.watches {
		list = append(list, c)
	}
	s.watchMu.Unlock()
	for _, c := range list {
		c.observeLocal(up)
	}
}
func (s *Service) observeLocal(up tg.UpdatesClass) {
	record := func(u tg.UpdateClass) {
		var msg tg.MessageClass
		kind := "new"
		switch x := u.(type) {
		case *tg.UpdateDeleteMessages:
			s.events.remove(x.Messages)
			return
		case *tg.UpdateNewMessage:
			msg = x.Message
		case *tg.UpdateEditMessage:
			msg = x.Message
			kind = "edit"
		default:
			return
		}
		if m, ok := targetMessage(msg, s.target.ID); ok && !m.Out {
			if err := s.rememberMedia(m); err != nil {
				// Do not silently lose a file reference and keep navigating.
				s.events.mu.Lock()
				s.events.fault = err
				close(s.events.wake)
				s.events.wake = make(chan struct{})
				s.events.mu.Unlock()
				return
			}
			s.events.add(kind, view(m))
		}
	}
	switch x := up.(type) {
	case *tg.UpdatesTooLong:
		s.events.gap()
	case *tg.Updates:
		for _, u := range x.Updates {
			record(u)
		}
	case *tg.UpdatesCombined:
		for _, u := range x.Updates {
			record(u)
		}
	case *tg.UpdateShort:
		record(x.Update)
	case *tg.UpdateShortMessage:
		if x.UserID == s.target.ID && !x.Out {
			s.events.add("new", view(&tg.Message{ID: x.ID, Date: x.Date, Message: x.Message, Entities: x.Entities, ReplyTo: x.ReplyTo}))
		}
	}
}
