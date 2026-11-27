package userclient

import (
	"context"
	"errors"
	"strconv"

	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/agentmcp"
)

func (s *Service) click(ctx context.Context, m *tg.Message, row, col int) (any, error) {
	if row < 0 || col < 0 {
		return nil, errors.New("indices must be nonnegative")
	}
	switch k := m.ReplyMarkup.(type) {
	case *tg.ReplyInlineMarkup:
		if row >= len(k.Rows) || col >= len(k.Rows[row].Buttons) {
			break
		}
		b := k.Rows[row].Buttons[col]
		cb, ok := b.Type.(*tg.InlineButtonTypeCallback)
		if !ok {
			return nil, errors.New("this inline button requires its native Telegram UI")
		}
		if cb.RequiresPassword {
			return nil, errors.New("this callback requires Telegram's interactive password flow")
		}
		req := &tg.MessagesGetBotCallbackAnswerRequest{Peer: s.peer(), MsgID: m.ID}
		req.SetData(cb.Data)
		answer, err := s.api.MessagesGetBotCallbackAnswer(ctx, req)
		if err != nil {
			return nil, err
		}
		return Object{"alert": answer.Alert, "message": answer.Message, "url": publicURL(answer.URL)}, nil
	case *tg.ReplyKeyboardMarkup:
		if row >= len(k.Rows) || col >= len(k.Rows[row].Buttons) {
			break
		}
		b := k.Rows[row].Buttons[col]
		if _, ok := b.Type.(*tg.ButtonTypeDefault); !ok {
			return nil, errors.New("this reply button requires its native Telegram UI")
		}
		return s.send(ctx, b.Text, 0)
	}
	return nil, errors.New("button not found on current message")
}

func (s *Service) inlineCall(ctx context.Context, name string, a agentmcp.Args) (any, error) {
	if name == "get_inline_bot_results" {
		res, err := s.api.MessagesGetInlineBotResults(ctx, &tg.MessagesGetInlineBotResultsRequest{Bot: s.user(), Peer: s.peer(), Query: a.Query, Offset: a.Offset})
		if err != nil {
			return nil, err
		}
		ids := map[string]bool{}
		list := []Object{}
		for _, r := range res.Results {
			if len(list) >= 100 {
				break
			}
			item := Object{"id": r.GetID(), "type": r.GetType()}
			switch x := r.(type) {
			case *tg.BotInlineResult:
				item["title"] = x.Title
				item["description"] = x.Description
			case *tg.BotInlineMediaResult:
				item["title"] = x.Title
				item["description"] = x.Description
			}
			list = append(list, item)
			ids[r.GetID()] = true
		}
		s.inlineMu.Lock()
		if _, exists := s.inline[res.QueryID]; !exists {
			s.inlineOrder = append(s.inlineOrder, res.QueryID)
		}
		s.inline[res.QueryID] = ids
		if len(s.inlineOrder) > 32 {
			delete(s.inline, s.inlineOrder[0])
			s.inlineOrder = s.inlineOrder[1:]
		}
		s.inlineMu.Unlock()
		return Object{"query_id": decimal(res.QueryID), "next_offset": res.NextOffset, "results": list}, nil
	}
	id, err := strconv.ParseInt(a.QueryID, 10, 64)
	s.inlineMu.Lock()
	allowed := s.inline[id][a.ResultID]
	s.inlineMu.Unlock()
	if err != nil || !allowed {
		return nil, errors.New("query/result not in this target's recent inline results")
	}
	return sent(s.api.MessagesSendInlineBotResult(ctx, &tg.MessagesSendInlineBotResultRequest{Peer: s.peer(), QueryID: id, ID: a.ResultID, RandomID: randomID()}))
}
