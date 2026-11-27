// Command tg-agent launches a native AI CLI with project-isolated history.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"syscall"

	"tg-bot-replicator/internal/agentprofile"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	account, err := user.Current()
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("tg-agent", flag.ContinueOnError)
	workspace := flags.String("workspace", cwd, "Project workspace (determines the isolated history)")
	state := flags.String("state-dir", "", "Private profile root; defaults to ~/.local/share/tg-bot-replicator/agents")
	envFile := flags.String("mcp-env", filepath.Join(account.HomeDir, ".config", "tg-bot-replicator", "mcp.env"), "Private KEY=value file; only MCP_TOKEN and MCP_ADDR are read")
	mcpURL := flags.String("mcp-url", "", "Loopback Streamable HTTP endpoint")
	prepare := flags.Bool("prepare", false, "Prepare profiles and print paths without launching the CLI")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "usage: tg-agent [launcher options] codex|agy [native CLI arguments...]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	args := flags.Args()
	if len(args) == 0 {
		flags.Usage()
		return fmt.Errorf("provider is required")
	}
	token, addr, err := agentprofile.MCPSettings(*envFile)
	if err != nil {
		return err
	}
	endpoint := *mcpURL
	if endpoint == "" && addr != "" {
		endpoint = "http://" + addr + "/mcp"
	}
	plan, err := agentprofile.Prepare(agentprofile.Config{HostHome: account.HomeDir, Workspace: *workspace, StateDir: *state, MCPURL: endpoint, Token: token}, args[0])
	if err != nil {
		return err
	}
	if *prepare {
		return json.NewEncoder(os.Stdout).Encode(plan)
	}
	if err := os.Chdir(plan.Workspace); err != nil {
		return err
	}
	syscall.Umask(0077)
	// Replace the launcher so terminal behavior, signals and exit status stay native.
	return syscall.Exec(plan.Binary, append([]string{plan.Binary}, args[1:]...), plan.Env)
}
