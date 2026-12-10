package agentmcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fixture struct{}

func (fixture) Call(_ context.Context, name string, a Args) (any, error) {
	if name == "download_queued_media" {
		return map[string]bool{"retry_failed": a.RetryFailed}, nil
	}
	if (name == "start_exploration" || name == "resume_exploration") && a.Navigation == "deterministic" {
		// A removed mode reaching the backend must make the schema regression fail.
		return map[string]bool{"incorrectly_accepted": true}, nil
	}
	if name == "click_button" {
		return map[string]int{"row": a.Row, "column": a.Column}, nil
	}
	if name == "get_me" {
		return map[string]string{"id": "9007199254740993"}, nil
	}
	return nil, errors.New("synthetic Telegram error")
}

type authTransport string

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+string(t))
	return http.DefaultTransport.RoundTrip(r)
}
func TestStreamableProtocol(t *testing.T) {
	const token = "fixture-only-abcdefghijklmnopqrstuvwxyz"
	srv := httptest.NewServer(Handler(token, fixture{}, func() bool { return true }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "offline-probe", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: authTransport(token)}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.InitializeResult().ServerInfo.Name != "tg-bot-replicator" {
		t.Fatal("wrong handshake")
	}
	coordinates, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "click_button", Arguments: map[string]any{"message_id": 42, "row": 2, "column": 1}})
	if err != nil || coordinates.IsError || !strings.Contains(coordinates.Content[0].(*mcp.TextContent).Text, `"row":2`) || !strings.Contains(coordinates.Content[0].(*mcp.TextContent).Text, `"column":1`) {
		t.Fatalf("lowercase MCP coordinates were lost: %+v %v", coordinates, err)
	}
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != len(tools) {
		t.Fatal("tools/list failed", err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "get_media_queue" && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
			t.Fatal("media queue inspection must remain read-only")
		}
		if tool.Name == "download_queued_media" && (tool.Annotations == nil || tool.Annotations.ReadOnlyHint) {
			t.Fatal("media downloads write local files")
		}
		if tool.Name == "start_exploration" || tool.Name == "resume_exploration" {
			data, err := json.Marshal(tool.InputSchema)
			if err != nil || !strings.Contains(string(data), `"enum":["luna"]`) {
				t.Fatalf("discovery schema must expose only Luna: %s (%v)", data, err)
			}
		}
		if tool.Name == "luna_preview" && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
			t.Fatal("Luna preview must remain a read-only tool")
		}
		if tool.Name == "get_messages" {
			t.Fatal("individual message retrieval must not be exposed")
		}
		if tool.Name == "raw_call" && (tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint) {
			t.Fatal("universal raw calls must not advertise read-only access")
		}
	}
	batch, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "download_queued_media", Arguments: map[string]any{"retry_failed": true, "limit": 5}})
	if err != nil || batch.IsError || !strings.Contains(batch.Content[0].(*mcp.TextContent).Text, `"retry_failed":true`) {
		t.Fatal("media retry flag did not reach backend", batch, err)
	}
	for _, test := range []struct {
		name string
		args map[string]any
		bad  bool
	}{
		{"get_me", nil, false}, {"get_chat", nil, true}, {"read_events", map[string]any{"limit": 0}, true}, {"start_exploration", map[string]any{"delay_seconds": 0}, true}, {"get_me", map[string]any{"target": "another"}, true},
		{"start_exploration", map[string]any{"delay_seconds": 1, "navigation_mode": "deterministic"}, true},
		{"resume_exploration", map[string]any{"branch_id": 1, "navigation_mode": "deterministic"}, true},
	} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: test.args})
		if err != nil || result == nil || result.IsError != test.bad {
			t.Fatalf("%s: %+v %v", test.name, result, err)
		}
		if !test.bad && !strings.Contains(result.Content[0].(*mcp.TextContent).Text, `"9007199254740993"`) {
			t.Fatal("64-bit ID lost")
		}
	}
}
func TestHTTPBoundary(t *testing.T) {
	const token = "fixture-only-abcdefghijklmnopqrstuvwxyz"
	h := Handler(token, fixture{}, func() bool { return false })
	for _, tc := range []struct {
		path, host, origin, bearer string
		want                       int
	}{
		{"/healthz", "127.0.0.1:18769", "", "", 200}, {"/readyz", "127.0.0.1:18769", "", "", 503},
		{"/mcp", "127.0.0.1:18769", "", "", 401}, {"/mcp", "evil.example", "http://evil.example", token, 403},
		{"/mcp", "127.0.0.1:18769", "https://evil.example", token, 403},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.bearer != "" {
			r.Header.Set("Authorization", "Bearer "+tc.bearer)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s: %d", tc.path, tc.host, w.Code)
		}
	}
}
