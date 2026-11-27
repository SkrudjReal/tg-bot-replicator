# Testing and investigating bots through MCP

The agent sees Telegram through a test user account. Two separate processes use the same protocol with different accounts: `bin/bot` serves your bot, while `bin/tg-mcp` maintains a user MTProto session and exposes named tools for one selected private dialog plus explicit raw API calls. Use the same tools to examine the source bot and verify its reproduction.

## Initial setup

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

1. Supply application credentials through the environment. Run `./bin/tg-mcp login` in a terminal. Enter your phone number, code and 2FA password when requested; input is hidden. The command verifies user authorization and exits. An independently authorized native gotd session at `MCP_STATE_DIR/session.json`, mode 0600, also works. Kurigram SQLite sessions require a separate migration or a new CLI login.
2. Set `MCP_TARGET` and `MCP_TOKEN`, then run `./bin/tg-mcp serve`. If a process is already running, check `/readyz` and its identity instead of starting a second writer. The state directory stays locked for the process lifetime. Concurrent clients using copies of the same auth key also violate session isolation.
3. Check `curl -i http://127.0.0.1:18769/healthz` and `curl -i http://127.0.0.1:18769/readyz`. Expect 200 when ready. Readiness returns 503 during connection setup or reconnection. Invalid configuration, authorization or target resolution causes a nonzero exit.
4. Connect the agent as a **Streamable HTTP** client to `http://127.0.0.1:18769/mcp`. Send `Authorization: Bearer <MCP_TOKEN>` with every request. For project-owned Codex/AGY processes, use the [isolated Go launcher](agent-profiles.md), which generates a private MCP entry and preserves the owner's normal chat history. The following manual registration is for a separately selected client profile only; its process must have access to the same environment variable.

```sh
codex mcp add tg-replicator --url http://127.0.0.1:18769/mcp --bearer-token-env-var MCP_TOKEN
```

The MCP client performs `initialize`, `notifications/initialized`, then `tools/list`. Call `get_me {}` and `resolve_username {}` and compare the test user and target bot IDs with the task. `active_usernames` supports accounts with multiple usernames. To change targets, stop only the MCP process, change `MCP_TARGET`, restart it and verify identity again. Parallel instances need separate ports and independently authorized user sessions.

## Walking through a scenario

| Step | MCP action | Evidence to record |
| --- | --- | --- |
| Initial state | `get_chat`, `get_history`, `get_messages` | Description, language, accessible dialog, initial messages, visible media and keyboards. Advertised command menus may be stale |
| Before an action | `get_updates {}` | Save the `cursor` before sending or clicking |
| Action | `send_message`, `reply_message`, `click_button`, `send_file` or an inline flow | Command argument, button label and type, zero-based row and column, input fixture |
| Observation | `wait_for_reply {"cursor":N,"timeout_seconds":15}`, then `get_updates` with the next cursor | A new message or an edit to an existing message. One transition may emit several events |
| Confirmation | `get_messages {"message_ids":[ID]}`, `get_keyboard`, `get_media_info` | Final text, entities, buttons, media, error or absence of a visible response |
| Next transition | Select an unexplored button or command from the current state | Graph edge, availability conditions, return path and re-entry |

A fast reply may arrive before `send_message` completes. For callbacks, use the original cursor without `after_message_id`: the bot may edit the text and keyboard of the same message. Callback toasts and alerts are returned directly by `click_button`. If new messages need a lower ID bound, also set `after_message_id`. After a timeout, read events and history before retrying. Every repeated write call is a separate action.

The journal retains the latest 128 incoming new/edit events from the selected bot. `get_updates {}` captures a fresh cursor. `get_updates {"cursor":N,"limit":20}` returns a page of events and a continuation cursor. Cancellation ends a wait; expiration returns `timeout:true`. Ring overflow, connection loss or a Telegram gap notification invalidates old cursors. Take a new cursor after restart. Confirm state with `get_history` or `get_messages`. Deletion updates without a peer ID are not recorded.

To send a user file, stage a test sample in `MCP_STATE_DIR/uploads` with directory mode 0700. Pass only its filename to `send_file`, optionally `as_photo:true` for JPEG/PNG or a caption in `text`. The size limit is 16 MiB. `download_media` saves an accessible regular document or photo under a random filename in `MCP_STATE_DIR/media`. Telegram's original filename remains metadata. For protected or disappearing media, record its type and platform restriction.

For inline flows, call `get_inline_bot_results` with a query and continue with `next_offset` when needed. Pass the returned string `query_id` and `result_id` to `send_inline_bot_result`. For WebView, URL, payment, contact and location buttons, `get_keyboard` records the button type. `click_button` supports callbacks without a password and ordinary text reply buttons. Mini App UI flows require a separate agreed walkthrough in a Telegram client.

Start with a named tool. For a specific low-level question, use `raw_search`, then `raw_describe` and `raw_call`. Descriptions include the TL layer, constructor ID, field types and call availability. On `FLOOD_WAIT`, respect `retry_after_seconds`; application code does not automatically repeat writes. The universal dispatcher covers all methods of the pinned API schema; raw parameters are explicit and can address other dialogs or mutate account state. Named tools remain target-bound. Read the [raw API guide](raw-api.md) and [tool matrix](mcp-parity.md) before using it.

## Fixtures, implementation and comparison

- Maintain a transition table: state before the action, input, observed effects, state afterward, prerequisites and evidence. Distinguish advertised BotFather commands, actual responses and untested hypotheses. A historical menu may describe a previous implementation.
- Cover confirmed commands and keyboard branches, return, cancellation, re-entry, unknown commands, invalid input and accessible errors. Include external side effects only within the agreed scope. Record the observation duration when no response occurs. Untested roles, locales and paid states remain explicit gaps.
- Save only sanitized expectations and test samples in the project. Normalize changing timestamps, message IDs and random values. Preserve meaningful differences in text, entities, button row order, action types and edits. Exclude original private-dialog logs, API hashes, bot tokens, bearer secrets, sessions/AuthKeys, one-time callback data, Mini App initData and WebView URLs containing authorization parameters.
- Implement observed transitions in a module of your own bot. Replay sanitized examples offline first. Then point the same MCP client at your test bot, verify `get_me` and repeat the same actions through MCP. Compare transitions, response types and message edits against fixtures.
- Define completion as a list of agreed scenarios. For every transition, record the replay outcome, evidence or the reason verification was unavailable. The observable interface can specify behavior. Source code, internal databases and hidden rules require separate sources.
