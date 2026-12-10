package userclient

import (
	"context"
	"encoding/json"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"os"
	"path/filepath"
	"testing"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func TestFloodWaitCannotBeResumedBeforeTraceDeadline(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "steps.jsonl")
	reason := "Telegram FLOOD_WAIT retry_after_seconds=1530; no automatic retry"
	at := time.Now().UTC()
	raw, _ := json.Marshal(Object{"error": reason, "time": at})
	if err := os.WriteFile(trace, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	until, err := floodRetryTime(trace, reason)
	if err != nil || !until.Equal(at.Add(1530*time.Second)) {
		t.Fatal(until, err)
	}
	s := &Service{}
	s.job = &Exploration{wake: make(chan struct{}), state: ExploreState{Status: "needs_agent", Trace: trace, Handoffs: []Branch{{ID: 1, Status: "pending", Reason: reason}}}}
	if _, err := s.exploreCall(context.Background(), "resume_exploration", agentmcp.Args{BranchID: 1}); err == nil {
		t.Fatal("FloodWait bypassed")
	}
	if len(s.job.Snapshot().Queue) != 0 || s.job.Snapshot().Handoffs[0].Status != "pending" {
		t.Fatal("early retry mutated plan")
	}
}
func TestFloodWaitProtectsAllWatchedDialogsButAllowsMetadata(t *testing.T) {
	dir := t.TempDir()
	trace := filepath.Join(dir, "steps.jsonl")
	reason := "Telegram FLOOD_WAIT retry_after_seconds=1530; no automatic retry"
	raw, _ := json.Marshal(Object{"error": reason, "time": time.Now().UTC()})
	if err := os.WriteFile(trace, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	root := &Service{dir: dir, target: &tg.User{ID: 7, Bot: true}}
	root.job = &Exploration{state: ExploreState{Trace: trace, Handoffs: []Branch{{Reason: reason, Status: "pending"}}}}
	child := &Service{sourceRoot: root, target: &tg.User{ID: 8, Bot: true}}
	root.watches = map[string]*Service{"8": child}
	reads := 0
	root.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		if _, ok := in.(*tg.UsersGetFullUserRequest); !ok {
			t.Fatalf("Telegram write reached invoker during FloodWait: %T", in)
		}
		reads++
		var b bin.Buffer
		if err := (&tg.UsersUserFull{}).Encode(&b); err != nil {
			return err
		}
		return out.Decode(&b)
	}))
	for _, s := range []*Service{root, child} {
		if _, err := s.Call(context.Background(), "send_message", agentmcp.Args{Text: "/start"}); err == nil {
			t.Fatal("account cooldown bypassed")
		}
	}
	if _, err := root.Call(context.Background(), "get_chat", agentmcp.Args{}); err != nil || reads != 1 {
		t.Fatal("metadata unexpectedly blocked", err)
	}
}
