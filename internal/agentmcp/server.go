// Package agentmcp exposes the bot-testing tools over local Streamable HTTP.
package agentmcp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Args struct {
	RetryFailed  bool                       `json:"retry_failed"`
	Navigation   string                     `json:"navigation_mode"`
	MaxDecisions int                        `json:"max_decisions"`
	Chat         string                     `json:"chat"`
	SourceChat   string                     `json:"source_chat"`
	Username     string                     `json:"username"`
	Delay        float64                    `json:"delay_seconds"`
	MaxSteps     int                        `json:"max_steps"`
	MaxDepth     int                        `json:"max_depth"`
	Commands     []string                   `json:"commands"`
	BranchID     int                        `json:"branch_id"`
	SkipBranch   bool                       `json:"skip_branch"`
	FinishBranch bool                       `json:"finish_branch"`
	Actions      []ResolutionAction         `json:"actions"`
	ResetActions []ResolutionAction         `json:"reset_actions"`
	MessageID    int                        `json:"message_id"`
	MessageIDs   []int                      `json:"message_ids"`
	Text         string                     `json:"text"`
	Filename     string                     `json:"filename"`
	AsPhoto      bool                       `json:"as_photo"`
	Query        string                     `json:"query"`
	OffsetID     int                        `json:"offset_id"`
	Offset       string                     `json:"offset"`
	Limit        int                        `json:"limit"`
	Skip         int                        `json:"skip"`
	Row          int                        `json:"row"`
	Column       int                        `json:"column"`
	Emoji        string                     `json:"emoji"`
	DocumentID   string                     `json:"document_id"`
	QueryID      string                     `json:"query_id"`
	ResultID     string                     `json:"result_id"`
	Cursor       *int                       `json:"cursor"`
	AfterID      int                        `json:"after_message_id"`
	Timeout      int                        `json:"timeout_seconds"`
	Method       string                     `json:"method"`
	Params       map[string]json.RawMessage `json:"params"`
}
type ResolutionAction struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	Data string `json:"data_base64,omitempty"`
}

type Backend interface {
	Call(context.Context, string, Args) (any, error)
}
type spec struct {
	name, description, fields string
	write                     bool
}

