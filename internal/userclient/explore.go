package userclient

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"tg-bot-replicator/internal/agentmcp"
)

// Action carries stable button content, never a message ID to replay blindly.
type Action struct {
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data_base64,omitempty"`
	Expected string `json:"expected_state,omitempty"`
}
type Branch struct {
	ExpectedResult string    `json:"expected_result,omitempty"`
	ID             int       `json:"id"`
	Path           []Action  `json:"path"`
	Reason         string    `json:"reason,omitempty"`
	Messages       []Message `json:"messages,omitempty"`
	Status         string    `json:"status"`
}
type Node struct {
	CallbackAnswer Object    `json:"callback_answer,omitempty"`
	ID             string    `json:"id"`
	Messages       []Message `json:"messages"`
	Path           []Action  `json:"path"`
	Skipped        []Object  `json:"skipped,omitempty"`
}
type ExploreState struct {
	Navigation   string          `json:"navigation_mode,omitempty"`
	Luna         *LunaState      `json:"luna,omitempty"`
	Mode         string          `json:"mode"`
	SourceChat   string          `json:"source_chat"`
	TargetChat   string          `json:"target_chat"`
	SourceGraph  string          `json:"source_graph,omitempty"`
	Commands     []string        `json:"discovered_commands"`
	ResetActions []Action        `json:"reset_actions,omitempty"`
	Status       string          `json:"status"`
	Delay        float64         `json:"delay_seconds"`
	Steps        int             `json:"steps"`
	MaxSteps     int             `json:"max_steps"`
	MaxDepth     int             `json:"max_depth"`
	Queue        []Branch        `json:"queue"`
	Handoffs     []Branch        `json:"handoffs"`
	Nodes        map[string]Node `json:"nodes"`
	Failure      string          `json:"failure,omitempty"`
	Report       string          `json:"report"`
	Trace        string          `json:"trace"`
	Active       *Branch         `json:"active,omitempty"`
}
type Exploration struct {
	mu            sync.Mutex
	state         ExploreState
	service       *Service
	cancel        context.CancelFunc
	wake          chan struct{}
	lastAction    time.Time
	nextID        int
	replyKeyboard *Message
	done          chan struct{}
	lastAnswer    Object
	lastCursor    int
}

var inputPrompt = regexp.MustCompile(`(?i)(введите|пришлите|отправьте|укажите|напишите|enter |send (me |your |a )|type |provide |input |upload |what.s your)`)
var sensitiveAction = regexp.MustCompile(`(?i)(оплат|купить|перевести|удалить|подтвердить|пополн|вывод|kyc|pay|buy|purchase|transfer|delete|confirm|top.?up|withdraw)`)

func actionFailure(err error) string {
	if rpc, ok := tgerr.As(err); ok {
		if rpc.Type == "FLOOD_WAIT" {
			return fmt.Sprintf("Telegram FLOOD_WAIT retry_after_seconds=%d; no automatic retry", rpc.Argument)
		}
		return fmt.Sprintf("Telegram %s (%d); inspect events before retry", rpc.Type, rpc.Code)
	}
	return "action_failed_or_ambiguous_inspect_events_before_retry"
}

