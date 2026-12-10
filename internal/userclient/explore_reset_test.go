package userclient

import (
	"context"
	"encoding/base64"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"path/filepath"
	"testing"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func TestReviewedLanguageResetRestoresInitialState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	s := &Service{target: &tg.User{ID: 7}, events: NewJournal(), lifetime: ctx}
	english := true
	id := 0
	resets := 0
	root := func() Message {
		text := "Russian"
		if english {
			text = "English"
		}
		return Message{Text: text, Keyboard: [][]Object{{{"text": "Catalog", "type": "inlineButtonTypeCallback", "data_base64": "Y2F0"}}}}
	}
	english = false
	expected := stateID([]Message{root()})
	english = true
	s.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		switch r := in.(type) {
		case *tg.MessagesSendMessageRequest:
			id++
			m := root()
			m.ID = id
			if r.Message == "/language" {
				m = Message{ID: id, Text: "Choose", Keyboard: [][]Object{{{"text": "Русский", "type": "inlineButtonTypeCallback", "data_base64": base64.StdEncoding.EncodeToString([]byte("ru"))}}}}
			}
			s.events.add("new", m)
			var b bin.Buffer
			if err := (&tg.Updates{}).Encode(&b); err != nil {
				return err
			}
			return out.Decode(&b)
		case *tg.MessagesGetBotCallbackAnswerRequest:
			id++
			if string(r.Data) == "ru" {
				english = false
				resets++
				m := root()
				m.ID = id
				s.events.add("new", m)
			} else if string(r.Data) == "cat" {
				if english {
					t.Fatal("clicked in the wrong language")
				}
				s.events.add("new", Message{ID: id, Text: "Catalog"})
			} else {
				t.Fatal("unexpected callback")
			}
			var b bin.Buffer
			if err := (&tg.MessagesBotCallbackAnswer{}).Encode(&b); err != nil {
				return err
			}
			return out.Decode(&b)
		default:
			t.Fatalf("unexpected request %T", in)
		}
		return nil
	}))
	dir := t.TempDir()
	e := &Exploration{service: s, wake: make(chan struct{}), state: ExploreState{Mode: "replica_verification", Status: "running", Delay: .001, MaxSteps: 20, MaxDepth: 5, Report: filepath.Join(dir, "graph.json"), Trace: filepath.Join(dir, "steps.jsonl"), Nodes: map[string]Node{}, Queue: []Branch{{ID: 1, Path: []Action{{Kind: "command", Text: "/start"}, {Kind: "callback", Text: "Catalog", Data: "Y2F0", Expected: expected}}}}, ResetActions: []Action{{Kind: "command", Text: "/language"}, {Kind: "callback", Text: "Русский", Data: base64.StdEncoding.EncodeToString([]byte("ru"))}}}}
	e.run(ctx)
	if resets != 1 || e.Snapshot().Steps != 5 || len(e.Snapshot().Nodes) != 1 {
		t.Fatal("setting reset did not run exactly once", e.Snapshot())
	}
}
func TestInvalidBudgetCannotChangeResetPlan(t *testing.T) {
	s := &Service{}
	s.job = &Exploration{wake: make(chan struct{}), state: ExploreState{Mode: "replica_verification", Status: "budget_reached", MaxSteps: 10}}
	_, err := s.exploreCall(context.Background(), "resume_exploration", agentmcp.Args{MaxSteps: 10, ResetActions: []agentmcp.ResolutionAction{{Kind: "command", Text: "/language"}}})
	if err == nil || len(s.job.Snapshot().ResetActions) != 0 {
		t.Fatal("invalid resume changed settings")
	}
}
