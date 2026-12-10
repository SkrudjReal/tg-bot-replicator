package userclient

import (
	"context"
	"github.com/gotd/td/tg"
	"path/filepath"
	"testing"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func TestUnwatchDoesNotWaitForWorkerWhileHoldingRegistry(t *testing.T) {
	root := &Service{dir: t.TempDir(), target: &tg.User{ID: 7}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	child := &Service{sourceRoot: root, target: &tg.User{ID: 8}}
	child.job = &Exploration{cancel: cancel, done: done, wake: make(chan struct{}), state: ExploreState{Status: "running", Report: filepath.Join(t.TempDir(), "graph.json")}}
	root.watches = map[string]*Service{"8": child}
	go func() { <-ctx.Done(); root.watchMu.Lock(); root.watchMu.Unlock(); close(done) }()
	finished := make(chan error, 1)
	go func() {
		_, err := root.watchCall(context.Background(), "unwatch_chat", agentmcp.Args{Chat: "8"})
		finished <- err
	}()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("unwatch held registry while waiting for worker")
	}
}
