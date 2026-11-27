# Lightweight Telegram bot foundations: Go, Rust and aiogram

Date: November 27, 2026, Europe/Warsaw.

## Results

| Foundation | Median RSS, MiB | Range across five runs, MiB |
| --- | ---: | ---: |
| Rust, teloxide 0.17.0 | 4.23 | 4.18–4.36 |
| Go, go-telegram/bot | 6.88 | 6.82–6.95 |
| Python, aiogram 3.26.0 | 110.37 | 110.35–110.53 |

This is the **memory of an initialized scaffold**, not a production bot. Each variant creates a client and registers a handler; Rust/Python also construct a dispatcher. Polling, real Telegram requests, HTTP/TLS handshakes, update processing, user state and databases were not started. Swap was 0 in every measurement. These results do not establish the same footprint after load or imply that Rust always uses less memory than Go.

## Candidate selection

### Go — primary candidate

[go-telegram/bot](https://github.com/go-telegram/bot) is a maintained Bot API framework without third-party Go dependencies. It offers handlers, middleware, long polling, webhooks, tests and official examples. Checked commit: `b5a27ea494f478299f0535409df1434246099514`.

For tg-bot-replicator, this offers a reasonable balance between a small process, simple binary deployment and development complexity. An application can separate Telegram handlers, business scenarios and repository/storage layers. Conversation state and database integration still require separate design or dependencies.

[eikoshelev/go-telegram-bot-example](https://github.com/eikoshelev/go-telegram-bot-example) provides an example of layered organization: bot, flow, service, repository, model and migrations. Its author notes that the Telegram library is outdated and recommends go-telegram/bot. Use it as an organizational reference rather than a current drop-in dependency. Its memory was not measured.

[go-telebot/template](https://github.com/go-telebot/template) was also inspected: bot/database/worker, SQL migrations and localization. The latest commit in the obtained checkout was dated 2024-07-16, and the template targets telebot v3. For a new project, the current go-telegram/bot is preferred; the 6.88 MiB measurement applies to that library, not this template.

### Rust — a strong alternative

[teloxide/teloxide](https://github.com/teloxide/teloxide) is a Bot API framework with declarative dptree routing, conversations and pluggable storage. An official [conversation example](https://github.com/teloxide/teloxide/blob/master/crates/teloxide/examples/dialogue.rs) is available. Version 0.17.0's Cargo.toml offers SQLite, PostgreSQL and Redis through optional features.

Measurement configuration: release build, `default-features = false`, `rustls` feature and Tokio current-thread. SQLite/PostgreSQL/Redis features were disabled. This is deliberately minimal, not a default build with every feature. Rust increases development and build complexity; low RSS alone does not justify switching.

### Python/aiogram — when retaining Python

Use [official aiogram](https://github.com/aiogram/aiogram) and its [minimal example](https://github.com/aiogram/aiogram/blob/dev-3.x/examples/echo_bot.py). Routers, services and storage can be separated without Raito, watchdog, a web admin UI or a monitoring stack.

Even this scaffold used 110.37 MiB locally with aiogram 3.26.0. Removing extra layers helps relative to the previously studied templates, but does not remove Python and imported-library baseline memory. Changing folder structure alone does not eliminate that cost.

## Methodology and reproduction

- WSL/Linux, one host, five separate sequential processes per variant.
- RSS from `/proc/self/smaps_rollup`; Python used `PYTHONHASHSEED=0` and `gc.collect()`.
- Go 1.22.2, binary built with `go build`, not `go run`. getMe was disabled using WithSkipGetMe; one `/start` handler.
- Rust 1.100.0, teloxide 0.17.0, Tokio 1.x (exact version in Cargo.lock), `cargo build --release`. One message endpoint, Tokio current-thread.
- CPython 3.13.8, aiogram 3.26.0, Dispatcher, Router and CommandStart handler.
- Every variant used an obvious fake token. No external Telegram requests or SSH operations were performed.
- The isolated Rust toolchain was installed only under temporary RUSTUP_HOME/CARGO_HOME directories, without modifying PATH or shell profiles.

Raw measurements for all five runs per variant: `results.json`. Diagnostic sources: `main.go`, `main.rs`, `aiogram-probe.py`; Rust configuration in Cargo.toml/Cargo.lock and Go configuration in go.mod. `measure.py` contains paths to the temporary environment and needs adjustment when moved. The saved go.mod uses a replace directive pointing to `../go-bot`; a checkout of the specified commit is required there.

Temporary directory: `/tmp/tg-lightweight-research.qo5t2b`. No tg-bot-replicator application code was implemented during this study; only research materials were added. All 15 final measurement processes completed successfully. An intermediate Go build declaring `go 1.23` failed because that toolchain was unavailable; the final result used installed Go 1.22.2, which is compatible with the library.

## Next check before a final choice

Compare the same application scenario: polling against a local mock Bot API, real update objects, identical replies and the same database. Measure RSS/PSS after warmup and under bounded concurrent load, accounting for child processes and database memory separately. This study identifies candidates for that test; it does not establish a production memory budget.

## Published research artifacts

This repository includes the report and aggregate summary when available. Raw captures, server snapshots, diagnostic scripts, temporary environments and local logs remain outside Git. Paths and commands above describe the historical experiment; those local artifacts are not a standalone runnable benchmark distribution. Test account identities are anonymized.
