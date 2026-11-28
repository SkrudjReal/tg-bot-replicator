# Why MTProto and gotd?

This project combines a user-account MCP server with a Go Telegram bot template. Its purpose is to let AI agents investigate a source bot, reproduce its observable functionality and test that reproduction as a normal Telegram user.

## MTProto vs Bot API

| Aspect | Telegram Bot API | MTProto through gotd |
| --- | --- | --- |
| Identity | Bot account authenticated with a bot token | User account or bot account, depending on authorization |
| Transport | HTTP API; updates through long polling or webhooks | Persistent Telegram client connection with native updates and RPC calls |
| Role in this project | A possible alternative for implementing a bot, but cannot supply the normal user identity needed by the MCP | Both the bot runtime and the independent user-side observer/test client |
| Agent interaction | Calls act as the bot account | The MCP acts as a user who can send commands, inspect accessible history, interact with bot keyboards and observe responses/edits |
| Coverage | Methods offered by Bot API | Methods and constructors in the pinned Telegram API layer, subject to account permissions and prerequisites |
| Operational work | Simpler HTTP integration | API application credentials, private session storage, access hashes, update state, reconnection and RPC limits |

The decisive difference is **user-account access**, not a promise of lower latency. A reproduction agent needs to experience the source bot as its users do. The Go template then provides a modular implementation target using the same protocol with a separate bot identity.

The MCP does not retrieve private application code or databases. It helps agents build a behavioral specification from accessible interactions: commands, inputs, messages, keyboards, media, state transitions and errors. Full reproduction is a coverage goal for those scenarios. Unavailable roles, paid states and hidden rules remain explicit gaps until independently verified.

## gotd vs aiogram

| Aspect | gotd | aiogram |
| --- | --- | --- |
| Language/runtime | Go, compiled executable | Python, asynchronous framework |
| Telegram protocol | MTProto | Bot API |
| Account types | User and bot clients | Bot clients |
| API surface | Generated typed Telegram API requests and constructors | High-level asynchronous Bot API methods, routers and middleware |
| Fit here | Implements both the user MCP bridge and the bot template | Suitable for a Python bot implementation; a separate MTProto library would still be needed for the user bridge |

These are different libraries with different protocol scopes. Choosing gotd does not mean aiogram is unsuitable for ordinary bots. It gives this project one Go stack for the user-side agent tools and the bot runtime, with explicit update/session handling and deployable binaries.

## What the measurements establish

The repository retains reports and aggregate summaries from specific controlled probes:

- [Initialized Bot API clients](../research/languages-2026-11-27/REPORT.md): Go/go-telegram/bot used a median **6.88 MiB RSS**, while Python/aiogram used **110.37 MiB**. Neither was connected to Telegram. These are not gotd measurements.
- [Authorized idle MTProto clients](../research/mtproto-memory-2026-11-27/REPORT.md): Go/gotd used a median **15.65 MiB RSS**, Rust/grammers **5.38 MiB**, Python/Telethon **65.64 MiB** and Python/Kurigram **69.17 MiB**. These are three snapshots of each single initialized process, without application load; aiogram was not part of this MTProto test.
- [Local Bot API workload](../research/speed-2026-11-27/REPORT.md): Go and Rust had more processing headroom than aiogram under the selected mock workload. This measures library paths and local HTTP, not Telegram's permitted send rate.
- [Real Telegram replies](../research/live-2026-11-27/REPORT.md): series medians across Bot API/MTProto and Go/Rust/Python were approximately **143–179 ms**. The small sample did not establish a consistent protocol or language winner for end-to-end latency.

The compact gotd probe supports the implementation choice, but it is not a memory budget for the full bot, MCP, AI CLI, databases or a loaded deployment. Different rows above have different test conditions and must not be treated as a direct gotd-vs-aiogram benchmark. Network latency and application work can dominate real responses.

## How MCP supports reproduction

The server exposes named workflow tools for a selected bot and universal `raw_search`, `raw_describe` and `raw_call` access to the pinned API layer. Agents can discover an unfamiliar constructor or method without requiring a new hand-written tool wrapper. Raw calls support nested TL objects, optional flags, vectors, generic queries and exact long values.

Named tools stay bound to the selected bot. Raw calls accept explicit parameters and can act elsewhere on the user account, including writes permitted by Telegram. The bearer therefore grants the full raw surface. Test actions belong to the agreed task scope; a timeout must be reconciled against history before repeating a write.

Use the [reproduction methodology](telegram-mcp.md) to capture evidence and compare implementations, the [raw API guide](raw-api.md) for encoding, and [isolated AI profiles](agent-profiles.md) to keep project conversations out of the owner's normal Codex/AGY history.

## Primary references

- [Telegram Bot API](https://core.telegram.org/bots/api)
- [Telegram API user authorization](https://core.telegram.org/api/auth)
- [Telegram bot authorization over MTProto](https://core.telegram.org/api/bots)
- [gotd](https://github.com/gotd/td)
- [aiogram](https://github.com/aiogram/aiogram)
