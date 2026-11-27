# Architecture

One Go process serves Telegram over MTProto and Mini App requests over HTTP. Product behavior lives in `internal/modules`. The built-in `welcome` module registers two private-chat commands and an authenticated profile route. The bot runtime isolates gotd behind its Telegram adapter. The application starts without an external database, broker or frontend build.

```mermaid
flowchart LR
    TG["Telegram MTProto"] --> U["gotd updates.Manager"]
    U --> C["Command router"]
    C --> M["welcome module"]
    M --> R["Command reply"]
    R --> S["messages.sendMessage"]
    S --> TG
    S --> H["UpdateHook · RPC queue"]
    H --> U
    U <--> F["State file"]
    W["Mini App over HTTPS"] --> A["HTTP · initData validation"]
    A --> M
```

| Package | Responsibility |
| --- | --- |
| `cmd/bot` | Loads the environment, creates a JSON logger and handles SIGINT/SIGTERM |
| `internal/app` | Registers modules, shares a context between HTTP and Telegram, manages readiness and shutdown |
| `internal/bot` | Parses `/command[@bot] argument` and passes the argument, message ID and user ID to the handler |
| `internal/modules/welcome` | Builds reply text and buttons and returns the authenticated user's profile |
| `internal/miniapp` | Validates the signature and launch age, then passes the verified user through the HTTP request context |
| `internal/mtproto` | Authorizes the bot, handles incoming private messages and translates module replies into Telegram RPC calls |
| `internal/config` | Validates mode, addresses and required credentials before connecting |
| `cmd/agent`, `internal/agentprofile` | Launch native Codex/AGY with isolated per-workspace history, shared auth links and private MCP configuration; see [agent profiles](agent-profiles.md) |
| `cmd/mcp`, `internal/agentmcp` | Expose agent tools through a separate Streamable HTTP process |
| `internal/userclient` | Maintains the MCP user connection, target-bound operations and a bounded update journal |
| `internal/tljson` | Converts schema-shaped JSON into generated gotd objects and decodes universal raw results; see [raw API](raw-api.md) |
| `internal/privatestate` | Provides shared private session storage and exclusive directory locking |

## Command flow and recovery

In `telegram` mode, startup takes an exclusive lock on `STATE_DIR`. Each directory belongs to one bot instance. Use a private local filesystem with Linux `flock` and atomic rename semantics. The directory is created with mode 0700. Session and update files use mode 0600 and contain private Telegram data. Both stores replace files through a temporary file in the same directory.

The client restores `session.json` or authorizes with the bot token. Before starting handlers, it checks the bot flag and matches the authorized account ID against the token's numeric prefix. The gotd manager persists update state, PTS and access hashes in `updates.json`. On startup it buffers early updates and synchronizes state with Telegram. To reply, the adapter obtains the user's access hash from the update or persisted state.

The handler accepts private-chat messages and ignores outgoing messages, groups and commands addressed to another bot. Outgoing RPC results containing updates also pass through `updates.Manager`. Because gotd runs handlers while processing the incoming queue, `hook.UpdateHook` passes RPC results to a separate goroutine, which returns them to the manager in order. The buffer holds up to 256 responses. Overflow returns a processing error and stops the process so it can recover from the last checkpoint.

Gotd reconnects after a temporary connection loss. Readiness returns 503 during that period. An update-processing or persistence error terminates the runtime. If the user has blocked the bot, deleted the account or the chat forbids writing, the send is treated as completed. The same applies when Telegram has already accepted a message with that `random_id`. Other send errors terminate the process. For `FLOOD_WAIT`, logs include the delay requested by Telegram in seconds. Configure supervisor restart delays to respect Telegram limits.

Updates may be redelivered after restart. For a command reply, `random_id` is derived deterministically from the bot ID, peer ID and incoming message ID. Telegram receives the same identifier on a retry. Balance changes, order creation and other module operations need their own idempotency keys and transactions. Power loss may roll back the most recent filesystem changes.

On SIGINT/SIGTERM, the application cancels the MTProto context and gives HTTP up to five seconds to finish active requests. A fatal error in either transport shuts down the other. Historical benchmark RSS values apply to the scenarios in `research/`; measure this application's memory separately.

## Mini App

Publish the frontend on your HTTPS domain. Configure a reverse proxy to serve frontend assets at `/app/` and forward `/api/` requests to Go. Set `MINI_APP_URL` to the full `/app/` URL. The button below `/start` then opens an inline WebView in a private chat. The Go HTTP server serves the API and readiness probes. This scaffold does not include a frontend.

The frontend obtains the original `Telegram.WebApp.initData` string through the official Telegram SDK and sends it as `Authorization: tma <initData>` to `GET /api/me`. Keep it out of the page URL and request query parameters. The response is JSON such as `{"id":42,"first_name":"Anna"}` with `Cache-Control: no-store`.

Middleware decodes query fields once, rejects duplicate names, sorts them and computes HMAC-SHA256 using a secret derived from the bot token and `WebAppData`. Only `hash` is excluded from the checked string. The `signature` field, when present, participates in HMAC validation. Signature comparison takes constant time. The server checks a positive user ID, name and `auth_date`. Launch data expires after five minutes; future timestamps are rejected. This expiration is application policy. See [Telegram's official validation documentation](https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app).

Launch data can be reused within its validity window. For a long-lived UI, add an exchange of fresh `initData` for an application session. Modules must separately check access to specific objects before writes. Both the proxy and application must exclude the Authorization header from logs.

## Adding a module

1. Create a package under `internal/modules/`. Follow `welcome.Register`: accept the command registry, authenticated HTTP router and only the dependencies the module needs.
2. Register commands with `commands.Handle`. A handler receives `context.Context` and `bot.Message`, returning `bot.Reply` and an error. For HTTP, use a pattern such as `"GET /api/…"` and `miniapp.CurrentUser(r.Context())`.
3. Register the module in `internal/app.Run` before starting transports. Duplicate command names and conflicting HTTP patterns fail startup immediately. Add a module test using a synthetic message or HTTP request.
4. If MySQL/PostgreSQL or Redis is needed, create the client in `app.Run`, inject the module's repository interface and close the client after transports stop. Give background jobs the shared context and wait for them through the runtime group. Migrations and schema belong to the module that stores the data.

A minimal command registration in a new package:

```go
func Register(commands bot.Commands) {
    commands.Handle("ping", func(context.Context, bot.Message) (bot.Reply, error) {
        return bot.Reply{Text: "pong"}, nil
    })
}
```

Store conversation state by user and chat ID in the relevant module's repository. To add callback buttons to the bot runtime, implement the corresponding gotd update adapter, action contract and ownership checks. These bot features and scenario migration remain future work. The separate [MCP bridge](telegram-mcp.md) already supports observing and testing target bots. Module boundaries allow application features to be added as concrete scenarios emerge.
