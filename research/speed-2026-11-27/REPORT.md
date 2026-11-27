# Telegram bot performance: Go, Rust and aiogram

Date: November 27, 2026, Europe/Warsaw.

## Conclusion

Go and Rust were substantially faster than aiogram at local update processing in this harness. Rust/teloxide led in concurrent sending and the full update → reply path. Go was slightly faster in a simple route without sending. With an added 20 ms API delay, the difference in a single user's response dropped to roughly 1 ms.

This compares specific libraries and configurations, not languages universally. External Telegram, real tokens and the production server were not used.

## Throughput without artificial API delay

Medians of five runs. The HTTP server runs on localhost; send/e2e include real TCP requests and response decoding.

| Operation | Go, ops/s | Rust, ops/s | aiogram, ops/s |
| --- | ---: | ---: | ---: |
| JSON → Update object | 155 602 | 213 545 | 39 506 |
| JSON → route → handler, without sending | 162 487 | 128 501 | 8 240 |
| sendMessage, sequential | 4 621 | 5 012 | 1 789 |
| sendMessage, 16 concurrent tasks | 13 532 | 29 394 | 2 719 |
| JSON → handler → sendMessage, sequential | 4 681 | 4 963 | 1 157 |
| JSON → handler → sendMessage, 16 tasks | 11 115 | 21 851 | 1 391 |

Go's small decode/dispatch inversion does not mean routing speeds up JSON decoding: these are separate short measurements after different warmups. Subtracting them does not yield precise router overhead.

In the full concurrent scenario, Rust was about 2× faster than Go and 15.7× faster than aiogram; Go was about 8× faster than aiogram. This applies to the local scenario, not real Telegram broadcasting.

## Single-operation latency without artificial API delay

Each cell is the median p50 / median p95 across five runs, in milliseconds. Sequential scenario, concurrency=1.

| Operation | Go, ms | Rust, ms | aiogram, ms |
| --- | ---: | ---: | ---: |
| JSON → handler | 0.0046 / 0.0098 | 0.0065 / 0.0102 | 0.1036 / 0.2055 |
| sendMessage | 0.2125 / 0.2845 | 0.1963 / 0.2470 | 0.4910 / 0.9620 |
| JSON → handler → reply | 0.2047 / 0.3019 | 0.1873 / 0.2696 | 0.7878 / 1.4049 |

These are within-run operation quantiles aggregated by taking medians across runs, not a pooled p95. Throughput uses the entire stage duration and is therefore not the reciprocal of p50.

## With a 20 ms API delay

The mock waits 20 ms before responding to each request. This models server/network waiting, not measured Telegram RTT. Medians of three runs.

| Metric | Go | Rust | aiogram |
| --- | ---: | ---: | ---: |
| sendMessage, p50, one task | 20.72 ms | 20.66 ms | 21.36 ms |
| Update → reply, p50, one task | 20.78 ms | 20.71 ms | 21.73 ms |
| Update → reply, p95, one task | 21.13 ms | 21.17 ms | 22.33 ms |
| Update → reply, 16 tasks | 752/s | 755/s | 694/s |

At this delay, Go and Rust were practically equal. Aiogram's full-response latency was about 0.9–1.0 ms higher and concurrent throughput about 8% lower. Network latency and database work may affect responses more than library differences; no database was used in this test.

## Memory after the scenarios

Median RSS after load and completion of stages without artificial delay: Go 13.1 MiB, Rust 6.8 MiB, aiogram 112.9 MiB. This is a post-load snapshot, not a measured peak. Long-term accumulation was not tested.

## Harness design