var tools = []spec{
	{"get_media_queue", "Inspect automatically captured photo/document IDs and download status for the selected chat. Does not expose private MTProto file references or issue Telegram requests.", "limit? skip?", false},
	{"download_queued_media", "Batch-download captured photos/documents after traversal through the existing session, including media from edited/deleted messages. Deduplicated, restart-safe; failed items retry only explicitly. No model decisions or navigation. Requires paused/stopped executor; bounded batch with per-file results.", "limit? retry_failed?", true},
	{"luna_preview", "Ask Luna Decisions to select one allowed observed action without sending anything to Telegram. Bot messages are shared with the configured decision API. Optional message_ids selects current local messages; otherwise uses the current exploration screen. Available during FloodWait.", "message_ids?", false},
	{"watch_chat", "Subscribe to one private bot dialog by username. Returns chat selector and private JSONL path. One shared user session; never a second Telegram client.", "username", true},
	{"list_watches", "List selected bot dialogs and their journal paths.", "", false},
	{"unwatch_chat", "Stop observing an additional selected dialog and cancel its executor.", "chat", true},
	{"read_events", "Read a batch of new/edit/delete events after cursor; optionally wait. Use returned cursor for the next batch; never assume only one message changed.", "cursor? limit? timeout_seconds?", false},
	{"chat_snapshot", "Read locally materialized messages without Telegram getMessages. Gaps invalidate the snapshot.", "", false},
	{"start_exploration", "Discover source scenarios or replay the source graph on a replica. Source discovery requires Luna (the default) and follows current buttons without root replay; message_ids can seed it from the local snapshot. Commands are discovered from source. Agent sets pacing. Replica comparison remains deterministic.", "delay_seconds source_chat? max_steps? max_depth? navigation_mode? max_decisions? message_ids?", true},
	{"exploration_status", "Read executor graph, queue and pending agent branches.", "", false},
	{"wait_exploration", "Wait until the executor needs the main agent or finishes. Deterministic replay has no model calls; Luna navigation uses bounded Decisions calls.", "timeout_seconds?", false},
	{"resume_exploration", "Resolve a handoff or extend a reached budget. source discovery always uses Luna; navigation_mode luna migrates legacy plans; message_ids explicitly rebinds its local screen. Empty-action retry requires a verified mismatch or expired FloodWait; never retries ambiguous writes automatically.", "branch_id? actions? skip_branch? finish_branch? max_steps? reset_actions? delay_seconds? navigation_mode? max_decisions? message_ids?", true},
	{"stop_exploration", "Cancel traversal; preserve journal, graph and trace.", "", true},
	{"get_me", "Show the signed-in user and configured bot target.", "", false},
	{"list_sessions", "List this process's connected user session.", "", false},
	{"resolve_username", "Return the operator-selected bot's Telegram identity.", "", false},
	{"get_chat", "Get the target private bot dialog and its public information and commands.", "", false},
	{"get_history", "Read a page of target dialog history, newest first. offset_id is exclusive.", "limit? offset_id?", false},
	{"search_messages", "Search text in the target bot dialog.", "query limit? offset_id?", false},
	{"get_message_context", "Read messages around one target dialog message.", "message_id limit?", false},
	{"mark_as_read", "Mark the target dialog read up to this verified message.", "message_id", true},
	{"send_file", "Send a document or photo from a staged file in the private uploads directory.", "filename as_photo? text?", true},
	{"send_message", "Send text or a command to the configured bot.", "text", true},
	{"reply_message", "Reply to a target dialog message.", "message_id text", true},
	{"edit_message", "Edit your own outgoing target message.", "message_id text", true},
	{"delete_messages", "Revoke selected outgoing messages from the target dialog.", "message_ids", true},
	{"forward_messages", "Forward target dialog messages back into the same dialog.", "message_ids", true},
	{"copy_message", "Copy one target message back to the same dialog without author attribution.", "message_id", true},
	{"send_reaction", "Set a reaction on a target message. Supply emoji or decimal custom-emoji document_id. Omit both to clear.", "message_id emoji? document_id?", true},
	{"get_keyboard", "Inspect the keyboard on one target message. Indices are zero-based.", "message_id", false},
	{"click_button", "Press an actual callback or ordinary text keyboard button selected by zero-based row and column.", "message_id row column", true},
	{"get_inline_bot_results", "Query this bot in inline mode with the same target dialog.", "query offset?", false},
	{"send_inline_bot_result", "Send a result from a preceding inline query made to this bot.", "query_id result_id", true},
	{"get_media_info", "Inspect a target message's media.", "message_id", false},
	{"download_media", "Download a target message's photo or document to the private media directory (16 MiB max).", "message_id", false},
	{"get_updates", "Read recent incoming new and edited messages for this bot. Save cursor before an action.", "cursor? limit?", false},
	{"wait_for_reply", "Wait for a target message after cursor. Optional after_message_id restricts results to newer messages.", "cursor after_message_id? timeout_seconds?", false},
	{"raw_search", "Find real methods and constructors in the pinned gotd TL layer.", "query limit? skip?", false},
	{"raw_describe", "Describe any method or constructor in the pinned Telegram TL schema, fields, flags and result type.", "method", false},
	{"raw_call", "Invoke any method in the pinned Telegram API schema using explicit parameters after raw_describe. This can mutate the account or other dialogs. Use decimal strings for longs and _ for nested constructors; {_:\"$target\"} selects the configured bot.", "method params?", true},
}

