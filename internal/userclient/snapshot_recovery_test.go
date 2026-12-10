package userclient

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/agentmcp"
)

func TestLatestHistoryRepairsSnapshotAndSurvivesRestart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "events.jsonl")
	j, err := OpenJournal(p, "7")
	if err != nil {
		t.Fatal(err)
	}
	j.gap()
	if _, err = j.snapshot(); err == nil {
		t.Fatal("gap looked like a valid empty snapshot")
	}
	s := &Service{target: &tg.User{ID: 7}, events: j}
	s.api = tg.NewClient(invoke(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		if _, ok := in.(*tg.MessagesGetHistoryRequest); !ok {
			t.Fatalf("unexpected request %T", in)
		}
		v := &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 10, PeerID: &tg.PeerUser{UserID: 7}, Message: "current keyboard"}, &tg.Message{ID: 11, PeerID: &tg.PeerUser{UserID: 7}, Message: "outgoing", Out: true}}}
		var b bin.Buffer
		if err := v.Encode(&b); err != nil {
			return err
		}
		return out.Decode(&b)
	}))
	v, err := s.Call(context.Background(), "get_history", agentmcp.Args{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if v.(Object)["snapshot_recovered"] != true {
		t.Fatal("history did not repair snapshot", v)
	}
	messages, err := j.snapshot()
	if err != nil || len(messages) != 1 || messages[0].ID != 10 {
		t.Fatal("history was not materialized", messages, err)
	}
	restored, err := OpenJournal(p, "7")
	if err != nil {
		t.Fatal(err)
	}
	messages, err = restored.snapshot()
	if err != nil || len(messages) != 1 || messages[0].ID != 10 {
		t.Fatal("recovery was not durable", messages, err)
	}
	if _, _, _, err := restored.read(0, 100); err == nil {
		t.Fatal("recovery made pre-gap cursors valid")
	}
}
func TestHistoryRecoveryDoesNotOverwriteConcurrentEdit(t *testing.T) {
	j := NewJournal()
	j.gap()
	before := j.cursor()
	j.add("edit", Message{ID: 1, Text: "newer edit"})
	if _, ok, err := j.recoverSnapshot(before, []Message{{ID: 1, Text: "stale history"}}); err == nil || ok {
		t.Fatal("stale history accepted")
	}
	if _, err := j.snapshot(); err == nil {
		t.Fatal("incomplete recovery cleared gap")
	}
	if j.current[1].Text != "newer edit" {
		t.Fatal("concurrent edit lost")
	}
}
