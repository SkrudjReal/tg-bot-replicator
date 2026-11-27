# Isolated Codex and AGY profiles

Use the Go `tg-agent` launcher for AI processes associated with this project. It reuses existing AI authorization while keeping conversations, local databases, caches and MCP configuration separate from the owner's normal CLI/IDE profiles. No additional AI API key or login is required when the native CLI is already authorized.

## Build and launch

From the repository root:

```sh
go build -o bin/tg-agent ./cmd/agent
./bin/tg-agent --prepare codex
./bin/tg-agent --prepare agy
```

`--prepare` creates the selected provider's profile and prints paths without secrets. Then launch a native CLI through the same wrapper:

```sh
./bin/tg-agent codex
./bin/tg-agent codex exec 'Inspect the bot through MCP and report its current behavior.'
./bin/tg-agent agy
./bin/tg-agent agy --print 'Inspect the bot through MCP and report its current behavior.'
```

All arguments after `codex` or `agy` are native CLI arguments. Choose models, reasoning, resume or streaming options using the installed client's normal flags. Existing native `codex app-server` and AGY stream-json interfaces can also run through this launcher. It does not implement a second AI protocol or expose recursive AI-spawning MCP tools. The native process replaces the launcher, preserving terminal I/O, signals and exit status. No approval bypass is added.

Start the Telegram MCP separately using the [MCP guide](telegram-mcp.md). The launcher does not start another Telegram session or restart an existing server. It writes a `tg-replicator` MCP entry only into the isolated client configuration.

## Profile layout

Default root:

```text
~/.local/share/tg-bot-replicator/agents/<workspace-hash>/
├── codex/
│   ├── .codex/
│   │   ├── auth.json -> ~/.codex/auth.json
│   │   ├── config.toml
│   │   └── sessions/, databases and other native Codex state
│   ├── .config/
│   ├── .local/share/
│   └── .cache/
└── agy/
    ├── .gemini/
    │   ├── antigravity-cli/
    │   │   ├── antigravity-oauth-token -> ~/.gemini/antigravity-cli/antigravity-oauth-token
    │   │   └── conversations/, databases and other native AGY state
    │   └── config/mcp_config.json
    ├── .config/
    ├── .local/share/
    └── .cache/
```

The hash is derived from the canonical workspace path. Launching repeatedly for the same workspace/provider reuses its isolated history. Different workspaces and providers use different directories. To keep the same profile when launching from a subdirectory, explicitly set `--workspace` to the project root.

The launcher sets `HOME` and XDG config/data/cache paths in the child environment and explicitly sets `CODEX_HOME` to the isolated `.codex`. Installed AGY uses `HOME`; `AGY_HOME` alone is not a supported isolation mechanism in the tested CLI. Only the authorization files are symlinked. Global configuration, hooks, plugins, history, sessions and databases are not copied or linked. The shared native executables are resolved on the original PATH before changing the child environment.

This separates native history locations. It is not a filesystem sandbox: a deliberately issued command can still access other host paths. Use the CLI's own sandbox controls when a task needs stronger restrictions. Existing chats are not moved or deleted. Avoid remote-agent options if local-only history is required.

## Connection settings

Launcher flags must precede the provider name:

| Flag | Meaning |
| --- | --- |
| `--workspace DIR` | Working directory and profile identity; defaults to the current directory |
| `--state-dir DIR` | Alternate private profile root; native global profile roots are rejected |
| `--mcp-env FILE` | Private literal `KEY=value` file; defaults to `~/.config/tg-bot-replicator/mcp.env` |
| `--mcp-url URL` | Override the numeric loopback HTTP endpoint ending in `/mcp` |
| `--prepare` | Prepare configuration and show paths without launching an AI client |

Only `MCP_TOKEN` and `MCP_ADDR` are read from the optional environment file. Existing environment values take precedence. The default URL is `http://127.0.0.1:18769/mcp`; `MCP_ADDR` changes its address. The file must be mode 0600 and the bearer must contain at least 32 non-whitespace characters. Telegram application credentials from that file are not imported into AI processes; inherited `TG_API_ID`, `TG_API_HASH` and `TG_BOT_TOKEN` are also removed.

Codex references `MCP_TOKEN` through `bearer_token_env_var`. AGY stores the HTTP Authorization header in its private generated config, mode 0600. Never commit this state or print its contents. Managed config files are regenerated at launch; change connection settings through flags/environment rather than editing generated files. The launcher's JSON path report omits the environment and bearer.

Authorization links must point to the expected existing native credential files. An unexpected link, a regular file replacing the link or a symlinked profile/config directory causes an error rather than silently mixing profiles. If a client replaces an auth symlink during credential refresh, review and reconcile that file before restoring the link; the launcher will not discard it. Sharing authorization means token refresh or revocation can affect both profiles; it does not share conversation history.

## Verification

Run `go test -race ./internal/agentprofile` for synthetic checks of separate child-process writes, profile reuse, workspace separation, auth links, config permissions, environment filtering and rejection of native global roots or unexpected symlinks. Native checks use the installed clients:

```sh
./bin/tg-agent codex login status
./bin/tg-agent codex mcp get tg-replicator
./bin/tg-agent agy models
```

A real AI request is a separate live check. Confirm its returned conversation/thread ID is stored under the isolated profile and absent from the owner's normal history. See [verification evidence](mcp-verification.md) for results and limitations.
