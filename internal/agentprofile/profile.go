// Package agentprofile prepares native AI clients with isolated persistent state.
package agentprofile

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"tg-bot-replicator/internal/privatestate"
)

type Config struct {
	HostHome, Workspace, StateDir, MCPURL, Token string
}
type Plan struct {
	Provider  string   `json:"provider"`
	Workspace string   `json:"workspace"`
	Home      string   `json:"home"`
	Config    string   `json:"config"`
	Binary    string   `json:"binary"`
	Env       []string `json:"-"`
}

// MCPSettings reads only the MCP connection settings, never Telegram credentials.
// Environment values take precedence; the optional file uses literal KEY=value lines.
func MCPSettings(path string) (token, addr string, err error) {
	token, addr = os.Getenv("MCP_TOKEN"), os.Getenv("MCP_ADDR")
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return token, addr, nil
	}
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", "", errors.New("MCP environment file must be a private regular file (0600)")
	}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "MCP_TOKEN":
			if token == "" {
				token = value
			}
		case "MCP_ADDR":
			if addr == "" {
				addr = value
			}
		}
	}
	return token, addr, scan.Err()
}

func Prepare(c Config, provider string) (Plan, error) {
	p := Plan{Provider: provider}
	if provider != "codex" && provider != "agy" {
		return p, errors.New("provider must be codex or agy")
	}
	host, err := filepath.EvalSymlinks(c.HostHome)
	if err != nil {
		return p, err
	}
	workspace, err := filepath.Abs(c.Workspace)
	if err != nil {
		return p, err
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return p, err
	}
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return p, errors.New("workspace must be an existing directory")
	}
	p.Workspace = workspace
	if len(c.Token) < 32 || strings.ContainsAny(c.Token, " \t\r\n") {
		return p, errors.New("MCP_TOKEN requires at least 32 non-whitespace characters")
	}
	if c.MCPURL == "" {
		c.MCPURL = "http://127.0.0.1:18769/mcp"
	}
	u, err := url.Parse(c.MCPURL)
	if err != nil {
		return p, errors.New("invalid MCP URL")
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || !ip.IsLoopback() || u.Scheme != "http" || u.User != nil || u.Path != "/mcp" || u.RawQuery != "" || u.Fragment != "" {
		return p, errors.New("MCP URL must be an HTTP numeric loopback address ending in /mcp")
	}
	binary, err := exec.LookPath(provider)
	if err != nil {
		return p, fmt.Errorf("%s CLI is unavailable on PATH", provider)
	}
	p.Binary, err = filepath.Abs(binary)
	if err != nil {
		return p, err
	}
	base := c.StateDir
	if base == "" {
		base = filepath.Join(host, ".local", "share", "tg-bot-replicator", "agents")
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return p, err
	}
	// Refuse managed roots that could reuse a native global profile.
	for _, global := range []string{host, filepath.Join(host, ".codex"), filepath.Join(host, ".gemini")} {
		if base == global || strings.HasPrefix(base, global+string(os.PathSeparator)) && global != host {
			return p, errors.New("agent state must be separate from native global profiles")
		}
	}
	if base == string(os.PathSeparator) {
		return p, errors.New("invalid agent state directory")
	}
	if err := privateDir(base); err != nil {
		return p, err
	}
	identity := fmt.Sprintf("%x", sha256.Sum256([]byte(workspace)))[:16]
	p.Home = filepath.Join(base, identity, provider)
	if err := privateDir(p.Home); err != nil {
		return p, err
	}
	lock, err := privatestate.Lock(p.Home)
	if err != nil {
		return p, err
	}
	defer lock.Close()
	for _, dir := range []string{".config", ".local/share", ".cache", ".codex", ".gemini/config", ".gemini/antigravity-cli"} {
		if err := privateDir(filepath.Join(p.Home, dir)); err != nil {
			return p, err
		}
	}
	if provider == "codex" {
		if err := authLink(filepath.Join(host, ".codex", "auth.json"), filepath.Join(p.Home, ".codex", "auth.json")); err != nil {
			return p, err
		}
		p.Config = filepath.Join(p.Home, ".codex", "config.toml")
		data := "cli_auth_credentials_store = \"file\"\n\n[mcp_servers.tg-replicator]\nurl = " + strconvQuote(c.MCPURL) + "\nbearer_token_env_var = \"MCP_TOKEN\"\n"
		if err := writePrivate(p.Config, []byte(data)); err != nil {
			return p, err
		}
	} else {
		if err := authLink(filepath.Join(host, ".gemini", "antigravity-cli", "antigravity-oauth-token"), filepath.Join(p.Home, ".gemini", "antigravity-cli", "antigravity-oauth-token")); err != nil {
			return p, err
		}
		p.Config = filepath.Join(p.Home, ".gemini", "config", "mcp_config.json")
		data, err := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{"tg-replicator": map[string]any{"url": c.MCPURL, "headers": map[string]string{"Authorization": "Bearer " + c.Token}}}}, "", "  ")
		if err != nil {
			return p, err
		}
		if err := writePrivate(p.Config, append(data, '\n')); err != nil {
			return p, err
		}
	}
	p.Env = environment(os.Environ(), map[string]string{
		"HOME": p.Home, "CODEX_HOME": filepath.Join(p.Home, ".codex"),
		"XDG_CONFIG_HOME": filepath.Join(p.Home, ".config"), "XDG_DATA_HOME": filepath.Join(p.Home, ".local", "share"), "XDG_CACHE_HOME": filepath.Join(p.Home, ".cache"),
		"MCP_TOKEN": c.Token,
	})
	return p, nil
}
func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

// Check every existing component before creating children, refusing symlink roots.
func privateDir(path string) error {
	path = filepath.Clean(path)
	var missing []string
	cursor := path
	for {
		info, err := os.Lstat(cursor)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("profile directory component is not a real directory: %s", cursor)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		missing = append(missing, cursor)
		parent := filepath.Dir(cursor)
		if parent == cursor {
			return errors.New("invalid directory")
		}
		cursor = parent
	}
	// An existing parent may itself be reached through a symlink.
	resolved, err := filepath.EvalSymlinks(cursor)
	if err != nil {
		return err
	}
	if resolved != cursor {
		return errors.New("profile directory may not traverse symlinks")
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("profile directories must be private (0700)")
	}
	return nil
}
func authLink(source, destination string) error {
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("existing CLI authorization file is unavailable; sign in using the normal CLI first")
	}
	info, err = os.Lstat(destination)
	if errors.Is(err, os.ErrNotExist) {
		return os.Symlink(source, destination)
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return errors.New("isolated authorization must remain a symlink; refusing to replace an existing file")
	}
	target, err := os.Readlink(destination)
	if err != nil {
		return err
	}
	if target != source {
		return errors.New("isolated authorization points to another source")
	}
	return nil
}
func writePrivate(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("managed client config must be a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func environment(base []string, override map[string]string) []string {
	values := map[string]string{}
	for _, entry := range base {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[key] = value
		}
	}
	for _, key := range []string{"AGY_HOME", "AGY_CONFIG_DIR", "CODEX_THREAD_ID", "CODEX_SESSION_ID", "AGY_CONVERSATION_ID"} {
		delete(values, key)
	}
	// Do not forward Telegram credentials from the MCP environment to AI clients.
	for _, key := range []string{"TG_API_ID", "TG_API_HASH", "TG_BOT_TOKEN"} {
		delete(values, key)
	}
	for key, value := range override {
		values[key] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+values[key])
	}
	return out
}
