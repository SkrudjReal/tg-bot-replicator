package userclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"tg-bot-replicator/internal/agentmcp"
)

type LunaState struct {
	Current     []Message         `json:"current,omitempty"`
	Cursor      int               `json:"cursor"`
	Path        []Action          `json:"path,omitempty"`
	Edges       map[string]string `json:"edges"`
	Commands    map[string]bool   `json:"commands"`
	Reviewed    map[string]bool   `json:"reviewed"`
	Pending     []Action          `json:"reviewed_actions,omitempty"`
	LegacyQueue []Branch          `json:"legacy_queue,omitempty"`
	Calls       int               `json:"calls"`
	MaxCalls    int               `json:"max_calls"`
}

func edgeKey(from string, a Action) string {
	b, _ := json.Marshal([]string{from, a.Kind, a.Text, a.Data})
	return string(b)
}
func safeActions(messages []Message) []Action {
	actions, _ := buttons(messages)
	out := []Action{}
	for _, a := range actions {
		if !sensitiveAction.MatchString(a.Text) {
			out = append(out, a)
		}
	}
	return out
}
func (s *Service) localSelection(ids []int) ([]Message, error) {
	if len(ids) == 0 || len(ids) > 20 {
		return nil, errors.New("Luna requires 1..20 selected local message_ids")
	}
	all, err := s.events.snapshot()
	if err != nil {
		return nil, err
	}
	wanted := map[int]bool{}
	for _, id := range ids {
		if id <= 0 || wanted[id] {
			return nil, errors.New("invalid or duplicate message_ids")
		}
		wanted[id] = true
	}
	out := []Message{}
	for _, m := range all {
		if wanted[m.ID] && !m.Out {
			out = append(out, m)
		}
	}
	if len(out) != len(ids) {
		return nil, errors.New("selected messages are not in the current local snapshot")
	}
	return out, nil
}
func (e *Exploration) validateNavigation(a agentmcp.Args) error {
	if a.Navigation != "" && a.Navigation != "luna" {
		return errors.New("source discovery requires Luna; navigation_mode only accepts luna")
	}
	if a.MaxDecisions < 0 || a.MaxDecisions > 2000 {
		return errors.New("max_decisions must be 1..2000")
	}
	if e.state.Mode != "source_discovery" {
		if a.Navigation != "" || a.MaxDecisions != 0 || len(a.MessageIDs) > 0 {
			return errors.New("Luna navigation is for source discovery; replica comparisons replay exact source paths")
		}
		return nil
	}
	{
		if e.service.navigationDecider() == nil {
			return errors.New("Luna is not configured; set MCP_LUNA_KEY_FILE")
		}
		if e.state.Navigation != "luna" && e.state.Status != "running" && len(a.MessageIDs) == 0 {
			return errors.New("legacy source discovery requires reviewed current message_ids to migrate to Luna")
		}
		if len(a.MessageIDs) > 0 {
			messages, err := e.service.localSelection(a.MessageIDs)
			if err != nil {
				return err
			}
			if _, ok := e.state.Nodes[stateID(messages)]; !ok {
				return errors.New("selected screen must match an already observed graph node; a new Luna plan bootstraps start once")
			}
		}
	}
	return nil
}
func importedLunaState(st ExploreState) *LunaState {
	l := &LunaState{Edges: map[string]string{}, Commands: map[string]bool{}, Reviewed: map[string]bool{}, MaxCalls: st.MaxSteps, LegacyQueue: append([]Branch{}, st.Queue...)}
	for id, n := range st.Nodes {
		for i, action := range n.Path {
			if action.Kind == "command" {
				l.Commands[action.Text] = true
			}
			to := id
			if i+1 < len(n.Path) {
				to = n.Path[i+1].Expected
			}
			if action.Expected != "" && to != "" {
				l.Edges[edgeKey(action.Expected, action)] = to
			}
		}
	}
	for _, h := range st.Handoffs {
		if h.Status == "terminal" || h.Status == "skipped" {
			l.Reviewed[stateID(h.Messages)] = true
		}
	}
	return l
}
func (e *Exploration) configureNavigation(a agentmcp.Args) error {
	if err := e.validateNavigation(a); err != nil {
		return err
	}
	if e.state.Mode != "source_discovery" {
		e.state.Navigation = "replay"
		return nil
	}
	var selected []Message
	if len(a.MessageIDs) > 0 {
		var err error
		selected, err = e.service.localSelection(a.MessageIDs)
		if err != nil {
			return err
		}
	}
	if e.state.Luna == nil {
		e.state.Luna = importedLunaState(e.state)
		e.state.Queue = nil
	}
	e.state.Navigation = "luna"
	if a.MaxDecisions > 0 {
		e.state.Luna.MaxCalls = a.MaxDecisions
	}
	if len(selected) > 0 {
		id := stateID(selected)
		n, ok := e.state.Nodes[id]
		if !ok {
			return errors.New("selected screen is not in this graph; start a new Luna exploration from those messages")
		}
		e.state.Luna.Current = selected
		e.state.Luna.Path = append([]Action{}, n.Path...)
		e.state.Luna.Cursor = e.service.events.cursor()
	}
	return nil
}