- WSL2 Linux 6.18.33.2, AMD Ryzen 5 5500H.
- Each client was pinned to logical CPU 0; the mock server to CPU 1. GOMAXPROCS=1, Rust Tokio current-thread, Python one event loop. Multiple clients were not run simultaneously.
- Go 1.22.2, [go-telegram/bot](https://github.com/go-telegram/bot/tree/b5a27ea494f478299f0535409df1434246099514), standard go build without race instrumentation.
- Rust 1.100.0, [teloxide 0.17.0](https://github.com/teloxide/teloxide/tree/v0.17.0), release build, rustls, no database features; exact dependencies in Cargo.lock.
- Python 3.13.8, [aiogram](https://github.com/aiogram/aiogram) 3.26.0, aiohttp 3.13.3, Pydantic 2.12.5. PYTHONHASHSEED=0.
- The same Update from update.json: a private /ping message with user/chat/entity fields.
- One route checking /ping text. Go: WithMessageTextHandler + WithNotAsyncHandlers; Rust: Update::filter_message + dptree filter/endpoint; aiogram: Dispatcher.feed_update + async Filter + standard middleware/FSM.
- Rust directly dispatched the handler tree; Go used direct ProcessUpdate. The full teloxide Dispatcher queue and polling queues were excluded. Aiogram feed_update used its standard dispatcher pipeline. These library-specific paths provide different middleware/guarantees, so the difference cannot be attributed entirely to language.
- Initial aiogram diagnostics used MagicFilter F.text. The final comparison replaced it with an async Filter performing the same check to avoid executor overhead for a synchronous filter. Final sources are retained.
- Sending used real sendMessage calls through each library's HTTP client, persistent connections and localhost:55440, without TLS or proxies in the Go transport.
- Concurrent requests were bounded by task count: 1 or 16. Go explicitly configured 16 idle connections per host.
- Fixed chat_id=1 and text=benchmark reply; the mock validated both fields. Clients validated the returned Message. A counter checked route invocation counts.
- Clients used different native HTTP request formats: Go multipart, Rust JSON, aiogram form data. Serialization and server parsing costs are included; this is not an isolated HTTP transport benchmark.
- Each stage had 50 warmup operations. Without delay: 10 000 decode/dispatch operations, 500 sequential send/e2e operations or 2000 with concurrency=16. With delay: 100 or 320 respectively.
- Five repeats without delay and three with delay. Library order rotated cyclically. Mock request counts and absence of invalid payloads were verified for every run.
- Only an obvious fake token was used during warmup and measurement. No external messages were sent.

## Checks and limitations

All **24 final runs** completed. The mock accepted **87 360 requests**, including warmup; request counts matched expectations in every run, invalid=0. Every final client exited with code 0.

The initial Rust smoke test exposed a mock limitation: it accepted only the spelling sendMessage, while teloxide used different method-name capitalization. The mock was fixed to compare case-insensitively; that failed smoke run is excluded. The Rust build also warned about future incompatibility in proc-macro-error2 v2.0.1; compilation succeeded with the current compiler.

The harness does not measure Telegram → server → user delivery, real getUpdates/webhook endpoints, TLS, uploads/downloads, media, callbacks, editMessageText, 429/retries, complex conversations, roles or databases. This is a short synthetic single-handler test, not production capacity planning. Localhost results vary: for example, Rust send concurrency=16 ranged from 26.9–38.3 thousand/s and aiogram e2e concurrency=16 from 1.17–1.90 thousand/s. Medians are reported and all raw results retained, rather than selecting the best run.

Local mock speed is not Telegram's allowed broadcast rate. Telegram enforces its own limits and returns 429 when exceeded; see the [official FAQ](https://core.telegram.org/bots/faq#my-bot-is-hitting-limits-how-do-i-avoid-this).

## Practical choice

Go remains a reasonable primary candidate for many compact bots, with substantial update-processing headroom and low memory use. Rust/teloxide is attractive in this harness when concurrent sending and minimal memory take priority, at the cost of more complex development. Aiogram is fast enough for many ordinary bots; its main disadvantages here are CPU and baseline memory, rather than a large additional single-response delay while waiting for the API.

## Artifacts

- results.json: all runs, quantiles, RSS and mock checks.
- summary.json: throughput medians and ranges.
- metadata.json: environment and versions.
- aiogram_bench.py, go/main.go, rust/src/main.rs: clients.
- server/main.go: validating mock API.
- update.json: shared input update.
- run.py: execution and result validation.

Working directory: /tmp/tg-speed-2026-11-27. Scripts retain actual temporary paths and need adjustment when moved. Go go.mod uses a replace directive to a local checkout of the specified commit. The Rust binary was built using CARGO_TARGET_DIR from the preceding isolated study; run.py points to its actual location. The Rust compiler remains under the preceding study's isolated RUSTUP_HOME/CARGO_HOME; system profiles were unchanged. No tg-bot-replicator application code was implemented during this study.

## Published research artifacts

This repository includes the report and aggregate summary when available. Raw captures, server snapshots, diagnostic scripts, temporary environments and local logs remain outside Git. Paths and commands above describe the historical experiment; those local artifacts are not a standalone runnable benchmark distribution. Test account identities are anonymized.
