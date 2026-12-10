# Testing and investigating bots through MCP

The agent sees Telegram through a test user account. Two separate processes use the same protocol with different accounts: `bin/bot` serves your bot, while `bin/tg-mcp` maintains a user MTProto session and exposes named tools for selected private bot dialogs plus explicit raw API calls. Use the same tools to examine the source bot and verify its reproduction.

## Native agent tool calls only

Keyboard inspection preserves optional `style` for both inline and reply buttons: `bg_primary`, `bg_danger`, `bg_success`, and optional `icon` as an exact decimal string. Reproductions must preserve style presence and these fields through rendering; copying button text and callback data alone loses custom emoji and background colors. Read the sent keyboard back from Telegram to verify the result.

Start or reuse the MCP server and connect it to the agent's native MCP client. The agent invokes tools directly, selects the navigator and resolves handoffs. Optional [Luna navigation](luna-navigation.md) selects closed options inside the Go executor. Do not implement Python scripts, shell/curl loops, custom HTTP/JSON-RPC clients or crawlers to drive MCP in its place. If tools are unavailable, repair the connection or use the isolated [AI launcher](agent-profiles.md); report unresolved connection/permission failures instead of substituting a scripted client or bypassing approvals. Timing helpers may observe native tool events and summarize results, but must not call MCP or navigate Telegram. Historical scripted probes and server tests are not evidence of agent-driven bot reproduction.

## Initial setup

For native Codex/AGY registration and a persistent server, use [`install.sh`](install.md), then restart the client and verify its native tools. The manual steps below describe the underlying setup.

Build the server from the repository root on Linux or WSL:

```sh
go build -o bin/tg-mcp ./cmd/mcp
```

| Variable | Value |
| --- | --- |
| `TG_API_ID`, `TG_API_HASH` | Telegram API application credentials, required for both `login` and `serve` |
| `MCP_STATE_DIR` | Directory for one test user; defaults to `.mcp-state`. Use a separate private directory with mode 0700 |
| `MCP_TARGET` | Username of one target bot, such as `@ExampleBot`. Once resolved, operations are bound to its numeric ID |
| `MCP_TOKEN` | Random HTTP bearer secret of at least 32 characters. Store it in a secret manager accessible to the server and local MCP client |
| `MCP_ADDR` | Numeric loopback address and port; defaults to `127.0.0.1:18769` |
| `MCP_LUNA_KEY_FILE` | Optional private regular file containing only the OpenAI API key; enables Luna navigation and read-only previews |

1. Supply application credentials through the environment. Run `./bin/tg-mcp login` in a terminal. Enter your phone number, code and 2FA password when requested; input is hidden. The command verifies user authorization and exits. An independently authorized native gotd session at `MCP_STATE_DIR/session.json`, mode 0600, also works. Kurigram SQLite sessions require a separate migration or a new CLI login.
2. Set `MCP_TARGET` and `MCP_TOKEN`, then run `./bin/tg-mcp serve`. If a process is already running, check `/readyz` and its identity instead of starting a second writer. The state directory stays locked for the process lifetime. Concurrent clients using copies of the same auth key also violate session isolation.
3. Check `curl -i http://127.0.0.1:18769/healthz` and `curl -i http://127.0.0.1:18769/readyz`. Expect 200 when ready. Readiness returns 503 during connection setup or reconnection. Invalid configuration, authorization or target resolution causes a nonzero exit.
4. Connect the agent as a **Streamable HTTP** client to `http://127.0.0.1:18769/mcp`. Send `Authorization: Bearer <MCP_TOKEN>` with every request. For project-owned Codex/AGY processes, use the [isolated Go launcher](agent-profiles.md), which generates a private MCP entry and preserves the owner's normal chat history. The following manual registration is for a separately selected client profile only; its process must have access to the same environment variable.

```sh
codex mcp add tg-replicator --url http://127.0.0.1:18769/mcp --bearer-token-env-var MCP_TOKEN
```

The MCP client performs `initialize`, `notifications/initialized`, then `tools/list`. Call `get_me {}` and `resolve_username {}` and compare the test user and target bot IDs with the task. `active_usernames` supports accounts with multiple usernames. To change targets, stop only the MCP process, change `MCP_TARGET`, restart it and verify identity again. Parallel instances need separate ports and independently authorized user sessions.

## Walking through a scenario

Use the [event-driven executor and agent handoff workflow](exploration.md) for automatic exploration. The built-in Go executor is authorized to traverse ordinary buttons and advertised commands; external scripted MCP clients remain prohibited. The following tools also support manual investigation while the executor is stopped.

