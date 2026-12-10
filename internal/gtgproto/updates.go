package gtgproto

import (
	"context"
	"errors"

	"github.com/i-execute/GTG/tlpack"
	"tg-bot-replicator/internal/bot"
)

func (r *runtime) ingest(o *tlpack.Object) {
	for _, v := range list(o, "users") {
		user, _ := v.Object()
		if user == nil || user.Plan().Name != "user" {
			continue
		}
		id := number(user, "id")
		r.data.names[id] = text(user, "first_name")
		if !flag(user, "min") {
			if hash, ok := field(user, "access_hash").Int64(); ok {
				r.data.hashes[id] = hash
			}
		}
	}
}

func (r *runtime) apply(ctx context.Context, o *tlpack.Object) error {
	if o == nil {
		return errors.New("empty GTG update")
	}
	r.ingest(o)
	switch o.Plan().Name {
	case "updatesTooLong":
		return r.recover(ctx)
	case "updates", "updatesCombined":
		start := number(o, "seq_start")
		if start == 0 {
			start = number(o, "seq")
		}
		if start > int64(r.data.account.Updates.Seq)+1 {
			if err := r.recover(ctx); err != nil {
				return err
			}
		}
		for _, v := range list(o, "updates") {
			u, _ := v.Object()
			if err := r.apply(ctx, u); err != nil {
				return err
			}
		}
		if seq := int32(number(o, "seq")); seq > r.data.account.Updates.Seq {
			r.data.account.Updates.Seq = seq
		}
		if date := int32(number(o, "date")); date > r.data.account.Updates.Date {
			r.data.account.Updates.Date = date
		}
		return nil
	case "updateShort":
		if err := r.apply(ctx, nested(o, "update")); err != nil {
			return err
		}
		if date := int32(number(o, "date")); date > r.data.account.Updates.Date {
			r.data.account.Updates.Date = date
		}
		return nil
	case "updateBotCallbackQuery":
		return r.callback(ctx, o)
	}
	pts, count := int32(number(o, "pts")), int32(number(o, "pts_count"))
	if pts > 0 {
		if pts <= r.data.account.Updates.PTS {
			return nil
		}
		if r.data.account.Updates.PTS != 0 && pts != r.data.account.Updates.PTS+count {
			if err := r.recover(ctx); err != nil {
				return err
			}
			if pts <= r.data.account.Updates.PTS {
				return nil
			}
			if pts != r.data.account.Updates.PTS+count {
				return errors.New("GTG update gap remains after recovery")
			}
		}
	}
	switch o.Plan().Name {
	case "updateNewMessage":
		if err := r.message(ctx, nested(o, "message")); err != nil {
			return err
		}
	case "updateShortMessage":
		if !flag(o, "out") {
			if err := r.dispatch(ctx, number(o, "user_id"), int32(number(o, "id")), text(o, "message")); err != nil {
				return err
			}
		}
	}
	if pts > r.data.account.Updates.PTS {
		r.data.account.Updates.PTS = pts
	}
	return nil
}

func (r *runtime) message(ctx context.Context, o *tlpack.Object) error {
	if o == nil || o.Plan().Name != "message" || flag(o, "out") || flag(o, "post") {
		return nil
	}
	peer := nested(o, "peer_id")
	if peer == nil || peer.Plan().Name != "peerUser" {
		return nil
	}
	return r.dispatch(ctx, number(peer, "user_id"), int32(number(o, "id")), text(o, "message"))
}

func (r *runtime) dispatch(ctx context.Context, userID int64, messageID int32, body string) error {
	if userID == r.botID || userID <= 0 {
		return nil
	}
	reply, handled, err := r.commands.Dispatch(ctx, r.username, body, bot.Message{UserID: userID, ID: int(messageID), FirstName: r.data.names[userID], BotUsername: r.username})
	if err != nil || !handled {
		return err
	}
	return r.render.send(ctx, r.botID, userID, r.data.hashes[userID], int64(messageID), 0, reply)
}

