<div align="center">

# ✦ TG Bot Replicator

A modular Telegram bot scaffold built with Go and gotd, with an HTTP API for Mini Apps.

[![Issues](https://img.shields.io/github/issues/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=f0abfc&labelColor=19152e)](https://github.com/SkrudjReal/tg-bot-replicator/issues)
[![Pull requests](https://img.shields.io/github/issues-pr/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=c4b5fd&labelColor=19152e)](https://github.com/SkrudjReal/tg-bot-replicator/pulls)
[![Stars](https://img.shields.io/github/stars/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=c4b5fd&labelColor=19152e)](https://github.com/SkrudjReal/tg-bot-replicator/stargazers)
[![Forks](https://img.shields.io/github/forks/SkrudjReal/tg-bot-replicator?style=for-the-badge&color=a5b4fc&labelColor=19152e)](https://github.com/SkrudjReal/tg-bot-replicator/forks)

[Quick start](#quick-start) · [Components](#components) · [Documentation](#documentation) · [Report an issue](https://github.com/SkrudjReal/tg-bot-replicator/issues/new)

</div>

## Components

| Component | Purpose |
| --- | --- |
| Bot runtime | Modular Go/gotd MTProto bot with a Mini App backend |
| Telegram MCP | 28 workflow/discovery tools, including raw access to all 869 methods in the pinned API layer 233 |
| AI launcher | Native Codex/AGY clients with isolated history and shared authorization links |

## Quick start

From the project root on Linux or WSL with Go 1.25+, run:

```sh
BOT_MODE=offline go run ./cmd/bot
```

Check readiness in another terminal. Expect HTTP 200.

```sh
curl -i http://127.0.0.1:8080/readyz
```

Offline mode starts the HTTP server without connecting to Telegram or creating a session. Press Ctrl+C to stop. To build and check the application:

```sh
go build -o bin/bot ./cmd/bot
go build -o bin/tg-mcp ./cmd/mcp
go build -o bin/tg-agent ./cmd/agent
go test ./...
go vet ./...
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
- [Universal raw API calls](docs/raw-api.md)
- [Isolated Codex/AGY profiles](docs/agent-profiles.md)
- [Coverage matrix](docs/mcp-parity.md) and [verification evidence](docs/mcp-verification.md)
