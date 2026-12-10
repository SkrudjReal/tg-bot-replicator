package userclient

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"tg-bot-replicator/internal/agentmcp"
)

type Service struct {
	mediaMu          sync.Mutex
	mediaBatchMu     sync.Mutex
	mediaLoaded      bool
	mediaQueue       mediaQueue
	decider          navigationDecider
	client           *telegram.Client
	api              *tg.Client
	self, target     *tg.User
	dir              string
	events           *Journal
	inlineMu         sync.Mutex
	inline           map[int64]map[string]bool
	inlineOrder      []int64
	watchMu          sync.Mutex
	watches          map[string]*Service
	sourceRoot       *Service
	restoringWatches bool
	lifetime         context.Context
	jobMu            sync.Mutex
	job              *Exploration
}

func identity(u *tg.User) Object {
	primary := u.Username
	active := []string{}
	for _, alias := range u.Usernames {
		if alias.Active {
			active = append(active, alias.Username)
			if primary == "" {
				primary = alias.Username
			}
		}
	}
	return Object{"id": decimal(u.ID), "username": primary, "active_usernames": active, "first_name": u.FirstName, "is_bot": u.Bot}
}
func (s *Service) peer() *tg.InputPeerUser {
	return &tg.InputPeerUser{UserID: s.target.ID, AccessHash: s.target.AccessHash}
}
func (s *Service) user() *tg.InputUser {
	return &tg.InputUser{UserID: s.target.ID, AccessHash: s.target.AccessHash}
}
func randomID() int64 { var b [8]byte; rand.Read(b[:]); return int64(binary.LittleEndian.Uint64(b[:])) }
func (s *Service) messages(ctx context.Context, ids []int) ([]*tg.Message, error) {
	if len(ids) == 0 || len(ids) > 20 {
		return nil, errors.New("provide 1 to 20 message IDs")
	}
	refs := make([]tg.InputMessageClass, len(ids))
	for i, id := range ids {
		refs[i] = &tg.InputMessageID{ID: id}
	}
	page, err := s.api.MessagesGetMessages(ctx, refs)
	if err != nil {
		return nil, err
	}
	data, ok := page.AsModified()
	if !ok {
		return nil, errors.New("no messages returned")
	}
	found := map[int]*tg.Message{}
	for _, item := range data.GetMessages() {
		if m, ok := targetMessage(item, s.target.ID); ok {
			found[m.ID] = m
		}
	}
	ms := make([]*tg.Message, 0, len(ids))
	for _, id := range ids {
		m, ok := found[id]
		if !ok {
			return nil, errors.New("message not found in the target dialog")
		}
		ms = append(ms, m)
	}
	return ms, nil
}
func (s *Service) paged(page tg.MessagesMessagesClass, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	data, ok := page.AsModified()
	if !ok {
		return nil, errors.New("unexpected unchanged message page")
	}
	ms := []Message{}
	for _, item := range data.GetMessages() {
		if m, ok := targetMessage(item, s.target.ID); ok {
			if err := s.rememberMedia(m); err != nil {
				return nil, err
			}
			ms = append(ms, view(m))
		}
	}
	return Object{"messages": ms}, nil
}
func (s *Service) send(ctx context.Context, text string, replyTo int) (any, error) {
	req := &tg.MessagesSendMessageRequest{Peer: s.peer(), Message: text, RandomID: randomID()}
	if replyTo != 0 {
		req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: replyTo})
	}
	return sent(s.api.MessagesSendMessage(ctx, req))
}
func sent(result tg.UpdatesClass, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	ids := []int{}
	visit := func(u tg.UpdateClass) {
		switch x := u.(type) {
		case *tg.UpdateMessageID:
			ids = append(ids, x.ID)
		case *tg.UpdateEditMessage:
			if m, ok := x.Message.(*tg.Message); ok {
				ids = append(ids, m.ID)
			}
		case *tg.UpdateNewMessage:
			if m, ok := x.Message.(*tg.Message); ok && m.Out {
				ids = append(ids, m.ID)
			}
		}
	}
	switch u := result.(type) {
	case *tg.UpdateShortSentMessage:
		ids = append(ids, u.ID)
	case *tg.Updates:
		for _, v := range u.Updates {
			visit(v)
		}
	case *tg.UpdatesCombined:
		for _, v := range u.Updates {
			visit(v)
		}
	case *tg.UpdateShort:
		visit(u.Update)
	}
	seen := map[int]bool{}
	unique := []int{}
	for _, id := range ids {
		if !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	return Object{"accepted": true, "message_ids": unique, "result_type": result.TypeName()}, nil
}
func (s *Service) Call(ctx context.Context, name string, a agentmcp.Args) (value any, err error) {
	if telegramWrite(name) || name == "start_exploration" || name == "resume_exploration" {
		if err := s.checkFloodWait(); err != nil {
			return nil, err
		}
	}
	if name == "watch_chat" || name == "list_watches" || name == "unwatch_chat" {
		return s.watchCall(ctx, name, a)
	}
	if a.Chat != "" && a.Chat != decimal(s.target.ID) {
		s.watchMu.Lock()
		child := s.watches[a.Chat]
		s.watchMu.Unlock()
		if child == nil {
			return nil, errors.New("chat is not watched; call watch_chat first")
		}
		a.Chat = ""
		return child.Call(ctx, name, a)
	}
	if name == "send_message" || name == "click_button" || name == "raw_call" || name == "reply_message" || name == "send_file" || name == "edit_message" || name == "delete_messages" || name == "forward_messages" || name == "copy_message" || name == "send_inline_bot_result" {
		s.jobMu.Lock()
		job := s.job
		s.jobMu.Unlock()
		if job != nil && job.Snapshot().Status == "running" {
			return nil, errors.New("executor owns this dialog; stop it before manual writes")
		}
	}
	if name == "start_exploration" || name == "exploration_status" || name == "wait_exploration" || name == "resume_exploration" || name == "stop_exploration" {
		return s.exploreCall(ctx, name, a)
	}
	// Telegram server error class and wait are actionable without exposing requests.
	defer func() {
		if rpc, ok := tgerr.As(err); ok {
			if rpc.Type == "FLOOD_WAIT" {
				err = fmt.Errorf("FLOOD_WAIT: retry_after_seconds=%d", rpc.Argument)
			} else {
				err = fmt.Errorf("Telegram %s (%d)", rpc.Type, rpc.Code)
			}
		}
	}()
	if a.Limit == 0 {
		a.Limit = 20
	}
	switch name {
	case "get_media_queue":
		return s.mediaQueueInfo(a.Skip, a.Limit)
	case "download_queued_media":
		return s.downloadQueuedMedia(ctx, a.Limit, a.RetryFailed, s.downloadMediaEntry)
	case "luna_preview":
		return s.lunaPreview(ctx, a)
	case "get_me":
		return Object{"user": identity(s.self), "target": identity(s.target), "luna_available": s.navigationDecider() != nil}, nil
	case "list_sessions":
		return Object{"sessions": []Object{identity(s.self)}, "target": identity(s.target)}, nil
	case "resolve_username":
		return identity(s.target), nil
	case "get_chat":
		full, err := s.api.UsersGetFullUser(ctx, s.user())
		if err != nil {
			return nil, err
		}
		out := identity(s.target)
		out["about"] = full.FullUser.About
		commands := []Object{}
		for _, cmd := range full.FullUser.BotInfo.Commands {
			commands = append(commands, Object{"command": cmd.Command, "description": cmd.Description})
		}
		out["commands"] = commands
		path, err := s.exportCommandMenu(full.FullUser.BotInfo.Commands)
		if err != nil {
			return nil, err
		}
		out["commands_file"] = path
		return out, nil
	case "get_history", "get_message_context":
		before := 0
		if s.events != nil {
			before = s.events.cursor()
		}
		req := &tg.MessagesGetHistoryRequest{Peer: s.peer(), OffsetID: a.OffsetID, Limit: a.Limit}
		if name == "get_message_context" {
			if _, err := s.messages(ctx, []int{a.MessageID}); err != nil {
				return nil, err
			}
			req.OffsetID = a.MessageID
			req.AddOffset = -(a.Limit + 1) / 2
		}
		value, err := s.paged(s.api.MessagesGetHistory(ctx, req))
		if err != nil {
			return nil, err
		}
		if name == "get_history" && a.OffsetID == 0 && s.events != nil {
			out := value.(Object)
			cursor, recovered, err := s.events.recoverSnapshot(before, out["messages"].([]Message))
			if err != nil {
				return nil, err
			}
			out["cursor"] = cursor
			out["snapshot_recovered"] = recovered
		}
		return value, nil
	case "search_messages":
		return s.paged(s.api.MessagesSearch(ctx, &tg.MessagesSearchRequest{Peer: s.peer(), Q: a.Query, Filter: &tg.InputMessagesFilterEmpty{}, OffsetID: a.OffsetID, Limit: a.Limit}))
	case "get_messages":
		ms, err := s.messages(ctx, a.MessageIDs)
		if err != nil {
			return nil, err
		}
		out := []Message{}
		for _, m := range ms {
			out = append(out, view(m))
		}
		return out, nil
	case "send_message":
		return s.send(ctx, a.Text, 0)
	case "send_file":
		return s.sendFile(ctx, a.Filename, a.Text, a.AsPhoto)
	case "delete_messages", "forward_messages", "copy_message":
		ids := a.MessageIDs
		if name == "copy_message" {
			ids = []int{a.MessageID}
		}
		ms, err := s.messages(ctx, ids)
		if err != nil {
			return nil, err
		}
		if name == "delete_messages" {
			for _, m := range ms {
				if !m.Out {
					return nil, errors.New("deletion requires outgoing target messages")
				}
			}
			_, err := s.api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{Revoke: true, ID: ids})
			return Object{"revoked": ids}, err
		}
		randomIDs := make([]int64, len(ids))
		for i := range ids {
			randomIDs[i] = randomID()
		}
		return sent(s.api.MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{FromPeer: s.peer(), ToPeer: s.peer(), ID: ids, RandomID: randomIDs, DropAuthor: name == "copy_message"}))
	case "get_updates":
		// An omitted cursor takes a fresh snapshot, including after ring eviction.
		cursor := s.events.cursor()
		if a.Cursor != nil {
			cursor = *a.Cursor
		}
		events, last, _, err := s.events.read(cursor, a.Limit)
		if len(events) > 0 {
			cursor = events[len(events)-1].Cursor
		}
		return Object{"cursor": cursor, "latest_cursor": last, "events": events}, err
	case "read_events":
		cursor := 0
		if a.Cursor != nil {
			cursor = *a.Cursor
		}
		return s.events.batch(ctx, cursor, a.Limit, time.Duration(a.Timeout)*time.Second)
	case "chat_snapshot":
		messages, err := s.events.snapshot()
		return Object{"messages": messages, "cursor": s.events.cursor()}, err
	case "wait_for_reply":
		secs := a.Timeout
		if secs == 0 {
			secs = 15
		}
		if a.Cursor == nil {
			return nil, errors.New("cursor required")
		}
		return s.events.wait(ctx, *a.Cursor, a.AfterID, time.Duration(secs)*time.Second)
	case "get_inline_bot_results", "send_inline_bot_result":
		return s.inlineCall(ctx, name, a)
	case "raw_search", "raw_describe", "raw_call":
		return s.raw(ctx, name, a)
	}
	ms, err := s.messages(ctx, []int{a.MessageID})
	if err != nil {
		return nil, err
	}
	m := ms[0]
	switch name {
	case "get_keyboard":
		v := view(m)
		return Object{"markup": v.Markup, "keyboard": v.Keyboard}, nil
	case "mark_as_read":
		_, err := s.api.MessagesReadHistory(ctx, &tg.MessagesReadHistoryRequest{Peer: s.peer(), MaxID: m.ID})
		return Object{"read_through": m.ID}, err
	case "click_button":
		return s.click(ctx, m, a.Row, a.Column)
	case "get_media_info":
		return Object{"message_id": m.ID, "media": view(m).Media}, nil
	case "download_media":
		return s.download(ctx, m)
	case "reply_message":
		return s.send(ctx, a.Text, m.ID)
	case "edit_message":
		if !m.Out {
			return nil, errors.New("only your outgoing target messages can be edited")
		}
		req := &tg.MessagesEditMessageRequest{Peer: s.peer(), ID: m.ID}
		req.SetMessage(a.Text)
		return sent(s.api.MessagesEditMessage(ctx, req))
	case "send_reaction":
		req := &tg.MessagesSendReactionRequest{Peer: s.peer(), MsgID: m.ID}
		reactions := []tg.ReactionClass{}
		if a.Emoji != "" && a.DocumentID != "" {
			return nil, errors.New("choose emoji or document_id")
		}
		if a.DocumentID != "" {
			id, err := strconv.ParseInt(a.DocumentID, 10, 64)
			if err != nil || id == 0 {
				return nil, errors.New("invalid decimal document_id")
			}
			reactions = append(reactions, &tg.ReactionCustomEmoji{DocumentID: id})
		}
		if a.Emoji != "" {
			reactions = append(reactions, &tg.ReactionEmoji{Emoticon: a.Emoji})
		}
		req.SetReaction(reactions)
		return sent(s.api.MessagesSendReaction(ctx, req))
	}
	return nil, errors.New("unknown tool")
}
