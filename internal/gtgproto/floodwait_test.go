package gtgproto

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i-execute/GTG/client"
	"tg-bot-replicator/internal/config"
)

func TestFloodWaitSurvivesRestartBeforeAnyDial(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	err := fmt.Errorf("send reply: %w", &client.RPCError{Code: 420, Message: "FLOOD_WAIT_60", FloodWait: 60})
	if err := recordFloodWait(dir, err); err != nil {
		t.Fatal(err)
	}
	before, err := readFloodWait(dir)
	if err != nil || before.Until < time.Now().Unix()+59 {
		t.Fatal("server deadline was not retained", err)
	}
	if err = recordFloodWait(dir, &client.RPCError{FloodWait: 1}); err != nil {
		t.Fatal(err)
	}
	after, err := readFloodWait(dir)
	if err != nil || before != after {
		t.Fatal("shorter wait replaced existing deadline", err)
	}
	info, err := os.Stat(filepath.Join(dir, "gtg-floodwait.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("deadline is not private", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	ready := true
	// This config cannot dial. Returning a context error proves the persisted
	// wait was applied before opening a key, fetching a schema or connecting.
	err = Run(ctx, config.Config{StateDir: dir}, nil, func(v bool) { ready = v })
	if !errors.Is(err, context.DeadlineExceeded) || ready {
		t.Fatalf("restart bypassed FloodWait: ready=%v error=%v", ready, err)
	}
}

func TestFloodWaitRejectsCorruptOrPublicState(t *testing.T) {
	for _, data := range []string{"broken", `{"until_unix":-1}`} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "gtg-floodwait.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := awaitFloodWait(context.Background(), dir); err == nil {
			t.Fatal("corrupt deadline was accepted")
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "gtg-floodwait.json")
	if err := os.WriteFile(path, []byte(`{"until_unix":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := awaitFloodWait(context.Background(), dir); err == nil {
		t.Fatal("public deadline was accepted")
	}
	if err := recordFloodWait(t.TempDir(), errors.New("unrelated")); err != nil {
		t.Fatal(err)
	}
}
