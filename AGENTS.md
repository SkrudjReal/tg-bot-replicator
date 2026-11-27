# tg-bot-replicator

## Project context

The goal is an automated repository for reproducing the observable functionality of other Telegram bots as completely as possible.

The approach consists of:

- A SKILL describing the architecture and the agent workflow for reproducing a bot.
- Historical reference templates: NotBupyc/aiogram-bot-template and SkrudjReal/bot-template. Studied revisions, results and comparison conditions are recorded in the [memory report](research/memory-2026-11-27/REPORT.md). Go with gotd was selected for the new scaffold after comparing alternatives. Measure this scaffold's own memory separately.
- An MCP bridge over MTProto for interacting with the source bot, observing its behavior and transferring confirmed scenarios into the implementation.

The target is a faithful reproduction of commands, conversations, buttons, states and accessible features. MTProto observation does not expose source code, internal databases or hidden server logic. Record unknown details explicitly.

## Current stage

The runtime uses Go and gotd. Comparative measurements are stored in `research/`. The scaffold in `cmd/bot` and `internal/` includes module registration, private-chat command handling over MTProto and an HTTP Mini App backend. It starts offline by default. See the [architecture](docs/architecture.md) for extension points and limitations, and the [README](README.md) for configuration.

The Go MCP bridge lives in `cmd/mcp`, `internal/agentmcp` and `internal/userclient`. It uses a separate user session, Streamable HTTP at `http://127.0.0.1:18769/mcp` and bearer authentication. See [startup and reproduction methodology](docs/telegram-mcp.md), the [Python parity matrix](docs/mcp-parity.md) and [verification evidence](docs/mcp-verification.md). A dedicated SKILL and scenario migration for a specific bot remain future work. Keep historical measurements separate from the application.

## Open questions

- Content and format of the dedicated reproduction SKILL.
- Source bot and the scenarios to reproduce.
- Automation boundaries and completeness criteria.
- Memory measurement under the intended workload, accounting for external services separately when added.

## Working rules

- Communicate with the user in Russian unless requested otherwise. Write all project documentation and agent instructions in English.
- Keep the architecture minimal. Add dependencies and features only when needed.
- Use `aas-skill-selector` before changing application logic.
- Verify observable behavior. Never present assumptions about the source bot's internals as facts.
- Keep tokens, API hashes, Telegram sessions and other secrets out of documentation and Git.

## Required MCP verification

- When implementing Telegram scenarios, start `bin/tg-mcp serve` following the guide and verify the bot through MCP after offline tests. If a server is already running, check `/readyz`, `get_me` and the target instead of starting another writer for the same session. Avoid unnecessary restarts of the bot runtime.
- Use a separate user session: a bot account cannot fully test another bot. Never run different clients concurrently with copies of the same auth key. Do not print secrets while loading the environment.
- Capture `get_updates {}` before each action, then send a message or click a button and call `wait_for_reply` with that cursor. Confirm the outcome with `get_messages` and `get_keyboard`; a callback may edit an existing message.
- To reproduce a source bot, collect a graph of observed states and transitions, sanitized fixtures and explicit coverage gaps using the documented method. Replay the same scenarios against the implementation. A command menu does not prove that a command works. Do not invent unknown server logic.
- Prefer named tools. Call `raw_describe` before `raw_call`, including nested constructors. Universal raw calls support all methods of the pinned API layer with explicit parameters and can mutate account-wide state or other dialogs. Use decimal strings for longs and `_` for constructors; see [raw API encoding and scope](docs/raw-api.md). Keep actions within the task. After a write timeout, inspect history before repeating the action.
- If no authorized user session is available, explicitly report that live verification was not performed. Stop only temporary MCP processes you started for testing; preserve the owner's persistent server.

## AI client profile isolation

- Launch project-owned Codex/AGY processes through `bin/tg-agent`, built from `cmd/agent`. See [agent profiles](docs/agent-profiles.md).
- Keep history, databases and MCP configuration in its per-workspace/provider profile. Reuse only existing authorization-file symlinks. Never link an entire native profile or reuse global session/history directories.
- Do not register this project's server in the owner's normal client configuration as a substitute for isolated launches. Preserve existing global settings and chats.
- Pass model, reasoning, streaming and resume options to the native CLI after the provider name. Resolve conversations only from the corresponding isolated profile.