| Step | MCP action | Evidence to record |
| --- | --- | --- |
| Initial state | `watch_chat`, `get_chat`, `chat_snapshot` | Description, language, accessible dialog, initial messages, visible media and keyboards. Advertised command menus may be stale |
| Before an action | `read_events` | Save the continuation `cursor` before sending or clicking |
| Action | `send_message`, `reply_message`, `click_button`, `send_file` or an inline flow | Command argument, button label and type, zero-based row and column, input fixture |
| Observation | `read_events {"cursor":N,"timeout_seconds":15}` | A new message or an edit to an existing message. One transition may emit several events |
| Confirmation | `chat_snapshot`, journal events, `get_keyboard` | Final text, entities, buttons, media, error or absence of a visible response |
| Next transition | Select an unexplored button or command from the current state | Graph edge, availability conditions, return path and re-entry |

A fast reply may arrive before `send_message` completes. For callbacks, use the original cursor without `after_message_id`: the bot may edit the text and keyboard of the same message. Callback toasts and alerts are returned directly by `click_button`. If new messages need a lower ID bound, also set `after_message_id`. After a timeout, read events and history before retrying. Every repeated write call is a separate action.

The handler writes private JSONL journals for selected bot dialogs. `read_events` batches new/edit/delete events; its returned cursor continues the next read. The in-memory ring retains 128 records and older records can be replayed from disk. Connection loss and restart explicitly invalidate the snapshot and old cursors. Use `get_history` only for deliberate gap recovery. Deletions are attributed only to previously observed message IDs; unrelated dialogs are excluded. See [delivery and limits](exploration.md).

To send a user file, stage a test sample in `MCP_STATE_DIR/uploads` with directory mode 0700. Pass only its filename to `send_file`, optionally `as_photo:true` for JPEG/PNG or a caption in `text`. The size limit is 16 MiB. `download_media` saves an accessible regular document or photo under a random filename in `MCP_STATE_DIR/media`. Telegram's original filename remains metadata. For protected or disappearing media, record its type and platform restriction.

For bot discovery, media references are collected automatically from incoming
updates and deliberately fetched history pages. Use `get_media_queue` for
status and `download_queued_media` once traversal is finished/idle. Files are
deduplicated and downloaded from captured MTProto locations even after message
edits/deletions; no per-image model handoff is needed. Export files with
`media-manifest.json`, never private `media-queue.json`. See
[deferred media collection](media-collection.md) for limits and error handling.

For inline flows, call `get_inline_bot_results` with a query and continue with `next_offset` when needed. Pass the returned string `query_id` and `result_id` to `send_inline_bot_result`. For WebView, URL, payment, contact and location buttons, `get_keyboard` records the button type. `click_button` supports callbacks without a password and ordinary text reply buttons. Mini App UI flows require a separate agreed walkthrough in a Telegram client.

Start with a named tool. For a specific low-level question, use `raw_search`, then `raw_describe` and `raw_call`. Descriptions include the TL layer, constructor ID, field types and call availability. On `FLOOD_WAIT`, respect `retry_after_seconds`; application code does not automatically repeat writes. The universal dispatcher covers all methods of the pinned API schema; raw parameters are explicit and can address other dialogs or mutate account state. Named tools remain target-bound. Read the [raw API guide](raw-api.md) and [tool matrix](tool-coverage.md) before using it.

## Fixtures, implementation and comparison

- Maintain a transition table: state before the action, input, observed effects, state afterward, prerequisites and evidence. Distinguish advertised BotFather commands, actual responses and untested hypotheses. A historical menu may describe a previous implementation.
- Cover confirmed commands and keyboard branches, return, cancellation, re-entry, unknown commands, invalid input and accessible errors. Include external side effects only within the agreed scope. Record the observation duration when no response occurs. Untested roles, locales and paid states remain explicit gaps.
- Save only sanitized expectations and test samples in the project. Normalize changing timestamps, message IDs and random values. Preserve meaningful differences in text, entities, button row order, action types and edits. Exclude original private-dialog logs, API hashes, bot tokens, bearer secrets, sessions/AuthKeys, one-time callback data, Mini App initData and WebView URLs containing authorization parameters.
- Implement observed transitions in a module of your own bot. Replay sanitized examples offline first. Then point the same MCP client at your test bot, verify `get_me` and repeat the same actions through MCP. Compare transitions, response types and message edits against fixtures.
- Define completion as a list of agreed scenarios. For every transition, record the replay outcome, evidence or the reason verification was unavailable. The observable interface can specify behavior. Source code, internal databases and hidden rules require separate sources.
