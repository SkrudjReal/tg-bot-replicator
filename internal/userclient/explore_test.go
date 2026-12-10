package userclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"os"
	"path/filepath"
	"testing"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func TestPersistentBurstAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	j, err := OpenJournal(path, "7")
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{target: &tg.User{ID: 7}, events: j}
	s.observe(&tg.UpdateShortMessage{UserID: 8, ID: 500, Message: "private-other-chat"})
	s.observe(&tg.UpdateShortMessage{UserID: 7, ID: 1, Message: "one"})
	s.observe(&tg.UpdateShortMessage{UserID: 7, ID: 2, Message: "two"})
	s.observe(&tg.UpdateShort{Update: &tg.UpdateEditMessage{Message: &tg.Message{ID: 1, PeerID: &tg.PeerUser{UserID: 7}, Message: "edited"}}})
	s.observe(&tg.UpdateShort{Update: &tg.UpdateDeleteMessages{Messages: []int{1, 999}}})
	batch, err := j.batch(context.Background(), 0, 20, 0)
	if err != nil || len(batch.(Object)["events"].([]Event)) != 4 {
		t.Fatal(batch, err)
	}
	restored, err := OpenJournal(path, "7")
	if err != nil {
		t.Fatal(err)
	}
	messages, err := restored.snapshot()
	if err != nil || len(messages) != 1 || messages[0].ID != 2 || restored.cursor() != 4 {
		t.Fatal(messages, err)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0600 {
		t.Fatal("journal not private")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) == "" {
		t.Fatal("missing journal")
	}
	restored.gap()
	if _, _, _, err := restored.read(0, 20); err == nil {
		t.Fatal("gap not reported")
	}
}
func TestActionTimingIgnoresWallClockJump(t *testing.T) {
	dir := t.TempDir()
	s := &Service{target: &tg.User{ID: 7}, events: NewJournal()}
	s.api = tg.NewClient(invoke(func(_ context.Context, _ bin.Encoder, out bin.Decoder) error {
		s.events.add("new", Message{ID: 1, Text: "reply"})
		s.events.mu.Lock()
		s.events.events[0].Time = s.events.events[0].Time.Add(3 * time.Second)
		s.events.mu.Unlock()
		var encoded bin.Buffer
		if err := (&tg.Updates{}).Encode(&encoded); err != nil {
			return err
		}
		return out.Decode(&encoded)
	}))
	e := &Exploration{service: s, wake: make(chan struct{}), state: ExploreState{MaxSteps: 1, Report: filepath.Join(dir, "graph.json"), Trace: filepath.Join(dir, "steps.jsonl")}}
	if _, err := e.perform(context.Background(), Action{Kind: "command", Text: "/start"}, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(e.state.Trace)
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Clock   string   `json:"timing_clock"`
		First   *float64 `json:"first_update_ms"`
		Elapsed float64  `json:"elapsed_ms"`
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Clock != "monotonic" || entry.First == nil || *entry.First < 0 || *entry.First > entry.Elapsed {
		t.Fatalf("wall-clock jump distorted response latency: %+v", entry)
	}
}

func TestDeleteBeforeDelayedReplyKeepsFirstReplyWindow(t *testing.T) {
	j := NewJournal()
	j.add("new", Message{ID: 1, Text: "old keyboard"})
	before := j.cursor()
	j.remove([]int{1})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(600 * time.Millisecond):
			j.add("new", Message{ID: 2, Text: "Введите количество:"})
		}
	}()
	e := &Exploration{service: &Service{events: j}}
	messages, events, err := e.collect(ctx, before)
	if err != nil || len(messages) != 1 || messages[0].ID != 2 {
		t.Fatal("deletion shortened the first-reply window", messages, err)
	}
	if len(events) != 2 || events[0].Kind != "delete" || events[1].Kind != "new" {
		t.Fatal("lost deletion or delayed prompt", events)
	}
}

