package userclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type decisionTransport func(*http.Request) (*http.Response, error)

func (f decisionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLunaValidatesClosedChoiceAndDoesNotRetry(t *testing.T) {
	good := `{"answers":[{"type":"choice","name":"next_action","choice":"0","confidence":0.95,"probabilities":[{"value":"0","probability":0.95},{"value":"agent","probability":0.05}]}]}`
	for _, tc := range []struct {
		name, body string
		status     int
		ok         bool
	}{
		{"valid", good, 200, true},
		{"unknown_id", strings.Replace(good, `"choice":"0"`, `"choice":"raw_call"`, 1), 200, false},
		{"missing_probability", strings.Replace(good, `,"probability":0.05`, "", 1), 200, false},
		{"duplicate_probability", strings.Replace(good, `"value":"agent"`, `"value":"0"`, 1), 200, false},
		{"invalid_sum", strings.Replace(good, `"probability":0.95`, `"probability":0.50`, 1), 200, false},
		{"refusal", `{"answers":[{"type":"refusal","name":"next_action"}]}`, 200, false},
		{"rate_limit", `API secret echoed here must not appear in error`, 429, false},
		{"malformed", `not JSON`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := &lunaClient{key: "test-key-never-log", http: &http.Client{Transport: decisionTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != "https://api.openai.com/v1/decisions" || r.Header.Get("Authorization") != "Bearer test-key-never-log" {
					t.Fatal("wrong endpoint or authorization")
				}
				var request struct {
					Model     string `json:"model"`
					Questions []struct {
						Type    string            `json:"type"`
						Name    string            `json:"name"`
						Choices []json.RawMessage `json:"choices"`
					} `json:"questions"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "gpt-6-luna" || len(request.Questions) != 1 || len(request.Questions[0].Choices) != 2 {
					t.Fatal("invalid Decisions request", err)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{}}, nil
			})}}
			v, err := c.Choose(context.Background(), []string{"A menu"}, map[string]string{"0": "Open section", "agent": "Review"})
			if (err == nil) != tc.ok || calls != 1 {
				t.Fatal("wrong acceptance or retry count", v, err, calls)
			}
			if err != nil && strings.Contains(err.Error(), "secret echoed") {
				t.Fatal("response body leaked")
			}
		})
	}
}
func TestLunaKeyFileIsPrivate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "luna.key")
	if err := os.WriteFile(p, []byte("test-key-not-a-real-credential"), 0644); err != nil {
		t.Fatal(err)
	}
	// Creation permissions are filtered by the process umask. Make this fixture
	// actually public even when the checkout is tested under a private umask.
	if err := os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLuna(p); err == nil {
		t.Fatal("public key file accepted")
	}
	if err := os.Chmod(p, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLuna(p); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLuna(link); err == nil {
		t.Fatal("symlink accepted")
	}
}