// Current-screen choices include unvisited controls and known routes toward a
// frontier. Visited cycles that do not get closer to a frontier are not offered.
func lunaCandidates(st ExploreState, messages []Message) ([]Action, bool) {
	l := st.Luna
	id := stateID(messages)
	actions := safeActions(messages)
	direct := []Action{}
	for _, a := range actions {
		if _, seen := l.Edges[edgeKey(id, a)]; !seen {
			a.Expected = id
			direct = append(direct, a)
		}
	}
	if len(direct) > 0 {
		return direct, true
	}
	distance := map[string]int{}
	for key, n := range st.Nodes {
		if l.Reviewed[key] {
			continue
		}
		for _, a := range safeActions(n.Messages) {
			if _, seen := l.Edges[edgeKey(key, a)]; !seen {
				distance[key] = 0
				break
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for key, n := range st.Nodes {
			for _, a := range safeActions(n.Messages) {
				to := l.Edges[edgeKey(key, a)]
				d, ok := distance[to]
				old, has := distance[key]
				if ok && (!has || d+1 < old) {
					distance[key] = d + 1
					changed = true
				}
			}
		}
	}
	current, reachable := distance[id]
	out := []Action{}
	if reachable {
		for _, a := range actions {
			if d, ok := distance[l.Edges[edgeKey(id, a)]]; ok && d < current {
				a.Expected = id
				out = append(out, a)
			}
		}
	}
	// Advertised commands are exercised once, never used as per-branch resets.
	if len(out) == 0 {
		for _, command := range st.Commands {
			if !l.Commands[command] && !sensitiveAction.MatchString(command) {
				out = append(out, Action{Kind: "command", Text: command})
			}
		}
	}
	return out, len(distance) > 0
}
func chooseNavigation(ctx context.Context, decider navigationDecider, messages []Message, actions []Action) (navigationChoice, error) {
	if decider == nil {
		return navigationChoice{}, errors.New("Luna is not configured")
	}
	if len(actions) > 100 {
		return navigationChoice{}, errors.New("too many navigation choices; main agent must narrow the screen")
	}
	options := map[string]string{"agent": "Hand off to the main agent for input/FSM or ambiguous UI"}
	for i, a := range actions {
		options[fmt.Sprint(i)] = a.Kind + ": " + a.Text
	}
	texts := []string{}
	for _, m := range messages {
		texts = append(texts, m.Text)
	}
	choice, err := decider.Choose(ctx, texts, options)
	if err != nil {
		return choice, err
	}
	if _, ok := options[choice.ID]; !ok || choice.Confidence < 0 || choice.Confidence > 1 || math.IsNaN(choice.Confidence) {
		return choice, errors.New("Luna returned an invalid choice or confidence")
	}
	return choice, nil
}
func (s *Service) lunaPreview(ctx context.Context, a agentmcp.Args) (any, error) {
	s.jobMu.Lock()
	job := s.job
	s.jobMu.Unlock()
	var st ExploreState
	if job != nil {
		st = job.Snapshot()
	}
	var messages []Message
	if len(a.MessageIDs) > 0 {
		var err error
		messages, err = s.localSelection(a.MessageIDs)
		if err != nil {
			return nil, err
		}
	} else if st.Luna != nil && st.Luna.Cursor == s.events.cursor() {
		messages = st.Luna.Current
	} else {
		return nil, errors.New("select current local message_ids after reviewing chat_snapshot")
	}
	if st.Luna == nil {
		st.Luna = importedLunaState(st)
	}
	actions, _ := lunaCandidates(st, messages)
	choice, err := chooseNavigation(ctx, s.navigationDecider(), messages, actions)
	if err != nil {
		return nil, err
	}
	out := Object{"executed": false, "decision": choice, "candidates": actions, "chat": decimal(s.target.ID)}
	if choice.ID != "agent" {
		for i, a := range actions {
			if fmt.Sprint(i) == choice.ID {
				out["selected_action"] = a
			}
		}
	}
	return out, nil
}
func (e *Exploration) resumeLuna(a agentmcp.Args) error {
	var branch *Branch
	for i := range e.state.Handoffs {
		h := &e.state.Handoffs[i]
		if h.ID == a.BranchID && h.Status == "pending" {
			branch = h
			break
		}
	}
	if branch == nil {
		return errors.New("pending branch_id not found")
	}
	if len(a.Actions) > 20 {
		return errors.New("at most 20 reviewed actions")
	}
	for _, in := range a.Actions {
		if (in.Kind != "input" && in.Kind != "callback" && in.Kind != "reply" && in.Kind != "command") || len(in.Text) > 4096 || len(in.Data) > 128 {
			return errors.New("invalid reviewed action")
		}
	}
	if !a.SkipBranch && !a.FinishBranch && len(a.Actions) == 0 {
		if !(branch.Reason == "luna_decision_budget_reached" && a.MaxDecisions > e.state.Luna.Calls) && !strings.HasPrefix(branch.Reason, "Telegram FLOOD_WAIT ") && branch.Reason != "replay_state_changed" && branch.Reason != "keyboard_changed_before_click" && branch.Reason != "keyboard_deleted_before_click" {
			return errors.New("ambiguous writes require investigation and an explicit resolution")
		}
	}
	if err := e.configureNavigation(a); err != nil {
		return err
	}
	l := e.state.Luna
	switch {
	case a.SkipBranch:
		branch.Status = "skipped"
		l.Reviewed[stateID(branch.Messages)] = true
	case a.FinishBranch:
		branch.Status = "terminal"
		l.Reviewed[stateID(branch.Messages)] = true
	case len(a.Actions) > 0:
		branch.Status = "resolved"
		for _, in := range a.Actions {
			l.Pending = append(l.Pending, Action{Kind: in.Kind, Text: in.Text, Data: in.Data})
		}
	default:
		if branch.Reason == "luna_decision_budget_reached" {
			branch.Status = "resolved"
			break
		}
		if len(branch.Path) == 0 {
			return errors.New("missing rejected action")
		}
		branch.Status = "retry_requested"
		l.Pending = append(l.Pending, branch.Path[len(branch.Path)-1])
	}
	if (a.SkipBranch || a.FinishBranch) && len(branch.Path) > 0 {
		last := branch.Path[len(branch.Path)-1]
		if branch.Reason == "no_visible_reply_possible_fsm" {
			l.Edges[edgeKey(stateID(l.Current), last)] = "reviewed_terminal"
		}
	}
	return nil
}
func (e *Exploration) pauseLuna(b Branch, reason string, messages []Message) {
	e.handoff(b, reason, messages)
	e.mu.Lock()
	e.state.Status = "needs_agent"
	e.state.Active = nil
	e.changedLocked()
	e.mu.Unlock()
}
func (e *Exploration) runLuna(ctx context.Context) {
	for {
		st := e.Snapshot()
		l := st.Luna
		if ctx.Err() != nil {
			return
		}
		if st.Steps >= st.MaxSteps {
			e.mu.Lock()
			e.state.Status = "budget_reached"
			e.changedLocked()
			e.mu.Unlock()
			return
		}
		messages := l.Current
		from := stateID(messages)
		e.mu.Lock()
		e.nextID++
		b := Branch{ID: e.nextID, Path: append([]Action{}, l.Path...), Status: "queued"}
		e.mu.Unlock()
		if len(messages) > 0 {
			if _, err := e.service.events.snapshot(); err != nil || e.service.events.cursor() != l.Cursor {
				e.pauseLuna(b, "luna_screen_changed_review_snapshot", messages)
				return
			}
		}
		var action Action
		var decision *navigationChoice
		if len(l.Pending) > 0 {
			action = l.Pending[0]
		} else if len(messages) == 0 {
			if len(st.Nodes) > 0 {
				e.pauseLuna(b, "luna_select_current_message_ids", nil)
				return
			}
			action = Action{Kind: "command", Text: "/start"}
		} else {
			prompt := false
			for _, m := range messages {
				if inputPrompt.MatchString(m.Text) || m.Markup == "replyKeyboardForceReply" {
					prompt = true
				}
			}
			if prompt && !l.Reviewed[from] {
				e.pauseLuna(b, "possible_fsm_input", messages)
				return
			}
			actions, frontier := lunaCandidates(st, messages)
			if len(actions) == 0 {
				if !l.Reviewed[from] && len(safeActions(messages)) == 0 {
					e.pauseLuna(b, "leaf_or_unrecognized_input", messages)
					return
				}
				if frontier {
					e.pauseLuna(b, "luna_unreachable_frontier_requires_agent", messages)
					return
				}
				e.mu.Lock()
				e.state.Status = "complete"
				for _, h := range e.state.Handoffs {
					if h.Status == "skipped" || h.Status == "blocked" {
						e.state.Status = "complete_with_limits"
					}
				}
				for _, h := range e.state.Handoffs {
					if h.Status == "pending" {
						e.state.Status = "needs_agent"
					}
				}
				e.state.Active = nil
				e.changedLocked()
				e.mu.Unlock()
				return
			}
			if l.Calls >= l.MaxCalls {
				e.pauseLuna(b, "luna_decision_budget_reached", messages)
				return
			}
			e.mu.Lock()
			e.state.Luna.Calls++
			e.changedLocked()
			e.mu.Unlock()
			choice, err := chooseNavigation(ctx, e.service.navigationDecider(), messages, actions)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				e.pauseLuna(b, "luna_decision_unavailable: "+err.Error(), messages)
				return
			}
			if choice.ID == "agent" {
				e.pauseLuna(b, "luna_requests_agent", messages)
				return
			}
			for i, a := range actions {
				if fmt.Sprint(i) == choice.ID {
					action = a
				}
			}
			decision = &choice
		}
		if len(messages) > 0 && e.service.events.cursor() != l.Cursor {
			e.pauseLuna(b, "luna_screen_changed_review_snapshot", messages)
			return
		}
		if action.Expected != "" && action.Expected != from {
			e.pauseLuna(b, "replay_state_changed", messages)
			return
		}
		if len(b.Path) >= st.MaxDepth && action.Kind != "command" {
			e.pauseLuna(b, "depth_limit", messages)
			return
		}
		if action.Kind == "command" {
			b.Path = []Action{action}
		} else {
			b.Path = append(b.Path, action)
		}
		e.mu.Lock()
		e.state.Active = &b
		e.changedLocked()
		e.mu.Unlock()
		out, err := e.perform(ctx, action, messages)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			e.pauseLuna(b, err.Error(), out)
			return
		}
		to := stateID(out)
		actions, skipped := buttons(out)
		e.mu.Lock()
		l = e.state.Luna
		if len(l.Pending) > 0 {
			l.Pending = l.Pending[1:]
		}
		if action.Kind == "command" {
			l.Commands[action.Text] = true
		}
		l.Edges[edgeKey(from, action)] = to
		if len(out) == 0 && observableAnswer(e.lastAnswer) {
			id := callbackStateID(e.lastAnswer)
			e.state.Nodes[id] = Node{ID: id, Path: b.Path, Messages: []Message{}, CallbackAnswer: e.lastAnswer}
			// An alert leaves the displayed keyboard intact; mark this edge terminal.
			l.Edges[edgeKey(from, action)] = "alert:" + id
			l.Cursor = e.lastCursor
		} else {
			if n, known := e.state.Nodes[to]; known {
				l.Path = append([]Action{}, n.Path...)
			} else {
				e.state.Nodes[to] = Node{ID: to, Path: b.Path, Messages: out, Skipped: skipped}
				l.Path = append([]Action{}, b.Path...)
			}
			l.Current = out
			l.Cursor = e.lastCursor
		}
		for _, a := range actions {
			if sensitiveAction.MatchString(a.Text) {
				reason := "consequential_action: " + a.Text
				seen := false
				for _, h := range e.state.Handoffs {
					if h.Reason == reason && stateID(h.Messages) == to {
						seen = true
					}
				}
				if !seen {
					e.nextID++
					e.state.Handoffs = append(e.state.Handoffs, Branch{ID: e.nextID, Path: b.Path, Reason: reason, Status: "pending", Messages: out})
				}
			}
		}
		e.state.Active = nil
		e.changedLocked()
		e.mu.Unlock()
		if decision != nil {
			// Decision audit is separate from step JSONL, preserving RPC error deadlines.
			f, openErr := os.OpenFile(st.Trace+".decisions.jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if openErr == nil {
				openErr = json.NewEncoder(f).Encode(Object{"time": time.Now().UTC(), "from": from, "to": to, "decision": decision, "action": action})
				if openErr == nil {
					openErr = f.Sync()
				}
				_ = f.Close()
			}
			if openErr != nil {
				e.pauseLuna(b, "luna_decision_audit_failed", out)
				return
			}
		}
	}
}
