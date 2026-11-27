package agentmcp

import (
	"context"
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
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != len(tools) {
		t.Fatal("tools/list failed", err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "raw_call" && (tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint) {
			t.Fatal("universal raw calls must not advertise read-only access")
		}
	}
	for _, test := range []struct {
		name string
		args map[string]any
		bad  bool
	}{
		{"get_me", nil, false}, {"get_chat", nil, true}, {"get_messages", map[string]any{"message_ids": []int{0}}, true}, {"get_me", map[string]any{"target": "another"}, true},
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
