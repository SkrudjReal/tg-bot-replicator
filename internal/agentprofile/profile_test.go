package agentprofile

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) Config {
	t.Helper()
	host := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".codex", ".gemini/antigravity-cli"} {
		if err := os.MkdirAll(filepath.Join(host, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{".codex/auth.json": "synthetic-codex-auth", ".codex/history.jsonl": "global-history", ".gemini/antigravity-cli/antigravity-oauth-token": "synthetic-agy-auth", ".gemini/antigravity-cli/history.jsonl": "global-history"} {
		if err := os.WriteFile(filepath.Join(host, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	binaries := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"codex", "agy"} {
		if err := os.Symlink(exe, filepath.Join(binaries, provider)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binaries+string(os.PathListSeparator)+os.Getenv("PATH"))
	return Config{HostHome: host, Workspace: workspace, StateDir: filepath.Join(host, "agents"), MCPURL: "http://127.0.0.1:18769/mcp", Token: strings.Repeat("x", 40)}
}
func TestSeparateProfilesAndChildWrites(t *testing.T) {
	c := fixture(t)
	t.Setenv("HOME", c.HostHome)
	t.Setenv("CODEX_HOME", filepath.Join(c.HostHome, ".codex"))
	t.Setenv("TG_API_HASH", "do-not-forward")
	t.Setenv("CODEX_THREAD_ID", "main-thread")
	for _, provider := range []string{"codex", "agy"} {
		t.Run(provider, func(t *testing.T) {
			p, err := Prepare(c, provider)
			if err != nil {
				t.Fatal(err)
			}
			if p.Home == c.HostHome || !strings.HasPrefix(p.Home, c.StateDir+"/") {
				t.Fatal("profile isolation failed")
			}
			paths := map[string]string{}
			for _, entry := range p.Env {
				k, v, _ := strings.Cut(entry, "=")
				paths[k] = v
			}
			if paths["HOME"] != p.Home || paths["CODEX_HOME"] != filepath.Join(p.Home, ".codex") || paths["TG_API_HASH"] != "" || paths["CODEX_THREAD_ID"] != "" {
				t.Fatal("invalid child environment")
			}
			auth := filepath.Join(p.Home, ".codex/auth.json")
			if provider == "agy" {
				auth = filepath.Join(p.Home, ".gemini/antigravity-cli/antigravity-oauth-token")
			}
			if info, err := os.Lstat(auth); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatal("auth was copied instead of linked")
			}
			command := exec.Command(p.Binary, "-test.run=^TestProfileChild$")
			command.Dir = p.Workspace
			command.Env = append(p.Env, "TG_PROFILE_TEST_CHILD="+provider)
			out, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("child failed: %v %s", err, out)
			}
			if _, err := os.Stat(filepath.Join(p.Home, "profile-child-history")); err != nil {
				t.Fatal("child history missing")
			}
			if _, err := Prepare(c, provider); err != nil {
				t.Fatal("cannot reuse profile", err)
			}
			other := c
			other.Workspace = t.TempDir()
			second, err := Prepare(other, provider)
			if err != nil || second.Home == p.Home {
				t.Fatal("workspaces share history", err)
			}
		})
	}
	for _, path := range []string{".codex/history.jsonl", ".gemini/antigravity-cli/history.jsonl"} {
		data, err := os.ReadFile(filepath.Join(c.HostHome, path))
		if err != nil || string(data) != "global-history" {
			t.Fatal("global history changed", err)
		}
	}
	if _, err := os.Stat(filepath.Join(c.HostHome, "profile-child-history")); !os.IsNotExist(err) {
		t.Fatal("child wrote into global home")
	}
}
func TestProfileChild(t *testing.T) {
	if os.Getenv("TG_PROFILE_TEST_CHILD") == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "profile-child-history"), []byte("isolated"), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestProfileGuards(t *testing.T) {
	for _, kind := range []string{"global-root", "codex-root", "symlink-root", "config-link", "auth-copy", "auth-other", "token", "url"} {
		t.Run(kind, func(t *testing.T) {
			c := fixture(t)
			switch kind {
			case "global-root":
				c.StateDir = c.HostHome
			case "codex-root":
				c.StateDir = filepath.Join(c.HostHome, ".codex")
			case "symlink-root":
				if err := os.Symlink(t.TempDir(), c.StateDir); err != nil {
					t.Fatal(err)
				}
			case "config-link", "auth-copy", "auth-other":
				p, err := Prepare(c, "codex")
				if err != nil {
					t.Fatal(err)
				}
				if kind == "config-link" {
					if err := os.Remove(p.Config); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(filepath.Join(c.HostHome, ".codex/history.jsonl"), p.Config); err != nil {
						t.Fatal(err)
					}
				} else {
					dest := filepath.Join(p.Home, ".codex/auth.json")
					if err := os.Remove(dest); err != nil {
						t.Fatal(err)
					}
					if kind == "auth-copy" {
						if err := os.WriteFile(dest, []byte("private"), 0600); err != nil {
							t.Fatal(err)
						}
					} else {
						if err := os.Symlink(filepath.Join(c.HostHome, ".codex/history.jsonl"), dest); err != nil {
							t.Fatal(err)
						}
					}
				}
			case "token":
				c.Token = "short"
			case "url":
				c.MCPURL = "http://example.com/mcp"
			}
			if _, err := Prepare(c, "codex"); err == nil {
				t.Fatal("unsafe profile accepted", kind)
			}
		})
	}
}
func TestGeneratedConfigAndMCPEnv(t *testing.T) {
	c := fixture(t)
	path := filepath.Join(t.TempDir(), "mcp.env")
	if err := os.WriteFile(path, []byte("TG_API_HASH=not-an-ai-credential\nMCP_ADDR=127.0.0.1:18769\nMCP_TOKEN="+c.Token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_ADDR", "")
	token, addr, err := MCPSettings(path)
	if err != nil || token != c.Token || addr != "127.0.0.1:18769" {
		t.Fatal("MCP env parsing failed", err)
	}
	t.Setenv("MCP_TOKEN", "override")
	token, _, err = MCPSettings(path)
	if err != nil || token != "override" {
		t.Fatal("environment precedence failed")
	}
	p, err := Prepare(c, "agy")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p.Config)
	if err != nil {
		t.Fatal(err)
	}
	var conf struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &conf); err != nil {
		t.Fatal(err)
	}
	if len(conf.MCPServers) != 1 || conf.MCPServers["tg-replicator"].Headers["Authorization"] != "Bearer "+c.Token {
		t.Fatal("incorrect MCP config")
	}
	info, err := os.Stat(p.Config)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("config exposes bearer")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := MCPSettings(path); err == nil {
		t.Fatal("public credential file accepted")
	}
}
