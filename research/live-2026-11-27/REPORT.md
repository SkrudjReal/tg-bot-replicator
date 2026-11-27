# Real Telegram: Bot API and MTProto with Go, Rust and Python

Date: November 27, 2026, Europe/Warsaw.

## Results

All variants received real Telegram updates and replied to the test user in a private chat using the same bot, the test bot. MTProto worked in all three languages. This small sample showed no consistent protocol or language advantage in full response time: series medians ranged from 143 to 179 ms.

This tests network latency in one dialog, not maximum throughput. The thousands of local requests per second from the preceding study cannot be extrapolated to real Telegram.

## Full user response time

Measured from the start of a test send by the user MTProto client until the reply reached that same client's handler. One initial update, followed by a series of five. Values are milliseconds.

| Protocol | Language / library | Initial update | Median of next 5 | Range of those 5 |
| --- | --- | ---: | ---: | ---: |
| Bot API | Go / go-telegram-bot | 134.4 | 179.2 | 132.0–230.8 |
| Bot API | Rust / teloxide | 136.6 | 158.1 | 137.9–211.3 |
| Bot API | Python / aiogram | 161.4 | 145.5 | 135.6–204.4 |
| MTProto | Go / gotd | 192.3 | 171.2 | 130.9–285.2 |
| MTProto | Rust / grammers | 179.3 | 142.6 | 131.6–157.0 |
| MTProto | Python / Kurigram | 135.4 | 156.0 | 135.2–195.9 |

Rust/MTProto has the lowest median here, with Python/aiogram close behind. Five measurements with sequential implementation runs are insufficient to declare one implementation faster: network variance is substantial, and Go/MTProto was rerun later after a harness fix. Run order was not randomized.

The initial update excludes process startup, authorization and TLS/MTProto connection setup: measurement begins after readiness and an additional one-second wait.

## Latency breakdown

Medians across five messages, in milliseconds.

| Protocol | Language | User send starts → bot handler | Bot send request → RPC/HTTP response |
| --- | --- | ---: | ---: |
| Bot API | Go | 67.3 | 88.1 |
| Bot API | Rust | 55.8 | 54.9 |
| Bot API | Python | 52.9 | 54.2 |
| MTProto | Go | 48.3 | 64.5 |
| MTProto | Rust | 52.9 | 46.1 |
| MTProto | Python | 49.7 | 71.5 |

The second timing column measures acknowledgement of sendMessage/messages.sendMessage, not delivery to the user. Full response time is measured independently. A message can reach the user client before the bot receives its HTTP/RPC acknowledgement; do not mechanically add these metrics. Medians are not additive either.

## Go MTProto harness fix

In the initial harness, gotd updates.Manager received incoming updates, but outgoing messages.sendMessage results did not pass through the update hook. The returned UpdateShortSentMessage advanced server pts without informing the local manager. The next incoming message looked like a gap; delivery latency rose from about 48 to 582 ms, with median full response time reaching 662 ms.

This was an error in our diagnostic integration, not evidence that Go or MTProto is slow. The standard `telegram/updates/hook.UpdateHook(manager.Handle)` was added to `telegram.Options.Middlewares`. The rerun removed the added delay: update delivery was 48.3 ms and full response time 171.2 ms. gotd source confirms the hook's purpose and UpdateShortSentMessage handling:

