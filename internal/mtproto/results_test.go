package mtproto

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

func TestRPCBacklog(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	q := make(rpcResults, 2)
	a, b := &tg.UpdateShortSentMessage{ID: 1}, &tg.UpdateShortSentMessage{ID: 2}
	if err := q.enqueue(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := q.enqueue(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := q.enqueue(ctx, a); !errors.Is(err, errBacklogFull) {
		t.Errorf("full queue: %v", err)
	}
	var results []tg.UpdatesClass
	err := q.drain(ctx, func(ctx context.Context, r tg.UpdatesClass) error {
		results = append(results, r)
		if len(results) == 2 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(results) != 2 || results[0] != a || results[1] != b {
		t.Fatalf("drain order or cancellation failed: %v", err)
	}
}
