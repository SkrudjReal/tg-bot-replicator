<div align="center">

# ✦ TG Bot Replicator

**MCP server + gotd MTProto bot template for AI agents.**

[![Issues](https://img.shields.io/github/issues/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=f0abfc&labelColor=19152e&cacheSeconds=300)](https://github.com/SkrudjReal/tg-bot-replicator/issues)
[![Pull requests](https://img.shields.io/github/issues-pr/SkrudjReal/tg-bot-replicator?style=for-the-badge&label=Pull%20requests&color=a5b4fc&labelColor=19152e&cacheSeconds=300)](https://github.com/SkrudjReal/tg-bot-replicator/pulls)
[![Stars](https://img.shields.io/github/stars/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=c4b5fd&labelColor=19152e&cacheSeconds=300)](https://github.com/SkrudjReal/tg-bot-replicator/stargazers)
[![Forks](https://img.shields.io/github/forks/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=a5b4fc&labelColor=19152e&cacheSeconds=300)](https://github.com/SkrudjReal/tg-bot-replicator/forks)

[Quick start](#quick-start) · [Components](#components) · [Documentation](#documentation) · [Report an issue](https://github.com/SkrudjReal/tg-bot-replicator/issues/new)

</div>

**Give an AI agent a real Telegram user account and a bot implementation to build.** The MCP server lets it inspect a source bot's commands, conversations, keyboards and media, map the behavior, implement the same functionality in the gotd template, and replay those scenarios against its own bot.

The goal is a complete reproduction of the source bot's **observable functionality**, backed by recorded transitions and tests. MTProto interaction reveals behavior; it does not reveal private source code, databases or unobserved server rules.

## Components

| Component | Purpose |
| --- | --- |
| Bot template | Modular Go/gotd bot using MTProto directly, with command routing, persisted update state and a Mini App backend |
| User-account MCP | Native tools for selected dialogs, events, Luna navigation, queued media and strict replica verification; universal raw access to the pinned Telegram schema |
| AI launcher | Native Codex/AGY clients with isolated history and shared authorization links |

## Why MTProto and gotd?

| Choice | What it means for an AI agent |
| --- | --- |
| **MTProto instead of only Bot API** | The MCP can sign in as a normal Telegram user, interact with source bots and verify the implemented bot from the user's side. Bot API authenticates a bot account, not a normal user |
| **gotd instead of aiogram** | gotd provides typed MTProto clients in Go for both user and bot accounts. aiogram is a Python Bot API framework; it does not provide the user-account MTProto bridge this workflow needs |
| **One protocol, separate accounts** | The template runs the bot; MCP runs a separate user session. The same agent tools investigate the source and test the reproduction |
| **Native Go runtime** | Compiled binaries with explicit resource and lifecycle control. Measure memory and response timing under your own workload; no universal protocol/language ranking is promised |

See [MTProto vs Bot API and gotd vs aiogram](docs/why-mtproto.md) for the trade-offs and measurement conditions.

This development branch also provides an optional schema-driven GTG bot
backend. It requires the modified local GTG library; see the
[GTG setup, verification and current limits](docs/gtg-backend.md).

## Reproduce and test a bot

1. Authorize a separate test user, reuse the MCP server and select explicit source/replica bot dialogs.
2. Configure Luna Decisions through private `MCP_LUNA_KEY_FILE`; connect your agent through native MCP integration.
3. Run bounded Luna source discovery. Go observes messages, edits and deletions; the main agent resolves input/ambiguity. Record repeated interaction flows once and preserve actual differences.
4. Go automatically queues media references. At the end, batch-download files and export a sanitized behavior/coverage specification.
5. Implement the observed behavior as project modules, then replay source scenarios against your own bot. Keep real differences and unverified behavior explicit.

Follow the [MCP setup and reproduction methodology](docs/telegram-mcp.md). This is a toolkit for agent-driven reproduction, not a one-command automatic clone.

## Quick start

From the project root on Linux or WSL with Go 1.26+, run:

```sh
BOT_MODE=offline go run ./cmd/bot
```

Check readiness in another terminal. Expect HTTP 200.

```sh
curl -i http://127.0.0.1:8080/readyz
```

Offline mode starts the HTTP server without connecting to Telegram or creating a session. Press Ctrl+C to stop. To build and check the application:

```sh
GOMAXPROCS=2 GOMEMLIMIT=2GiB go build -p=1 -o bin/bot ./cmd/bot
GOMAXPROCS=2 GOMEMLIMIT=2GiB go build -p=1 -o bin/tg-mcp ./cmd/mcp
GOMAXPROCS=2 GOMEMLIMIT=2GiB go build -p=1 -o bin/tg-agent ./cmd/agent
GOMAXPROCS=2 GOMEMLIMIT=2GiB go test -p=1 ./...
GOMAXPROCS=2 GOMEMLIMIT=2GiB go vet -p=1 ./...
```

## Configuration

The application reads its process environment.

| Variable | Purpose |
| --- | --- |
| `BOT_MODE` | Defaults to `offline`. Use `telegram` to connect over MTProto |
| `HTTP_ADDR` | HTTP listen address; defaults to `127.0.0.1:8080` |
| `TG_API_ID`, `TG_API_HASH` | Telegram API application credentials for `telegram` mode |
| `TG_BOT_TOKEN` | Bot token for MTProto and Mini App validation. A synthetic key can be used for offline tests |
| `STATE_DIR` | Private session and update-state directory. Defaults to `.state` relative to the working directory |
| `MINI_APP_URL` | Public HTTPS URL of your frontend. When configured, `/start` in a private chat includes a Mini App button |

For Telegram mode, supply credentials through a secret manager or service environment, then run `BOT_MODE=telegram ./bin/bot`. Private chats support `/start` and `/help`. `/start` also works without a Mini App.

| HTTP | Response |
| --- | --- |
| `GET /healthz` | 200 when the HTTP server accepts requests |
| `GET /readyz` | 200 in offline mode. Telegram mode requires an authorized bot, a running update manager and a ready primary connection |
| `GET /api/me` | JSON containing `id` and `first_name` after validating `Authorization: tma <initData>`. Returns 401 for invalid data and 503 if the server key is missing |

The scaffold includes the Mini App backend. Host the frontend separately on your HTTPS domain. See the [architecture guide](docs/architecture.md) for routing, authentication and module registration, and the [MCP guide](docs/telegram-mcp.md) for agent-driven testing and behavior reproduction.

## Documentation

- [Architecture and modules](docs/architecture.md)
- [Telegram MCP setup and reproduction methodology](docs/telegram-mcp.md)
- [Why MTProto and gotd](docs/why-mtproto.md)
- [Universal raw API calls](docs/raw-api.md)
- [Isolated Codex/AGY profiles](docs/agent-profiles.md)
- [Tool coverage](docs/tool-coverage.md) and [verification workflow](docs/mcp-verification.md)

- [Luna discovery and replay](docs/luna-navigation.md)
- [Deferred media collection](docs/media-collection.md)
- [Measurement methodology](docs/benchmarking.md)
- [Project knowledge graph](graphify-out/START_HERE.md)
