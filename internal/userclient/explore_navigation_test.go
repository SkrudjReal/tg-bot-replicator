package userclient

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/agentmcp"
)

func TestSourceDiscoveryRequiresLunaBeforeTelegram(t *testing.T) {
	for _, mode := range []string{"", "luna", "deterministic"} {
		t.Run("navigation="+mode, func(t *testing.T) {
			s := &Service{target: &tg.User{ID: 7}, dir: t.TempDir()}
			s.api = tg.NewClient(invoke(func(context.Context, bin.Encoder, bin.Decoder) error {
				t.Fatal("Telegram queried before navigation validation")
				return nil
			}))
			_, err := s.exploreCall(context.Background(), "start_exploration", agentmcp.Args{Delay: 1, Navigation: mode})
			if err == nil || !strings.Contains(err.Error(), "Luna") || s.job != nil {
				t.Fatalf("disabled/unconfigured discovery accepted: %v", err)
			}
		})
	}
}

func TestLegacySourceCannotReplayWithoutLuna(t *testing.T) {
	for _, mode := range []string{"source_discovery", ""} {
		t.Run(mode, func(t *testing.T) {
			s := &Service{}
			s.api = tg.NewClient(invoke(func(context.Context, bin.Encoder, bin.Decoder) error {
				t.Fatal("legacy crawler sent a Telegram request")
				return nil
			}))
			e := &Exploration{service: s, wake: make(chan struct{}), state: ExploreState{
				Mode: mode, Status: "running", MaxSteps: 10,
				Report: filepath.Join(t.TempDir(), "graph.json"),
				Queue:  []Branch{{ID: 1, Path: []Action{{Kind: "command", Text: "/start"}}}},
			}}
			e.run(context.Background())
			st := e.Snapshot()
			if st.Status != "needs_agent" || st.Steps != 0 || len(st.Queue) != 1 || st.Failure == "" {
				t.Fatalf("legacy evidence lost or silently executed: %+v", st)
			}
		})
	}
}

func TestLegacySourceMigrationRequiresCurrentScreen(t *testing.T) {
	s := &Service{decider: decisionFunc(func(context.Context, []string, map[string]string) (navigationChoice, error) {
		t.Fatal("migration validation called provider")
		return navigationChoice{}, nil
	})}
	e := &Exploration{service: s, state: ExploreState{Mode: "source_discovery", Status: "needs_agent"}}
	if err := e.validateNavigation(agentmcp.Args{}); err == nil || !strings.Contains(err.Error(), "message_ids") {
		t.Fatal("legacy source could bootstrap start again without screen review", err)
	}
}
