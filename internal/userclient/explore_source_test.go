package userclient

import (
	"context"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"testing"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func TestReplicaOwnDeepLinkMapping(t *testing.T) {
	input := []Message{{Text: "😀 https://t.me/SourceBot?start=x", Entities: []Object{{"type": "messageEntityCode", "offset": 3, "length": len("https://t.me/SourceBot?start=x")}}}}
	got := replicaMessages(input, "SourceBot", "Copy")
	if got[0].Text != "😀 https://t.me/Copy?start=x" || got[0].Entities[0]["length"] != len("https://t.me/Copy?start=x") {
		t.Fatal(got)
	}
	if input[0].Text == got[0].Text {
		t.Fatal("source mutated")
	}
	other := replicaMessages([]Message{{Text: "https://t.me/SourceBotOther"}}, "SourceBot", "Copy")
	if other[0].Text != "https://t.me/SourceBotOther" {
		t.Fatal("third-party URL changed")
	}
}

func TestReplicaReadsOnlySourceCommandsAndPaths(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Inspect seed plan without sending writes.
	source := &Service{target: &tg.User{ID: 7}, dir: t.TempDir(), lifetime: ctx}
	replica := &Service{target: &tg.User{ID: 8}, dir: t.TempDir(), lifetime: ctx, sourceRoot: source}
	source.watches = map[string]*Service{"8": replica}
	source.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		req, ok := in.(*tg.UsersGetFullUserRequest)
		if !ok {
			t.Fatalf("unexpected source request %T", in)
		}
		if req.ID.(*tg.InputUser).UserID != 7 {
			t.Fatal("read commands from replica")
		}
		v := &tg.UsersUserFull{FullUser: tg.UserFull{BotInfo: tg.BotInfo{Commands: []tg.BotCommand{{Command: "start"}, {Command: "language"}}}}}
		var b bin.Buffer
		if err := v.Encode(&b); err != nil {
			return err
		}
		return out.Decode(&b)
	}))
	replica.api = tg.NewClient(invoke(func(_ context.Context, _ bin.Encoder, _ bin.Decoder) error {
		t.Fatal("replica command menu or write queried")
		return nil
	}))
	path := []Action{{Kind: "command", Text: "/start"}}
	source.job = &Exploration{state: ExploreState{Mode: "source_discovery", SourceChat: "7", TargetChat: "7", Status: "stopped", Report: "source-graph.json", Nodes: map[string]Node{"observed": {ID: "observed", Path: path}}}}
	if _, err := replica.exploreCall(context.Background(), "start_exploration", agentmcp.Args{Delay: 1}); err != nil {
		t.Fatal(err)
	}
	_, err := replica.job.wait(context.Background(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	state := replica.job.Snapshot()
	if state.Mode != "replica_verification" || state.SourceChat != "7" || state.TargetChat != "8" || state.SourceGraph != "source-graph.json" {
		t.Fatal(state)
	}
	if len(state.Commands) != 2 || state.Commands[1] != "/language" {
		t.Fatal(state.Commands)
	}
	if len(state.Queue) != 1 || state.Queue[0].ExpectedResult != "observed" {
		t.Fatal(state.Queue)
	}
	for _, b := range state.Queue {
		for _, a := range b.Path {
			if a.Text == "/mcp" {
				t.Fatal("stale replica command imported")
			}
		}
	}
}
func TestReplicaCannotDiscoverWithoutSourceEvidence(t *testing.T) {
	root := &Service{target: &tg.User{ID: 7}}
	replica := &Service{target: &tg.User{ID: 8}, sourceRoot: root, dir: t.TempDir()}
	root.api = tg.NewClient(invoke(func(_ context.Context, _ bin.Encoder, out bin.Decoder) error {
		var b bin.Buffer
		if err := (&tg.UsersUserFull{}).Encode(&b); err != nil {
			return err
		}
		return out.Decode(&b)
	}))
	if _, err := replica.exploreCall(context.Background(), "start_exploration", agentmcp.Args{Delay: 1}); err == nil {
		t.Fatal("replica discovery without source graph allowed")
	}
	if _, err := replica.explorationSource("999"); err == nil {
		t.Fatal("unwatched source accepted")
	}
}
