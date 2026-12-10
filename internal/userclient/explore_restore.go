package userclient

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// Restore only descriptive state; never silently repeat a pre-crash write.
func (s *Service) restoreExploration() error {
	paths, err := filepath.Glob(filepath.Join(s.dir, "explorations", "*", "graph.json"))
	if err != nil || len(paths) == 0 {
		return err
	}
	sort.Strings(paths)
	path := paths[len(paths)-1]
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var state ExploreState
	if err = json.Unmarshal(data, &state); err != nil {
		return err
	}
	if state.SourceChat == "" || state.TargetChat == "" {
		state.Status = "legacy_plan_requires_new_discovery"
	}
	e := &Exploration{service: s, state: state, wake: make(chan struct{})}
	e.state.Report = path
	e.state.Trace = filepath.Join(filepath.Dir(path), "steps.jsonl")
	for _, b := range append(append([]Branch{}, state.Queue...), state.Handoffs...) {
		if b.ID > e.nextID {
			e.nextID = b.ID
		}
	}
	if state.Active != nil && (state.Status == "running" || state.Status == "interrupted") {
		b := *state.Active
		b.Status = "pending"
		b.Reason = "interrupted_write_inspect_trace_before_resolution"
		e.state.Handoffs = append(e.state.Handoffs, b)
		if b.ID > e.nextID {
			e.nextID = b.ID
		}
	}
	if state.Status == "running" || state.Status == "interrupted" {
		e.state.Status = "needs_agent"
	}
	e.state.Active = nil
	e.changedLocked()
	s.job = e
	return nil
}