func TestSelectedChatsAndDeletionIsolation(t *testing.T) {
	a := &Service{target: &tg.User{ID: 7}, events: NewJournal()}
	b := &Service{target: &tg.User{ID: 8}, events: NewJournal()}
	a.watches = map[string]*Service{"8": b}
	a.observe(&tg.UpdateShortMessage{UserID: 8, ID: 42, Message: "selected"})
	if a.events.cursor() != 0 || b.events.cursor() != 1 {
		t.Fatal("chat routing")
	}
	a.observe(&tg.UpdateShort{Update: &tg.UpdateDeleteMessages{Messages: []int{42}}})
	if a.events.cursor() != 0 || b.events.cursor() != 2 {
		t.Fatal("delete routing")
	}
}
func TestExecutorFSMRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := &Service{target: &tg.User{ID: 7}, events: NewJournal(), dir: t.TempDir(), lifetime: ctx}
	s.decider = decisionFunc(func(_ context.Context, _ []string, options map[string]string) (navigationChoice, error) {
		for _, label := range []string{"Quantity", "Help"} {
			for id, description := range options {
				if description == "callback: "+label || description == "reply: "+label {
					return navigationChoice{ID: id, Confidence: .5}, nil
				}
			}
		}
		t.Fatal("no expected Luna candidate", options)
		return navigationChoice{}, nil
	})
	id := 0
	encoded := func(v tg.UpdatesClass, out bin.Decoder) error {
		var b bin.Buffer
		if err := v.Encode(&b); err != nil {
			return err
		}
		return out.Decode(&b)
	}
	key := func(text, typ, data string) Object {
		return Object{"text": text, "type": typ, "data_base64": base64.StdEncoding.EncodeToString([]byte(data))}
	}
	s.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		switch req := in.(type) {
		case *tg.UsersGetFullUserRequest:
			f := &tg.UsersUserFull{}
			var b bin.Buffer
			if err := f.Encode(&b); err != nil {
				return err
			}
			return out.Decode(&b)
		case *tg.MessagesSendMessageRequest:
			id++
			m := Message{ID: id, Text: "Done"}
			switch req.Message {
			case "/start", "2":
				m.Text = "Menu"
				m.Keyboard = [][]Object{{key("Quantity", "inlineButtonTypeCallback", "qty"), {"text": "Site", "type": "inlineButtonTypeUrl", "url": "https://example.com"}}, {key("Help", "buttonTypeDefault", "")}}
			case "Help":
				m.Text = "Help page"
			}
			s.events.add("new", m)
			return encoded(&tg.Updates{}, out)
		case *tg.MessagesGetBotCallbackAnswerRequest:
			if string(req.Data) != "qty" {
				t.Fatalf("URL or wrong button clicked: %q", req.Data)
			}
			id++
			s.events.add("new", Message{ID: id, Text: "Введите количество:"})
			// A second message proves that a burst, not only one message, is retained.
			id++
			s.events.add("new", Message{ID: id, Text: "Минимум 1"})
			var b bin.Buffer
			if err := (&tg.MessagesBotCallbackAnswer{}).Encode(&b); err != nil {
				return err
			}
			return out.Decode(&b)
		default:
			t.Fatalf("unexpected Telegram request %T", req)
		}
		return nil
	}))
	if _, err := s.exploreCall(ctx, "start_exploration", agentmcp.Args{Delay: .001, MaxSteps: 30}); err != nil {
		t.Fatal(err)
	}
	value, err := s.job.wait(ctx, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	state := value.(ExploreState)
	if state.Status != "needs_agent" || state.Navigation != "luna" || len(state.Queue) != 0 || len(state.Handoffs) != 1 {
		t.Fatalf("%+v", state)
	}
	branch := state.Handoffs[0]
	for _, b := range state.Handoffs {
		if b.Reason == "possible_fsm_input" {
			branch = b
		}
	}
	if branch.Reason != "possible_fsm_input" || len(branch.Messages) != 2 {
		t.Fatal(branch)
	}
	if len(state.Nodes) < 2 {
		t.Fatal("menu or FSM screen missing")
	}
	// The main agent supplies input; the fixture decider resumes ordinary navigation.
	_, err = s.exploreCall(ctx, "resume_exploration", agentmcp.Args{BranchID: branch.ID, Actions: []agentmcp.ResolutionAction{{Kind: "input", Text: "2"}}})
	if err != nil {
		t.Fatal(err)
	}
	value, err = s.job.wait(ctx, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	state = value.(ExploreState)
	if state.Status != "needs_agent" {
		t.Fatalf("%+v", state)
	}
	for rounds := 0; rounds < 4 && state.Status == "needs_agent"; rounds++ {
		var pending *Branch
		for i := range state.Handoffs {
			if state.Handoffs[i].Status == "pending" {
				pending = &state.Handoffs[i]
				break
			}
		}
		if pending == nil {
			t.Fatal("missing pending leaf")
		}
		if _, err = s.exploreCall(ctx, "resume_exploration", agentmcp.Args{BranchID: pending.ID, FinishBranch: true}); err != nil {
			t.Fatal(err)
		}
		value, err = s.job.wait(ctx, 10*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		state = value.(ExploreState)
	}
	if state.Status != "complete" {
		t.Fatalf("%+v", state)
	}
	raw, err := os.ReadFile(state.Report)
	if err != nil || !json.Valid(raw) {
		t.Fatal("checkpoint missing", err)
	}
	if _, err = os.Stat(state.Trace); err != nil {
		t.Fatal(err)
	}
}
func TestButtonTypesAndStableState(t *testing.T) {
	ms := []Message{{ID: 1, Text: "Menu", Keyboard: [][]Object{{{"text": "URL", "type": "inlineButtonTypeUrl"}, {"text": "View", "type": "inlineButtonTypeWebView"}, {"text": "Phone", "type": "buttonTypeRequestPhone"}, {"text": "Go", "type": "inlineButtonTypeCallback", "data_base64": "YQ=="}, {"text": "Reply", "type": "buttonTypeDefault"}}}}}
	actions, skipped := buttons(ms)
	if len(actions) != 2 || len(skipped) != 3 {
		t.Fatal(actions, skipped)
	}
	hash := stateID(ms)
	ms[0].ID = 999
	ms[0].Date = 100
	if stateID(ms) != hash {
		t.Fatal("unstable fingerprint")
	}
	ms[0].Text = "Different"
	if stateID(ms) == hash {
		t.Fatal("state changes ignored")
	}
}
