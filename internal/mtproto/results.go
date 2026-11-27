package mtproto

import (
	"context"
	"errors"

	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
)

// The manager executes command handlers while consuming its own input queue.
// Feeding an RPC result back synchronously can deadlock a full queue during a batch.
type rpcResults chan tg.UpdatesClass

var errBacklogFull = errors.New("Telegram RPC update backlog full; restart to recover from checkpoint")

func (q rpcResults) enqueue(ctx context.Context, result tg.UpdatesClass) error {
	select {
	case q <- result:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		return errBacklogFull
	}
}

func (q rpcResults) drain(ctx context.Context, handle func(context.Context, tg.UpdatesClass) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result := <-q:
			if err := handle(ctx, result); err != nil {
				// The manager publishes its own terminal error through the errgroup.
				if errors.Is(err, updates.ErrStopped) {
					<-ctx.Done()
					return nil
				}
				return err
			}
		}
	}
}
