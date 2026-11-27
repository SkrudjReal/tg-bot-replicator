# Telegram MCP coverage

The Go server exposes 28 tools: named workflows for one private dialog and universal raw access to the pinned Telegram API schema. The original Python registry contains 49 specialized/service tools and 355 published Kurigram Client methods. Name collisions are resolved by adding `kurigram_` to the direct method. This comparison is based on `core/mcp/tools/{core,entities,media,raw,client,web}.py`, `core/telegram/client_api.py` and the installed `pyrogram.Client` class.

| Source area | Go tools | Coverage |
| --- | --- | --- |
| Account and target | `get_me`, `list_sessions`, `resolve_username`, `get_chat` | One user per process and one operator-selected bot. IDs, active usernames, bot information and advertised commands |
| History and context | `get_history`, `get_messages`, `search_messages`, `get_message_context` | Selected-dialog history, text search, ID pagination and message ownership checks. Chat context is assembled from history |
| Messages | `send_message`, `reply_message`, `edit_message`, `delete_messages`, `mark_as_read` | Text, replies, editing/deleting your outgoing messages and marking history read. Advanced Kurigram options such as HTML and scheduling are absent |
| Transfer and reactions | `forward_messages`, `copy_message`, `send_reaction` | Forwarding/copying within the same dialog. Standard reactions, custom emoji using a string document ID and reaction removal |
| Media | `get_media_info`, `download_media`, `send_file` | Inspection, limited photo/document download and upload as a document or photo. Separate `upload_file`, voice, stickers and profile/chat photos are not ported |
| Keyboards | `get_keyboard`, `click_button` | Types, labels and positions. Clicking verified callbacks or text reply buttons. Native Telegram UI flows need a separate client |
| Inline | `get_inline_bot_results`, `send_inline_bot_result` | Querying and selecting a previously returned result from the selected bot |
| Observation | `get_updates`, `wait_for_reply` | Cursor-based journal of new and edited incoming messages. No persistent archive, deletion snapshots or Redis/MySQL indexing |
| Telegram TL | `raw_search`, `raw_describe`, `raw_call` | All 869 methods in gotd v0.166.1 API layer 233, including nested constructors, flags, vectors and generic wrappers. Explicit parameters; optional $target references |
| Dynamic Kurigram registry | `tools/list` and TL discovery | No general Go dispatcher for `client_search`, `client_describe`, `client_call` or automatically published Python calls |
| Other dialogs and account management | `raw_call` | Corresponding Telegram API methods for dialogs, contacts, groups, channels, moderation, forums, profiles, Stars, gifts, stories and business features are available through raw calls. Python high-level convenience wrappers are not reproduced. Telegram account permissions still apply |
| Services surrounding Telegram | — | The Go `tg-agent` launcher supplies native Codex/AGY processes with isolated histories and MCP configuration; it does not port the Python application's Telegram AI-chat UI or session manager. Web search, image persistence, MySQL/Redis, TUI and archives remain Python application features |

## raw_call scope

All methods declared in the embedded API schema are callable. Constructors can be described and supplied as nested values. Required parameters are explicit; longs use decimal strings, bytes use base64 and objects use `_` constructor names. Flags are derived from field presence, including optional zero values. Generic query wrappers and vector/boolean results are supported. See the [raw API guide](raw-api.md) for examples, limits and regeneration.

Named tools remain target-bound. Raw calls can read or mutate account-wide state and other dialogs using explicit parameters; they are not restricted to the configured bot. The old seven-method implicit target/default contract has been replaced. A compatible field can explicitly refer to the configured bot with `{"_":"$target"}`. The existing MCP bearer authorizes the full raw surface. This covers the pinned Telegram API layer, not every higher-level Kurigram workflow or the separate MTProto transport schema.

When migrating a scenario, use this matrix and the current server's `tools/list`. A matching Python API name does not imply support for optional arguments, multiple accounts or other recipients.