- [UpdateHook](https://github.com/gotd/td/blob/v0.166.1/telegram/updates/hook/hook.go).
- [Short update conversion](https://github.com/gotd/td/blob/v0.166.1/telegram/updates/conv_shorts.go).

The faulty series is stored separately in results.json under diagnostic_go_mt_without_hook and excluded from the final comparison. Only Go/MTProto was rerun, adding another 1+5 messages. In total, 42 replies were confirmed; the final comparison uses 36.

## Methodology

- One WSL/Linux host, real Telegram servers, one bot and one private dialog. No database.
- A single Kurigram user client, authorized as the test user, generated messages and observed replies. Its client/network were the same for every variant.
- Each test sent text with a unique marker. The bot echoed the text. The user observer matched replies by marker; raw results retain timings and test message IDs.
- One initial request, then five sequential requests, with a 1.2-second pause between a completed reply and the next request. No concurrent load or bulk messaging.
- Recorded timestamps include user send start, user send acknowledgement, bot handler start, bot send start/end and observer receipt.
- Full RTT used the observer's monotonic clock. Cross-process delivery used the host's shared system clock; it is not pure server-to-client delivery time because it includes user sending, networking and deserialization.
- Each variant waited for readiness, then one additional second for receiving to be ready.
- Bot API used HTTPS getUpdates long polling + sendMessage. Go issued getUpdates explicitly through net/http, decoded models.Update and called ProcessUpdate; this go-telegram/bot version does not export getUpdates. Rust used teloxide get_updates/send_message; Python used aiogram get_updates/feed_update/send_message.
- MTProto used real bot authorization with a bot token and api_id/api_hash, a persistent connection and messages.sendMessage. These are separate libraries, not alternative modes of aiogram/teloxide/go-telegram-bot.
- Go/MTProto: gotd/td v0.166.1, Go 1.25.0. Go/Bot API: checkout b5a27ea494f478299f0535409df1434246099514, Go 1.22.2.
- Rust/Bot API: teloxide 0.17.0. Rust/MTProto: grammers-client 0.8.1, grammers-mtsender 0.8.1, grammers-session 0.8.0. Release builds, Rust 1.100.0, Tokio current-thread.
- Python 3.13.8: aiogram 3.26.0 for Bot API; Kurigram 2.2.26 and TgCrypto 1.2.5 for MTProto. The Kurigram harness and observer used a separate temporary venv; application environments were unchanged.

## Authorization and restoration

The user authorized test messages to the test user and use of existing credentials. The specified .env does not exist in ub_pyrogram; api_id/api_hash were read from data/settings/api_config.ini. The ub_pyrogram session was revoked: AUTH_KEY_UNREGISTERED. No new login, code request or modification of that session was performed.

An inactive existing pyrogram-mcp session was used after get_me confirmed the test user. Authorization was imported into process memory by reading the sessions SQLite database in read-only mode; the original session was unchanged and not simultaneously opened by another client. An unsuccessful initial temporary copy of the old session was removed. Bot sessions used temporary memory.

Geminka, using the same token, was temporarily stopped to avoid long-polling conflicts. Restoration ran in finally after both the main test and the Go rerun. Verified `ActiveState=active`, `SubState=running`, `NRestarts=0`, `ExecMainStatus=0`; logs confirmed polling resumed for the test bot. Other services and configuration were unchanged.

The Bot API queue was confirmed empty before testing. Cleanup after MTProto acknowledged only our uniquely marked test updates; the script must leave unrelated updates unacknowledged and abort. The final six MTProto triggers were acknowledged before restoring Geminka to avoid AI processing of them. Test messages were not deleted from the dialog.

Tokens, API hashes and Telegram sessions are excluded from these artifacts. Geminka application source was unchanged.

## Practical conclusion

MTProto works for bots in all three languages and suits the planned bridge. This test did not show automatic response acceleration: networking and client state materially affect the result. Update-state synchronization needs particular attention, as the corrected gotd pts scenario demonstrates.

The earlier microbenchmark showed Go/Rust CPU and memory headroom; the live test showed that Python can respond in comparable time in one dialog. Language choice and protocol choice should be evaluated separately.

Throughput, media upload, long-term stability, reconnection, disconnect/gap handling, FLOOD_WAIT/429 and live MTProto implementation memory were not measured here. Earlier minimal Bot API memory values do not automatically apply to different MTProto libraries.

## Artifacts

- results.json: 36 final measurements and 6 Go diagnostic measurements before the fix.
- summary.json: initial request, series medians and ranges.
- run_live.py: real-test controller; sends messages and temporarily stops Geminka when executed.
- python_backend.py, go-api/, go-mt/, rust-api/, rust-mt/: diagnostic implementations, not future product code.

Scripts retain temporary paths under /tmp/tg-live-2026-11-27 and the preceding study. Configure them and build binaries before reproduction. MTProto requires available credentials and an authorized user client; secrets are absent from the repository. This is not a fully standalone public benchmark package.

## Published research artifacts

This repository includes the report and aggregate summary when available. Raw captures, server snapshots, diagnostic scripts, temporary environments and local logs remain outside Git. Paths and commands above describe the historical experiment; those local artifacts are not a standalone runnable benchmark distribution. Test account identities are anonymized.
