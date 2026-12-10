package userclient

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiskReplayBeyondRingAndFault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	j, err := OpenJournal(path, "7")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 140; i++ {
		j.add("new", Message{ID: i, Text: "saved"})
	}
	events, last, _, err := j.read(0, 5)
	if err != nil || last != 140 || len(events) != 5 || events[0].Cursor != 1 {
		t.Fatal(events, last, err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	j.add("new", Message{ID: 141})
	if _, _, _, err = j.read(140, 5); err == nil {
		t.Fatal("journal failure was hidden")
	}
}
func TestRestartRequiresAgentInsteadOfReplaying(t *testing.T) {
	dir := t.TempDir()
	run := filepath.Join(dir, "explorations", "001")
	if err := os.MkdirAll(run, 0700); err != nil {
		t.Fatal(err)
	}
	state := ExploreState{SourceChat: "7", TargetChat: "7", Status: "running", Delay: 1, Nodes: map[string]Node{}, Active: &Branch{ID: 5, Path: []Action{{Kind: "command", Text: "/start"}}}}
	data, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(run, "graph.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	s := &Service{dir: dir}
	if err := s.restoreExploration(); err != nil {
		t.Fatal(err)
	}
	restored := s.job.Snapshot()
	if restored.Status != "needs_agent" || len(restored.Handoffs) != 1 || restored.Handoffs[0].ID != 5 || s.job.nextID < 5 {
		t.Fatal(restored)
	}
	if s.job.cancel != nil {
		t.Fatal("restoration launched a writer")
	}
}
func TestWaitCancellationAndDuplicateStuckStates(t *testing.T) {
	j := NewJournal()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := j.batch(ctx, 0, 20, time.Second); err == nil {
		t.Fatal("wait ignores cancellation")
	}
	dir := t.TempDir()
	e := &Exploration{wake: make(chan struct{}), state: ExploreState{Report: filepath.Join(dir, "graph.json")}}
	for i := 0; i < 4; i++ {
		e.handoff(Branch{ID: i + 1}, "possible_fsm_input", []Message{{Text: "Введите количество:"}})
	}
	if e.Snapshot().Handoffs[3].Status != "blocked" {
		t.Fatal("unbounded stuck FSM retries")
	}
}