func inputSchema(fields string) map[string]any {
	props := map[string]any{"chat": map[string]any{"type": "string", "pattern": "^[0-9]{1,20}$", "description": "Optional selector returned by watch_chat; defaults to configured bot."}}
	required := []string{}
	for _, spec := range strings.Fields(fields) {
		key := strings.TrimSuffix(spec, "?")
		if key == spec {
			required = append(required, key)
		}
		var schema map[string]any
		switch key {
		case "chat", "source_chat":
			schema = map[string]any{"type": "string", "pattern": "^[0-9]{1,20}$"}
		case "delay_seconds":
			schema = map[string]any{"type": "number", "exclusiveMinimum": 0, "maximum": 60}
		case "max_steps":
			schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 2000}
		case "max_decisions":
			schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 2000}
		case "navigation_mode":
			schema = map[string]any{"type": "string", "enum": []string{"luna"}}
		case "max_depth":
			schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 30}
		case "branch_id":
			schema = map[string]any{"type": "integer", "minimum": 1}
		case "skip_branch", "finish_branch", "retry_failed":
			schema = map[string]any{"type": "boolean"}
		case "commands":
			schema = map[string]any{"type": "array", "maxItems": 100, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 128, "pattern": "^/"}}
		case "actions", "reset_actions":
			schema = map[string]any{"type": "array", "minItems": 1, "maxItems": 20, "items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"kind"}, "properties": map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"input", "callback", "reply", "command"}}, "text": map[string]any{"type": "string", "maxLength": 4096}, "data_base64": map[string]any{"type": "string", "maxLength": 128}}}}
		case "as_photo":
			schema = map[string]any{"type": "boolean"}
		case "filename":
			schema = map[string]any{"type": "string", "minLength": 1, "maxLength": 255}
		case "message_ids":
			schema = map[string]any{"type": "array", "minItems": 1, "maxItems": 20, "uniqueItems": true, "items": map[string]any{"type": "integer", "minimum": 1, "maximum": 2147483647}}
		case "limit":
			schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 100}
		case "timeout_seconds":
			schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 60}
		case "cursor", "offset_id", "after_message_id", "row", "column", "skip":
			schema = map[string]any{"type": "integer", "minimum": 0, "maximum": 2147483647}
		case "message_id":
			schema = map[string]any{"type": "integer", "minimum": 1, "maximum": 2147483647}
		case "params":
			schema = map[string]any{"type": "object", "maxProperties": 128}
		case "query_id", "document_id":
			schema = map[string]any{"type": "string", "pattern": "^-?[0-9]{1,20}$"}
		case "query", "offset":
			schema = map[string]any{"type": "string", "maxLength": 512}
		default:
			schema = map[string]any{"type": "string", "minLength": 1, "maxLength": 4096}
		}
		props[key] = schema
	}
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func Handler(token string, backend Backend, ready func() bool) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "tg-bot-replicator", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: "Check get_me and resolve_username first. Named tools use the configured private bot dialog. raw_call exposes all methods of the pinned Telegram API schema with explicit parameters and account-wide scope, including writes. Prefer named tools. Inspect raw_describe before raw calls, including nested constructors. Never repeat an ambiguous write automatically.",
	})
	for _, tool := range tools {
		destructive := tool.write
		mcp.AddTool(s, &mcp.Tool{Name: tool.name, Description: tool.description, InputSchema: inputSchema(tool.fields), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: !tool.write, DestructiveHint: &destructive}}, func(ctx context.Context, _ *mcp.CallToolRequest, in Args) (*mcp.CallToolResult, any, error) {
			if !ready() {
				return nil, nil, errors.New("Telegram user session is not ready")
			}
			ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
			defer cancel()
			value, err := backend.Call(ctx, tool.name, in)
			if err != nil {
				return nil, nil, err
			}
			data, err := json.Marshal(value)
			if err != nil {
				return nil, nil, errors.New("cannot encode Telegram result")
			}
			if len(data) > 2<<20 {
				return nil, nil, errors.New("result too large; request fewer messages")
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
		})
	}
	protocol := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready() {
			http.Error(w, "not ready", 503)
			return
		}
		w.WriteHeader(200)
	})
	want := sha256.Sum256([]byte("Bearer " + token))
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		// Native MCP clients omit Origin. A browser must use this exact loopback origin.
		if origins := r.Header.Values("Origin"); len(origins) > 0 && (len(origins) != 1 || origins[0] != "http://"+r.Host) {
			http.Error(w, "origin denied", 403)
			return
		}
		headers := r.Header.Values("Authorization")
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if token == "" || len(headers) != 1 || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", 401)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		protocol.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
		if host != "localhost" && (err != nil || !ip.IsLoopback()) {
			http.Error(w, "invalid loopback host", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