func stateID(messages []Message) string {
	normalized := []Message{}
	for _, m := range messages {
		if m.Out {
			continue
		}
		m.ID = 0
		m.Date = 0
		m.EditDate = 0
		m.ReplyTo = 0
		if m.Media != nil {
			m.Media = Object{"type": m.Media["type"]}
		}
		normalized = append(normalized, m)
	}
	b, _ := json.Marshal(normalized)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func observableAnswer(answer Object) bool {
	message, _ := answer["message"].(string)
	url, _ := answer["url"].(string)
	return message != "" || url != ""
}
func callbackStateID(answer Object) string {
	b, _ := json.Marshal(Object{"callback_answer": answer})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func buttons(messages []Message) ([]Action, []Object) {
	actions := []Action{}
	skipped := []Object{}
	seen := map[string]bool{}
	for _, m := range messages {
		if m.Out {
			continue
		}
		for _, row := range m.Keyboard {
			for _, b := range row {
				typ, _ := b["type"].(string)
				text, _ := b["text"].(string)
				data, _ := b["data_base64"].(string)
				if typ != "inlineButtonTypeCallback" && typ != "buttonTypeDefault" {
					skipped = append(skipped, Object{"text": text, "type": typ, "url": b["url"], "reason": "native_ui_or_url"})
					continue
				}
				if b["requires_password"] == true {
					skipped = append(skipped, Object{"text": text, "reason": "password_flow"})
					continue
				}
				kind := "callback"
				if typ == "buttonTypeDefault" {
					kind = "reply"
				}
				a := Action{Kind: kind, Text: text, Data: data}
				key := kind + ":" + text + ":" + data
				if !seen[key] {
					actions = append(actions, a)
					seen[key] = true
				}
			}
		}
	}
	return actions, skipped
}
func cloneState(s ExploreState) ExploreState {
	data, _ := json.Marshal(s)
	var out ExploreState
	_ = json.Unmarshal(data, &out)
	return out
}
func stateResult(s ExploreState) Object {
	navigation := s.Navigation
	if navigation == "" {
		if s.Mode == "replica_verification" {
			navigation = "replay"
		} else {
			navigation = "legacy_source_requires_luna"
		}
	}
	pending := []Branch{}
	counts := map[string]int{}
	for _, b := range s.Handoffs {
		counts[b.Status]++
		if b.Status == "pending" && len(pending) < 5 {
			pending = append(pending, b)
		}
	}
	out := Object{"status": s.Status, "mode": s.Mode, "source_chat": s.SourceChat, "target_chat": s.TargetChat, "source_graph": s.SourceGraph, "discovered_commands": s.Commands, "delay_seconds": s.Delay, "steps": s.Steps, "max_steps": s.MaxSteps, "max_depth": s.MaxDepth, "queued": len(s.Queue), "node_count": len(s.Nodes), "handoff_counts": counts, "pending_branches": pending, "graph_path": s.Report, "trace_path": s.Trace, "failure": s.Failure, "navigation_mode": navigation}
	if s.Luna != nil {
		out["decision_calls"] = s.Luna.Calls
		out["max_decisions"] = s.Luna.MaxCalls
		out["legacy_queued"] = len(s.Luna.LegacyQueue)
	}
	return out
}
func (e *Exploration) changedLocked() {
	// Atomic checkpoints are descriptive, never an instruction to replay a write.
	data, err := json.MarshalIndent(e.state, "", "  ")
	if err == nil {
		err = os.WriteFile(e.state.Report+".tmp", data, 0600)
	}
	if err == nil {
		err = os.Rename(e.state.Report+".tmp", e.state.Report)
	}
	if err != nil {
		e.state.Failure = "checkpoint write failed"
		e.state.Status = "failed"
		if e.cancel != nil {
			e.cancel()
		}
	}
	close(e.wake)
	e.wake = make(chan struct{})
}
func (e *Exploration) Snapshot() ExploreState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return cloneState(e.state)
}
func (e *Exploration) Stop() {
	e.mu.Lock()
	if e.cancel != nil {
		e.cancel()
	}
	e.state.Status = "stopped"
	e.changedLocked()
	done := e.done
	e.mu.Unlock()
	if done != nil {
		<-done
	}
}
func (e *Exploration) wait(ctx context.Context, timeout time.Duration) (any, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		e.mu.Lock()
		state := cloneState(e.state)
		wake := e.wake
		e.mu.Unlock()
		if state.Status != "running" {
			return state, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return e.Snapshot(), nil
		case <-wake:
		}
	}
}
func (s *Service) exploreCall(ctx context.Context, name string, a agentmcp.Args) (any, error) {
	s.jobMu.Lock()
	if name == "start_exploration" {
		defer s.jobMu.Unlock()
		if s.job != nil && s.job.Snapshot().Status == "running" {
			return nil, errors.New("exploration already running")
		}
		if a.Delay <= 0 || a.Delay > 60 {
			return nil, errors.New("agent must set delay_seconds > 0 and <= 60")
		}
		if a.MaxSteps == 0 {
			a.MaxSteps = 200
		}
		if a.MaxDepth == 0 {
			a.MaxDepth = 12
		}
		if a.MaxSteps < 1 || a.MaxSteps > 2000 || a.MaxDepth < 1 || a.MaxDepth > 30 {
			return nil, errors.New("max_steps 1..2000, max_depth 1..30")
		}
		dir := filepath.Join(s.dir, "explorations", fmt.Sprint(time.Now().UnixNano()))
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		e := &Exploration{service: s, wake: make(chan struct{}), state: ExploreState{Status: "running", Delay: a.Delay, MaxSteps: a.MaxSteps, MaxDepth: a.MaxDepth, Nodes: map[string]Node{}, Report: filepath.Join(dir, "graph.json"), Trace: filepath.Join(dir, "steps.jsonl")}}
		if a.Commands != nil {
			return nil, errors.New("commands are discovered automatically; select source_chat instead")
		}
		source, err := s.explorationSource(a.SourceChat)
		if err != nil {
			return nil, err
		}
		e.state.SourceChat = decimal(source.target.ID)
		e.state.TargetChat = decimal(s.target.ID)
		e.state.Mode = "source_discovery"
		if source != s {
			e.state.Mode = "replica_verification"
		}
		// Reject disabled discovery modes or missing Luna before Telegram requests.
		if err := e.validateNavigation(a); err != nil {
			return nil, err
		}
		commands := []string{"/start"}
		full, err := source.api.UsersGetFullUser(ctx, source.user())
		if err != nil {
			return nil, err
		}
		if _, err := source.exportCommandMenu(full.FullUser.BotInfo.Commands); err != nil {
			return nil, err
		}
		for _, c := range full.FullUser.BotInfo.Commands {
			commands = append(commands, "/"+c.Command)
		}
		seen := map[string]bool{}
		for _, c := range commands {
			if len(c) > 128 || !strings.HasPrefix(c, "/") {
				return nil, errors.New("commands must start with / and fit 128 characters")
			}
			if seen[c] {
				continue
			}
			seen[c] = true
			e.state.Commands = append(e.state.Commands, c)
		}
		if source != s {
			source.jobMu.Lock()
			job := source.job
			source.jobMu.Unlock()
			if job == nil {
				return nil, errors.New("explore the source bot before verifying its replica")
			}
			plan := job.Snapshot()
			if plan.Status == "running" {
				return nil, errors.New("finish or stop source discovery before verifying the replica")
			}
			if plan.Mode != "source_discovery" || plan.SourceChat != e.state.SourceChat || plan.TargetChat != e.state.SourceChat {
				return nil, errors.New("selected source graph has the wrong source identity")
			}
			if len(plan.Nodes) == 0 {
				return nil, errors.New("source graph has no observed states")
			}
			e.state.Mode = "replica_verification"
			e.state.SourceGraph = plan.Report
			e.state.ResetActions = append([]Action{}, plan.ResetActions...)
			e.state.Queue = nil
			keys := []string{}
			mapped := map[string]string{}
			from, to := identity(source.target)["username"].(string), identity(s.target)["username"].(string)
			for k := range plan.Nodes {
				keys = append(keys, k)
				mapped[k] = k
				if from != "" && to != "" {
					if plan.Nodes[k].CallbackAnswer != nil {
						mapped[k] = callbackStateID(plan.Nodes[k].CallbackAnswer)
					} else {
						mapped[k] = stateID(replicaMessages(plan.Nodes[k].Messages, from, to))
					}
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				node := plan.Nodes[k]
				path := append([]Action{}, node.Path...)
				for i := range path {
					if expected, ok := mapped[path[i].Expected]; ok {
						path[i].Expected = expected
					}
				}
				e.enqueueLocked(path)
				e.state.Queue[len(e.state.Queue)-1].ExpectedResult = mapped[k]
			}
		}
		if err := e.configureNavigation(a); err != nil {
			return nil, err
		}
		s.job = e
		e.launch()
		return stateResult(e.Snapshot()), nil
	}
	e := s.job
	s.jobMu.Unlock()
	if e == nil {
		return nil, errors.New("no exploration; start_exploration first")
	}
	switch name {
	case "exploration_status":
		return stateResult(e.Snapshot()), nil
	case "wait_exploration":
		wait := a.Timeout
		if wait == 0 {
			wait = 55
		}
		value, err := e.wait(ctx, time.Duration(wait)*time.Second)
		if err != nil {
			return nil, err
		}
		return stateResult(value.(ExploreState)), nil
	case "stop_exploration":
		e.Stop()
		return stateResult(e.Snapshot()), nil
	case "resume_exploration":
		e.mu.Lock()
		until, waitErr := e.floodDeadlineLocked()
		if waitErr != nil {
			e.mu.Unlock()
			return nil, waitErr
		}
		if time.Now().Before(until) {
			e.mu.Unlock()
			return nil, fmt.Errorf("FLOOD_WAIT active until %s; no request sent", until.UTC().Format(time.RFC3339))
		}
		resetPlan := e.state.ResetActions
		delay := e.state.Delay
		if a.Delay != 0 {
			if a.Delay < 0 || a.Delay > 60 {
				e.mu.Unlock()
				return nil, errors.New("delay_seconds must be > 0 and <= 60")
			}
			delay = a.Delay
		}
		if e.state.Status != "needs_agent" && e.state.Status != "budget_reached" {
			e.mu.Unlock()
			return nil, errors.New("executor must be paused before resuming")
		}
		if err := e.validateNavigation(a); err != nil {
			e.mu.Unlock()
			return nil, err
		}
		if len(a.ResetActions) > 0 {
			if len(a.ResetActions) > 8 {
				e.mu.Unlock()
				return nil, errors.New("at most 8 reset actions")
			}
			reset := []Action{}
			for _, v := range a.ResetActions {
				if (v.Kind != "command" && v.Kind != "callback" && v.Kind != "reply" && v.Kind != "input") || len(v.Text) > 4096 || len(v.Data) > 128 || sensitiveAction.MatchString(v.Text) {
					e.mu.Unlock()
					return nil, errors.New("invalid or consequential reset action")
				}
				reset = append(reset, Action{Kind: v.Kind, Text: v.Text, Data: v.Data})
			}
			resetPlan = reset
		}
		if e.state.Status == "budget_reached" {
			if a.MaxSteps <= e.state.MaxSteps || a.MaxSteps > 2000 || a.BranchID != 0 || len(a.Actions) > 0 || a.SkipBranch || a.FinishBranch {
				e.mu.Unlock()
				return nil, errors.New("extend a reached budget with only max_steps greater than the previous limit, at most 2000")
			}
			e.state.MaxSteps = a.MaxSteps
			e.state.ResetActions = resetPlan
			e.state.Delay = delay
			if err := e.configureNavigation(a); err != nil {
				e.mu.Unlock()
				return nil, err
			}
			e.mu.Unlock()
			e.launch()
			return stateResult(e.Snapshot()), nil
		}
		if e.state.Status != "needs_agent" {
			e.mu.Unlock()
			return nil, errors.New("exploration is not waiting for agent resolution")
		}
		if a.BranchID <= 0 {
			e.mu.Unlock()
			return nil, errors.New("branch_id required for an agent handoff")
		}
		if e.state.Mode == "source_discovery" {
			if err := e.resumeLuna(a); err != nil {
				e.mu.Unlock()
				return nil, err
			}
			e.state.ResetActions = resetPlan
			e.state.Delay = delay
			e.mu.Unlock()
			e.launch()
			return stateResult(e.Snapshot()), nil
		}
		found := false
		for i := range e.state.Handoffs {
			b := &e.state.Handoffs[i]
			if b.ID != a.BranchID || b.Status != "pending" {
				continue
			}
			found = true
			if a.FinishBranch {
				b.Status = "terminal"
				break
			}
			if a.SkipBranch {
				b.Status = "skipped"
				break
			}
			if len(a.Actions) == 0 {
				canRetry := b.Reason == "replay_state_changed" || b.Reason == "keyboard_changed_before_click" || b.Reason == "keyboard_deleted_before_click" || b.Reason == "replica_state_differs_from_source"
				if strings.HasPrefix(b.Reason, "Telegram FLOOD_WAIT ") {
					until, err := floodRetryTime(e.state.Trace, b.Reason)
					if err != nil {
						e.mu.Unlock()
						return nil, err
					}
					if time.Now().Before(until) {
						e.mu.Unlock()
						return nil, fmt.Errorf("FLOOD_WAIT active until %s; no request sent", until.UTC().Format(time.RFC3339))
					}
					canRetry = true
				}
				if !canRetry {
					e.mu.Unlock()
					return nil, errors.New("retry without actions is only allowed after a verified state mismatch; ambiguous writes require investigation")
				}
				retry := *b
				retry.ID = e.nextID + 1
				e.nextID++
				retry.Status = "queued"
				retry.Reason = ""
				retry.Messages = nil
				b.Status = "retry_requested"
				e.state.Queue = append([]Branch{retry}, e.state.Queue...)
				break
			}
			if len(a.Actions) > 20 {
				e.mu.Unlock()
				return nil, errors.New("provide 1..20 resolution actions or skip_branch")
			}
			path := append([]Action{}, b.Path...)
			for _, in := range a.Actions {
				if in.Kind != "input" && in.Kind != "callback" && in.Kind != "reply" && in.Kind != "command" {
					e.mu.Unlock()
					return nil, errors.New("action kind must be input, callback, reply or command")
				}
				if len(in.Text) > 4096 || len(in.Data) > 128 {
					e.mu.Unlock()
					return nil, errors.New("resolution action too large")
				}
				path = append(path, Action{Kind: in.Kind, Text: in.Text, Data: in.Data})
			}
			b.Status = "resolved"
			e.enqueueLocked(path)
			break
		}
		if !found {
			e.mu.Unlock()
			return nil, errors.New("pending branch_id not found")
		}
		e.state.ResetActions = resetPlan
		e.state.Delay = delay
		e.mu.Unlock()
		e.launch()
		return stateResult(e.Snapshot()), nil
	}
	return nil, errors.New("unknown exploration operation")
}
func (e *Exploration) enqueueLocked(path []Action) {
	e.nextID++
	e.state.Queue = append(e.state.Queue, Branch{ID: e.nextID, Path: append([]Action{}, path...), Status: "queued"})
}
func (e *Exploration) launch() {
	ctx := e.service.lifetime
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	e.cancel = cancel
	done := make(chan struct{})
	e.done = done
	e.state.Status = "running"
	e.changedLocked()
	e.mu.Unlock()
	go func() { defer close(done); defer cancel(); e.run(ctx) }()
}
func (e *Exploration) handoff(b Branch, reason string, messages []Message) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b.Status = "pending"
	b.Reason = reason
	b.Messages = messages
	repeats := 0
	for _, old := range e.state.Handoffs {
		if old.Reason == reason && stateID(old.Messages) == stateID(messages) {
			repeats++
		}
	}
	if repeats >= 3 && (reason == "possible_fsm_input" || reason == "no_visible_reply_possible_fsm" || reason == "leaf_or_unrecognized_input") {
		b.Status = "blocked"
	}
	e.state.Handoffs = append(e.state.Handoffs, b)
	e.changedLocked()
}
func (e *Exploration) run(ctx context.Context) {
	st := e.Snapshot()
	if st.Mode != "replica_verification" {
		if st.Mode == "source_discovery" && st.Navigation == "luna" && st.Luna != nil {
			e.runLuna(ctx)
		} else {
			e.mu.Lock()
			e.state.Status = "needs_agent"
			e.state.Failure = "legacy discovery cannot run; resume with Luna from reviewed message_ids"
			e.changedLocked()
			e.mu.Unlock()
		}
		return
	}
	for {
		e.mu.Lock()
		if ctx.Err() != nil {
			if e.state.Status == "running" {
				e.state.Status = "interrupted"
				e.changedLocked()
			}
			e.mu.Unlock()
			return
		}
		if e.state.Steps >= e.state.MaxSteps {
			e.state.Status = "budget_reached"
			e.changedLocked()
			e.mu.Unlock()
			return
		}
		if len(e.state.Queue) == 0 {
			e.state.Active = nil
			e.state.Status = "complete"
			for _, b := range e.state.Handoffs {
				if b.Status == "blocked" || b.Status == "skipped" {
					e.state.Status = "complete_with_limits"
				}
			}
			for _, b := range e.state.Handoffs {
				if b.Status == "pending" {
					e.state.Status = "needs_agent"
					break
				}
			}
			e.changedLocked()
			e.mu.Unlock()
			return
		}
		b := e.state.Queue[0]
		e.state.Queue = e.state.Queue[1:]
		e.state.Active = &b
		e.changedLocked()
		e.mu.Unlock()
		// Replay from a known root, with state checks before every button.
		path := b.Path
		var messages []Message
		var err error
		if len(path) == 0 {
			e.handoff(b, "empty_path", nil)
			continue
		}
		if path[0].Kind != "command" || path[0].Text != "/start" {
			messages, err = e.perform(ctx, Action{Kind: "command", Text: "/start"}, nil)
		}
		if err == nil {
			for index, a := range path {
				if a.Expected != "" && a.Expected != stateID(messages) {
					if index == 1 && path[0].Kind == "command" && len(e.state.ResetActions) > 0 {
						var resetMessages []Message
						for _, reset := range e.state.ResetActions {
							resetMessages, err = e.perform(ctx, reset, resetMessages)
							if err != nil {
								break
							}
						}
						if err != nil {
							break
						}
						messages, err = e.perform(ctx, path[0], nil)
						if err != nil {
							break
						}
					}
					if a.Expected == stateID(messages) {
						messages, err = e.perform(ctx, a, messages)
						if err != nil {
							break
						}
						continue
					}
					err = errors.New("replay_state_changed")
					break
				}
				messages, err = e.perform(ctx, a, messages)
				if err != nil {
					break
				}
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			if err.Error() == "step_budget_reached" {
				e.mu.Lock()
				e.state.Status = "budget_reached"
				e.state.Active = nil
				e.state.Queue = append([]Branch{b}, e.state.Queue...)
				e.changedLocked()
				e.mu.Unlock()
				return
			}
			e.handoff(b, err.Error(), messages)
			if err.Error() == "no_visible_reply_possible_fsm" || err.Error() == "consequential_action_requires_agent" {
				continue
			}
			// Ambiguous writes and FloodWait must never be retried by reset/replay.
			e.mu.Lock()
			e.state.Status = "needs_agent"
			e.changedLocked()
			e.mu.Unlock()
			return
		}
		id := stateID(messages)
		if len(messages) == 0 && observableAnswer(e.lastAnswer) {
			id = callbackStateID(e.lastAnswer)
			if b.ExpectedResult != "" && id != b.ExpectedResult {
				e.handoff(b, "replica_callback_differs_from_source", messages)
				continue
			}
			e.mu.Lock()
			e.state.Nodes[id] = Node{ID: id, Path: b.Path, Messages: []Message{}, CallbackAnswer: e.lastAnswer}
			e.changedLocked()
			e.mu.Unlock()
			continue
		}
		if b.ExpectedResult != "" && id != b.ExpectedResult {
			e.handoff(b, "replica_state_differs_from_source", messages)
			continue
		}
		e.mu.Lock()
		e.state.Nodes[id] = Node{ID: id, Messages: messages, Path: b.Path}
		e.changedLocked()
		e.mu.Unlock()
	}
}

func (e *Exploration) perform(ctx context.Context, a Action, messages []Message) ([]Message, error) {
	e.lastAnswer = nil
	// Re-check persisted paths too: they may have been queued before a policy update.
	if (a.Kind == "callback" || a.Kind == "reply") && sensitiveAction.MatchString(a.Text) {
		return messages, errors.New("consequential_action_requires_agent")
	}
	if e.service != nil {
		if err := e.service.checkFloodWait(); err != nil {
			return messages, err
		}
	}
	e.mu.Lock()
	if e.state.Steps >= e.state.MaxSteps {
		e.mu.Unlock()
		return nil, errors.New("step_budget_reached")
	}
	delay := time.Duration(e.state.Delay * float64(time.Second))
	e.mu.Unlock()
	if wait := time.Until(e.lastAction.Add(delay)); wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	before := e.service.events.cursor()
	if a.Kind == "callback" || a.Kind == "reply" {
		current, err := e.service.events.snapshot()
		if err != nil {
			return nil, err
		}
		for _, old := range messages {
			if len(old.Keyboard) == 0 {
				continue
			}
			found := false
			for _, now := range current {
				if now.ID == old.ID {
					found = true
					if stateID([]Message{old}) != stateID([]Message{now}) {
						return nil, errors.New("keyboard_changed_before_click")
					}
				}
			}
			if !found {
				return nil, errors.New("keyboard_deleted_before_click")
			}
		}
	}
	var result any
	var err error
	started := time.Now()
	switch a.Kind {
	case "command", "input":
		result, err = e.service.send(ctx, a.Text, 0)
	case "reply":
		found := false
		for _, m := range messages {
			for _, row := range m.Keyboard {
				for _, b := range row {
					if b["type"] == "buttonTypeDefault" && b["text"] == a.Text {
						found = true
					}
				}
			}
		}
		if !found {
			return nil, errors.New("reply_button_missing_after_replay")
		}
		result, err = e.service.send(ctx, a.Text, 0)
	case "callback":
		var id int
		for _, m := range messages {
			for _, r := range m.Keyboard {
				for _, b := range r {
					if b["type"] == "inlineButtonTypeCallback" && b["data_base64"] == a.Data && (a.Text == "" || b["text"] == a.Text) {
						id = m.ID
					}
				}
			}
		}
		data, decodeErr := base64.StdEncoding.DecodeString(a.Data)
		if id == 0 || decodeErr != nil {
			return nil, errors.New("button_missing_after_replay")
		}
		req := &tg.MessagesGetBotCallbackAnswerRequest{Peer: e.service.peer(), MsgID: id}
		req.SetData(data)
		var answer *tg.MessagesBotCallbackAnswer
		answer, err = e.service.api.MessagesGetBotCallbackAnswer(ctx, req)
		if answer != nil {
			result = Object{"alert": answer.Alert, "message": answer.Message, "url": publicURL(answer.URL)}
			e.lastAnswer = result.(Object)
		}
	default:
		return nil, errors.New("unsupported_action")
	}
	rpcDuration := time.Since(started)
	e.lastAction = time.Now()
	e.mu.Lock()
	e.state.Steps++
	e.mu.Unlock()
	// Capture every update in the response burst, not only the first or latest.
	out, events, waitErr := e.collect(ctx, before)
	e.lastCursor = before
	for _, event := range events {
		e.lastCursor = event.Cursor
	}
	if waitErr != nil && waitErr.Error() == "no_visible_reply_possible_fsm" && observableAnswer(e.lastAnswer) {
		waitErr = nil
	}
	trace := Object{"action": a, "cursor_before": before, "cursor_after": e.service.events.cursor(), "events": events, "result": result, "time": time.Now().UTC()}
	// Exclude pacing; elapsed includes the deliberate response-burst quiet window.
	trace["started_at"] = started.UTC()
	trace["timing_clock"] = "monotonic"
	trace["rpc_ms"] = float64(rpcDuration.Microseconds()) / 1000
	trace["elapsed_ms"] = float64(time.Since(started).Microseconds()) / 1000
	for _, ev := range events {
		if (ev.Kind == "new" || ev.Kind == "edit") && !ev.Message.Out && !ev.receivedAt.IsZero() && !ev.receivedAt.Before(started) {
			trace["first_update_ms"] = float64(ev.receivedAt.Sub(started).Microseconds()) / 1000
			break
		}
	}
	if err != nil {
		trace["error"] = actionFailure(err)
	}
	e.mu.Lock()
	f, fileErr := os.OpenFile(e.state.Trace, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if fileErr == nil {
		fileErr = json.NewEncoder(f).Encode(trace)
		if fileErr == nil {
			fileErr = f.Sync()
		}
		_ = f.Close()
	}
	e.changedLocked()
	e.mu.Unlock()
	if fileErr != nil {
		return out, errors.New("trace_write_failed")
	}
	if err != nil {
		return out, errors.New(actionFailure(err))
	}
	if waitErr != nil {
		return out, waitErr
	}
	return out, nil
}
func (e *Exploration) collect(ctx context.Context, cursor int) ([]Message, []Event, error) {
	// First reply: 5 s; subsequent updates: 350 ms quiet window, hard bound 10 s.
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	quiet := time.NewTimer(5 * time.Second)
	defer quiet.Stop()
	all := []Event{}
	latest := map[int]Message{}
	receivedContent := false
	for {
		events, _, wake, err := e.service.events.read(cursor, 100)
		if err != nil {
			return nil, all, err
		}
		for _, ev := range events {
			cursor = ev.Cursor
			all = append(all, ev)
			switch ev.Kind {
			case "gap":
				return nil, all, errors.New("update_gap_requires_agent")
			case "delete":
				delete(latest, ev.Message.ID)
			case "new", "edit":
				if !ev.Message.Out {
					receivedContent = true
					latest[ev.Message.ID] = ev.Message
					if ev.Message.Markup == "replyKeyboardMarkup" {
						m := ev.Message
						e.replyKeyboard = &m
					}
					if ev.Message.Markup == "replyKeyboardHide" || ev.Message.Markup == "replyKeyboardForceReply" {
						e.replyKeyboard = nil
					}
				}
			}
		}
		if len(events) > 0 {
			// A deletion can precede a slow replacement or FSM prompt. Keep the
			// full first-reply window until actual incoming content is observed.
			if receivedContent {
				quiet.Reset(350 * time.Millisecond)
			}
			continue
		}
		finish := func() ([]Message, []Event, error) {
			out := []Message{}
			for _, m := range latest {
				out = append(out, m)
			}
			if e.replyKeyboard != nil && len(out) > 0 {
				found := false
				for _, m := range out {
					if m.ID == e.replyKeyboard.ID {
						found = true
					}
				}
				if !found {
					out = append(out, *e.replyKeyboard)
				}
			}
			sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
			if len(out) == 0 {
				return out, all, errors.New("no_visible_reply_possible_fsm")
			}
			return out, all, nil
		}
		select {
		case <-ctx.Done():
			return nil, all, ctx.Err()
		case <-deadline.C:
			return finish()
		case <-quiet.C:
			return finish()
		case <-wake:
		}
	}
}
