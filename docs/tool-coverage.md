# MCP tool coverage

The current server's `tools/list` is authoritative. Tool definitions live in
`internal/agentmcp/server.go`; the embedded TL schema defines raw API coverage.
No other application's command registry or bot layout defines this server.

| Area | Tools / behavior |
| --- | --- |
| Identity and dialogs | `get_me`, `resolve_username`, `get_chat`, `list_sessions`, `watch_chat`, `list_watches`, `unwatch_chat` |
| Observation | `read_events`, `chat_snapshot`, cursor-based reply waits; persistent new/edit/delete events |
| Recovery/context | `get_history`, `get_message_context`, `search_messages`; deliberate recovery rather than per-action polling |
| Investigation | Start/wait/resume/status/stop tools, read-only `luna_preview`; Luna-only source decisions and strict source-path replica replay |
| Messages | Send/reply, edit/delete own outgoing messages, selected-dialog copying/forwarding and read state |
| Keyboards/inline | Inspect current controls, click actual callback/reply buttons, query/select observed inline results |
| Media | Automatic private capture; `get_media_queue`, `download_queued_media`, exceptional `download_media`, inspection and staged upload |
| Reactions | Standard/custom-emoji reactions with exact decimal-string document IDs |
| Raw TL | `raw_search`, `raw_describe`, `raw_call`; explicit methods/constructors from the pinned schema |
| AI clients | Isolated native Codex/AGY profiles and MCP registration, independent of provider identity |

Named workflows are bound to a selected watched bot. Universal raw calls accept
explicit account-wide parameters, including writes; the MCP bearer grants that
surface. Telegram account permissions, transport limits and prerequisites still
apply. A callable method is not proof the current account can execute it.

Native UI, external sites, hidden bot state, successful payment/fulfillment and
unobserved commands require separate evidence and authorization. See
[exploration](exploration.md), [media collection](media-collection.md) and
[raw API encoding](raw-api.md).
