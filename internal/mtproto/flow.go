package mtproto

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"tg-bot-replicator/internal/bot"
)

type flowRenderer struct {
	api    *tg.Client
	client *telegram.Client
	mu     sync.Mutex
	photo  tg.InputPhotoClass
}

func markup(reply bot.Reply) (tg.ReplyMarkupClass, error) {
	if len(reply.Keyboard) == 0 {
		return nil, nil
	}
	rows := []tg.KeyboardInlineButtonRow{}
	for _, row := range reply.Keyboard {
		buttons := []tg.KeyboardInlineButton{}
		for _, b := range row {
			var typ tg.InlineButtonTypeClass
			switch b.Type {
			case "inlineButtonTypeUrl":
				typ = &tg.InlineButtonTypeURL{URL: b.URL}
			case "inlineButtonTypeWebView":
				typ = &tg.InlineButtonTypeWebView{URL: b.URL}
			default:
				data, err := base64.StdEncoding.DecodeString(b.DataBase64)
				if err != nil {
					return nil, err
				}
				typ = &tg.InlineButtonTypeCallback{Data: data}
			}
			button := tg.KeyboardInlineButton{Text: b.Text, Type: typ}
			if b.Style != nil {
				style := tg.KeyboardButtonStyle{BgPrimary: b.Style.BgPrimary, BgDanger: b.Style.BgDanger, BgSuccess: b.Style.BgSuccess}
				if b.Style.Icon != "" {
					id, err := strconv.ParseInt(b.Style.Icon, 10, 64)
					if err != nil {
						return nil, err
					}
					style.SetIcon(id)
				}
				button.SetStyle(style)
			}
			buttons = append(buttons, button)
		}
		rows = append(rows, tg.KeyboardInlineButtonRow{Buttons: buttons})
	}
	return &tg.ReplyInlineMarkup{Rows: rows}, nil
}
func entityList(reply bot.Reply) ([]tg.MessageEntityClass, error) {
	list := []tg.MessageEntityClass{}
	for _, e := range reply.Entities {
		switch e.Type {
		case "messageEntityBold":
			list = append(list, &tg.MessageEntityBold{Offset: e.Offset, Length: e.Length})
		case "messageEntityItalic":
			list = append(list, &tg.MessageEntityItalic{Offset: e.Offset, Length: e.Length})
		case "messageEntityCode":
			list = append(list, &tg.MessageEntityCode{Offset: e.Offset, Length: e.Length})
		case "messageEntityBlockquote":
			list = append(list, &tg.MessageEntityBlockquote{Offset: e.Offset, Length: e.Length})
		case "messageEntityTextUrl", "messageEntityTextURL":
			list = append(list, &tg.MessageEntityTextURL{Offset: e.Offset, Length: e.Length, URL: e.URL})
		case "messageEntityCustomEmoji":
			id, err := strconv.ParseInt(e.DocumentID, 10, 64)
			if err != nil {
				return nil, err
			}
			list = append(list, &tg.MessageEntityCustomEmoji{Offset: e.Offset, Length: e.Length, DocumentID: id})
		default:
			return nil, errors.New("unsupported reply text entity")
		}
	}
	return list, nil
}
func (r *flowRenderer) media(ctx context.Context, photo []byte) (tg.InputMediaClass, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.photo != nil {
		return &tg.InputMediaPhoto{ID: r.photo}, nil
	}
	file, err := uploader.NewUploader(r.api).Upload(ctx, uploader.NewUpload("banner.jpg", bytes.NewReader(photo), int64(len(photo))))
	if err != nil {
		return nil, err
	}
	return &tg.InputMediaUploadedPhoto{File: file}, nil
}
func (r *flowRenderer) remember(result tg.UpdatesClass) {
	var updates []tg.UpdateClass
	switch x := result.(type) {
	case *tg.Updates:
		updates = x.Updates
	case *tg.UpdatesCombined:
		updates = x.Updates
	}
	for _, u := range updates {
		var value tg.MessageClass
		switch x := u.(type) {
		case *tg.UpdateNewMessage:
			value = x.Message
		case *tg.UpdateEditMessage:
			value = x.Message
		}
		m, ok := value.(*tg.Message)
		if !ok {
			continue
		}
		media, ok := m.Media.(*tg.MessageMediaPhoto)
		if !ok {
			continue
		}
		photo, ok := media.Photo.(*tg.Photo)
		if ok {
			r.mu.Lock()
			r.photo = &tg.InputPhoto{ID: photo.ID, AccessHash: photo.AccessHash, FileReference: photo.FileReference}
			r.mu.Unlock()
		}
	}
}
func (r *flowRenderer) send(ctx context.Context, botID, userID, accessHash int64, eventID, editID int, reply bot.Reply) error {
	if reply.NoUpdate {
		return nil
	}
	entities, err := entityList(reply)
	if err != nil {
		return err
	}
	keyboard, err := markup(reply)
	if err != nil {
		return err
	}
	peer := &tg.InputPeerUser{UserID: userID, AccessHash: accessHash}
	var result tg.UpdatesClass
	if reply.Edit && editID != 0 {
		req := &tg.MessagesEditMessageRequest{Peer: peer, ID: editID}
		req.SetMessage(reply.Text)
		req.SetEntities(entities)
		if keyboard != nil {
			req.SetReplyMarkup(keyboard)
		}
		if len(reply.Photo) > 0 {
			media, e := r.media(ctx, reply.Photo)
			if e != nil {
				return e
			}
			req.SetMedia(media)
		}
		result, err = r.api.MessagesEditMessage(ctx, req)
	} else {
		if editID != 0 {
			_, err = r.api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{ID: []int{editID}, Revoke: true})
			if err != nil && !tgerr.Is(err, "MESSAGE_ID_INVALID") {
				return err
			}
		}
		base := replyRequest(botID, userID, accessHash, eventID, reply)
		if len(reply.Photo) > 0 {
			media, e := r.media(ctx, reply.Photo)
			if e != nil {
				return e
			}
			req := &tg.MessagesSendMediaRequest{Peer: peer, Media: media, Message: reply.Text, RandomID: base.RandomID}
			req.SetEntities(entities)
			if keyboard != nil {
				req.SetReplyMarkup(keyboard)
			}
			result, err = r.api.MessagesSendMedia(ctx, req)
		} else {
			base.SetEntities(entities)
			if keyboard != nil {
				base.SetReplyMarkup(keyboard)
			}
			result, err = r.api.MessagesSendMessage(ctx, base)
		}
	}
	if tgerr.Is(err, "MESSAGE_NOT_MODIFIED", "USER_IS_BLOCKED", "INPUT_USER_DEACTIVATED", "CHAT_WRITE_FORBIDDEN", "RANDOM_ID_DUPLICATE") {
		return nil
	}
	if err == nil {
		r.remember(result)
	}
	return err
}
func callbackFlow(self *tg.User, commands bot.Commands, renderer *flowRenderer, loadHash func(context.Context, int64, int64) (int64, bool, error)) tg.BotCallbackQueryHandler {
	return func(ctx context.Context, entities tg.Entities, up *tg.UpdateBotCallbackQuery) error {
		peer, ok := up.Peer.(*tg.PeerUser)
		if !ok || peer.UserID != up.UserID {
			return nil
		}
		name := ""
		hash := int64(0)
		if u := entities.Users[up.UserID]; u != nil && !u.Min {
			name = u.FirstName
			hash = u.AccessHash
		}
		if hash == 0 {
			var err error
			hash, _, err = loadHash(ctx, self.ID, up.UserID)
			if err != nil {
				return err
			}
		}
		reply, handled, err := commands.Callback(ctx, bot.Message{ID: up.MsgID, UserID: up.UserID, FirstName: name, BotUsername: botUsername(self), Argument: string(up.Data)})
		if err != nil {
			return err
		}
		if !handled {
			return nil
		}
		_, err = renderer.api.MessagesSetBotCallbackAnswer(ctx, &tg.MessagesSetBotCallbackAnswerRequest{QueryID: up.QueryID, Message: reply.CallbackText, Alert: reply.CallbackAlert, CacheTime: 0})
		if err != nil && !tgerr.Is(err, "QUERY_ID_INVALID") {
			return err
		}
		return renderer.send(ctx, self.ID, up.UserID, hash, int(up.QueryID), up.MsgID, reply)
	}
}
func botUsername(self *tg.User) string {
	if self.Username != "" {
		return self.Username
	}
	for _, u := range self.Usernames {
		if u.Active {
			return u.Username
		}
	}
	return ""
}
