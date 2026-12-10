# Install MCP into the agent's native client

The installer builds the Go MCP server, starts it as a systemd user service or reuses an existing server, and registers the endpoint in the selected Codex/AGY profile. Restart the AI client afterward so it discovers the tools. A prompt hook is not required: the registration is persistent client configuration.

## Requirements

Linux/WSL, Bash, Go compatible with this module, Python 3.11+ and curl. The selected native `codex` or `agy` CLI must be on PATH. Managing the service also requires a running systemd user manager. The installer does not install system packages or request a new AI login.

Python is used only to validate and atomically update private configuration files while preserving unrelated settings. It never sends MCP requests, runs Telegram scenarios or acts as an agent tool client.

## Install for the current agent

Run from the checkout. The agent must choose the client it is actually running in, regardless of the model's provider:

```sh
bash install.sh --client codex
# Or, when running inside AGY:
bash install.sh --client agy
```

Without a client argument, auto-detection recognizes a Codex thread or a single installed supported CLI. If both clients are installed and the context is ambiguous, installation stops and requests an explicit choice.

The private environment file defaults to `~/.config/tg-bot-replicator/mcp.env`. If missing, a mode-0600 template with a random bearer is created. Fill in `TG_API_ID`, `TG_API_HASH`, `MCP_TARGET` and an absolute `MCP_STATE_DIR`, then rerun. Values are literal `KEY=value` entries, without shell expansion or surrounding quotes. Never paste secrets into agent prompts, command arguments or the repository.

If no native gotd user session exists, the owner runs the interactive login in a terminal:

```sh
bash install.sh --client codex --login
```

This uses the native `tg-mcp login` flow with hidden phone/code/password input. Do not import or copy another application's authorization automatically. An existing independently authorized gotd session can be reused, provided no other client is concurrently using that auth key.

## Reuse an existing server

For an already running MCP, including a separate experiment checkout:

```sh
bash install.sh --client codex --reuse --env-file /path/to/private/mcp.env
```

`--reuse` checks readiness and registers that address. Its private connection file only needs `MCP_TOKEN` and `MCP_ADDR`; Telegram API credentials remain with the existing server. It does not create/change services, log in or start another Telegram connection. Readiness alone does not establish Telegram identity: verify `get_me` and `resolve_username` through native MCP tools after restarting the client. `--reuse` cannot be combined with `--login`.

Without `--reuse`, installation writes a managed user unit named `tg-bot-replicator-mcp.service`, enables it and waits for readiness before changing client configuration. Use `--service-name NAME` for a separate independent installation. An unrelated unit or a server already using the address is not replaced. A connection/session failure leaves the client configuration unchanged; inspect `systemctl --user status tg-bot-replicator-mcp.service`. The service uses mode-0700 state, a private environment file, umask 0077, disabled core dumps and bounded restart attempts.

On WSL without a user systemd manager, start `tg-mcp serve` with its private environment yourself, then use `--reuse`. The installer does not change the normal bot runtime.

## Current profile vs isolated child agents

The default `--profile current` adds only `tg-replicator` to:

- Codex: `$CODEX_HOME/config.toml`, or `~/.codex/config.toml` when unset.
- AGY: the current process HOME's `.gemini/config/mcp_config.json`.

Other servers and settings are preserved. Changed configuration gets a private backup; writes are atomic and mode 0600. The bearer is stored in the private HTTP headers configuration so a restarted GUI client does not need to inherit an exported shell variable. No credentials are printed or passed as command-line arguments.

For project-owned child agents, keep history isolation:

```sh
bash install.sh --client codex --profile isolated --reuse --env-file /path/to/private/mcp.env
```

This prepares the [existing isolated launcher profile](agent-profiles.md) instead of changing the current client. Start that agent through `bin/tg-agent` with the same workspace and environment-file selection. Preparing an isolated profile does not add tools to an already running normal-profile agent.

## Required restart and verification

1. After successful installation, tell the user which client/profile was configured and ask them to restart its CLI or reload/reopen its VS Code client. Do not claim that an existing agent turn gained tools automatically.
2. After restart, verify the native tool list contains `tg-replicator` tools.
3. Invoke native `get_me` and `resolve_username` and confirm the user account and target bot against the task.
4. Continue research/testing through native MCP calls. Never substitute Python clients, curl/JSON-RPC loops or scripted crawlers. Do not bypass client approval controls.

Health probes in the installer are ordinary HTTP readiness checks, not MCP tool calls. No Telegram message or AI completion is sent by installation.

Builds use `GOMAXPROCS=2`, `GOMEMLIMIT=2GiB`, `-p=1` and a shared `flock` to prevent overlapping installer builds across checkouts on constrained WSL hosts. These are child-process settings; WSL memory and swap limits are not changed.