func (r *runtime) callback(ctx context.Context, o *tlpack.Object) error {
	peer := nested(o, "peer")
	userID := number(o, "user_id")
	queryID := number(o, "query_id")
	if peer == nil || peer.Plan().Name != "peerUser" || number(peer, "user_id") != userID {
		return nil
	}
	if r.data.seen(queryID) {
		return nil
	}
	data, _ := field(o, "data").Bytes()
	reply, handled, err := r.commands.Callback(ctx, bot.Message{UserID: userID, ID: int(number(o, "msg_id")), Argument: string(data), FirstName: r.data.names[userID], BotUsername: r.username})
	if err != nil {
		return err
	}
	fields := map[string]tlpack.Value{"query_id": tlpack.VInt64(queryID), "cache_time": tlpack.VInt32(0)}
	if reply.CallbackText != "" {
		fields["message"] = tlpack.VString(reply.CallbackText)
	}
	if reply.CallbackAlert {
		fields["alert"] = tlpack.VTrue()
	}
	_, err = r.api.InvokeObject(ctx, "messages.setBotCallbackAnswer", fields)
	if err != nil && !rpcIs(err, "QUERY_ID_INVALID") {
		return err
	}
	if handled {
		if err = r.render.send(ctx, r.botID, userID, r.data.hashes[userID], queryID, int32(number(o, "msg_id")), reply); err != nil {
			return err
		}
	}
	r.data.mark(queryID)
	return nil
}

func (r *runtime) recover(ctx context.Context) error {
	if r.data.account.Updates.Date == 0 {
		result, err := r.api.InvokeObject(ctx, "updates.getState", nil)
		if err != nil {
			return err
		}
		if err = r.adoptState(result.Object()); err != nil {
			return err
		}
		return r.data.save()
	}
	for i := 0; i < 100; i++ {
		checkpoint := r.data.account.Updates
		result, err := r.api.InvokeObject(ctx, "updates.getDifference", map[string]tlpack.Value{"pts": tlpack.VInt32(checkpoint.PTS), "qts": tlpack.VInt32(checkpoint.QTS), "date": tlpack.VInt32(checkpoint.Date)})
		if err != nil {
			return err
		}
		o := result.Object()
		if o == nil {
			return errors.New("empty GTG difference")
		}
		r.ingest(o)
		switch o.Plan().Name {
		case "updates.differenceEmpty":
			r.data.account.Updates.Date = int32(number(o, "date"))
			r.data.account.Updates.Seq = int32(number(o, "seq"))
			return r.data.save()
		case "updates.differenceTooLong":
			return errors.New("GTG difference too long; explicit recovery required")
		case "updates.difference", "updates.differenceSlice":
			for _, v := range list(o, "new_messages") {
				message, _ := v.Object()
				if err = r.message(ctx, message); err != nil {
					return err
				}
			}
			for _, v := range list(o, "other_updates") {
				update, _ := v.Object()
				if update != nil && update.Plan().Name == "updateBotCallbackQuery" {
					if err = r.callback(ctx, update); err != nil {
						return err
					}
				}
			}
			state := nested(o, "state")
			if o.Plan().Name == "updates.differenceSlice" {
				state = nested(o, "intermediate_state")
			}
			if err = r.adoptState(state); err != nil {
				return err
			}
			if err = r.data.save(); err != nil {
				return err
			}
			if o.Plan().Name == "updates.difference" {
				return nil
			}
		default:
			return errors.New("unsupported GTG difference result")
		}
	}
	return errors.New("GTG difference recovery exceeded page limit")
}

func (r *runtime) adoptState(o *tlpack.Object) error {
	if o == nil || o.Plan().Name != "updates.state" {
		return errors.New("invalid GTG updates state")
	}
	checkpoint := &r.data.account.Updates
	pts, qts, seq, date := int32(number(o, "pts")), int32(number(o, "qts")), int32(number(o, "seq")), int32(number(o, "date"))
	if pts < checkpoint.PTS || qts < checkpoint.QTS || seq < checkpoint.Seq || date < checkpoint.Date {
		return errors.New("GTG update checkpoint moved backwards")
	}
	checkpoint.PTS = pts
	checkpoint.QTS = qts
	checkpoint.Seq = seq
	checkpoint.Date = date
	return nil
}
