package userclient

import (
	"context"
	"path/filepath"
	"testing"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func TestPreviouslyQueuedTopupIsNotPressed(t *testing.T) {
	e := &Exploration{}
	if _, err := e.perform(context.Background(), Action{Kind: "callback", Text: "Пополнить баланс"}, nil); err == nil || err.Error() != "consequential_action_requires_agent" {
		t.Fatal("old queued topup was executed", err)
	}
	if _, err := e.perform(context.Background(), Action{Kind: "reply", Text: "Top up"}, nil); err == nil {
		t.Fatal("English topup was executed")
	}
}
func TestRecoverableLocaleMismatchDoesNotBecomeBlocked(t *testing.T) {
	e := &Exploration{wake: make(chan struct{}), state: ExploreState{Report: filepath.Join(t.TempDir(), "graph.json")}}
	for i := 1; i <= 5; i++ {
		e.handoff(Branch{ID: i}, "replay_state_changed", []Message{{Text: "English menu"}})
	}
	for _, h := range e.Snapshot().Handoffs {
		if h.Status != "pending" {
			t.Fatal("recoverable locale mismatch blocked", h)
		}
	}
}
func TestBudgetExtensionPreservesQueueAndGraph(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &Service{lifetime: ctx}
	e := &Exploration{service: s, wake: make(chan struct{}), state: ExploreState{Mode: "replica_verification", Status: "budget_reached", Steps: 20, MaxSteps: 20, Report: filepath.Join(t.TempDir(), "graph.json"), Queue: []Branch{{ID: 7, Path: []Action{{Kind: "command", Text: "/start"}}}}, Nodes: map[string]Node{"seen": {ID: "seen"}}}}
	s.job = e
	if _, err := s.exploreCall(context.Background(), "resume_exploration", agentmcp.Args{MaxSteps: 20}); err == nil {
		t.Fatal("non-increasing budget accepted")
	}
	if _, err := s.exploreCall(context.Background(), "resume_exploration", agentmcp.Args{MaxSteps: 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wait(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	state := e.Snapshot()
	if state.MaxSteps != 30 || state.Steps != 20 || len(state.Queue) != 1 || state.Queue[0].ID != 7 || len(state.Nodes) != 1 {
		t.Fatal(state)
	}
}

func TestAgentCanRetryRestoredStateButNotAmbiguousWrites(t *testing.T) {
	for _, reason := range []string{"replay_state_changed", "keyboard_deleted_before_click", "action_failed_or_ambiguous_inspect_events_before_retry", "Telegram FLOOD_WAIT retry_after_seconds=30; no automatic retry"} {
		t.Run(reason, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			s := &Service{lifetime: ctx}
			e := &Exploration{service: s, wake: make(chan struct{}), nextID: 1, state: ExploreState{Mode: "replica_verification", Status: "needs_agent", MaxSteps: 100, Report: filepath.Join(t.TempDir(), "graph.json"), Handoffs: []Branch{{ID: 1, Status: "pending", Reason: reason, Path: []Action{{Kind: "command", Text: "/start"}}, ExpectedResult: "source-state"}}}}
			s.job = e
			_, err := s.exploreCall(context.Background(), "resume_exploration", agentmcp.Args{BranchID: 1})
			allowed := reason == "replay_state_changed" || reason == "keyboard_deleted_before_click"
			if allowed {
				if err != nil {
					t.Fatal(err)
				}
				if _, err = e.wait(context.Background(), time.Second); err != nil {
					t.Fatal(err)
				}
				state := e.Snapshot()
				if len(state.Queue) != 1 || state.Queue[0].ExpectedResult != "source-state" || state.Handoffs[0].Status != "retry_requested" {
					t.Fatal(state)
				}
			} else if err == nil {
				t.Fatal("ambiguous request was retried")
			}
		})
	}
}
