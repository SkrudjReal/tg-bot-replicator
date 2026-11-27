# Go MCP verification — 2026-11-27

The built `cmd/mcp` was checked through a real Streamable HTTP JSON-RPC client and a user MTProto session. The target was our own test bot, `@ExampleBot`. No third-party bots were used in this run.

| Check | Result |
| --- | --- |
| MCP initialize, initialized, tools/list | Passed; 28 tools |
| Request without bearer | HTTP 401 |
| Foreign Origin and Host | HTTP 403 |
| get_me and resolve_username | User session and target bot identity confirmed |
| get_history, get_messages, get_chat, raw_describe, raw_call messages.getHistory | Real Telegram responses |
| Cursor → /start → wait_for_reply | Expected reply received; about 200 ms for the full cycle in the final run |
| /help addressed to the bot username | Actual command list received |
| send_file → get_media_info → download_media | Synthetic document; original and downloaded SHA-256 matched |
| edit_message → get_messages | Updated caption confirmed by reading it back |
| delete_messages | Only the outgoing synthetic message from this run was deleted |
| Unknown message, forbidden raw method, missing button | Correct MCP isError results |

Offline tests cover MCP transport, exact string int64 IDs, target-dialog ownership, rejection of raw peer overrides, callback requests with correct peer/ID/data, replies arriving before a wait starts, edits of the same message, cancellation, journal overflow, cursor invalidation after connection gaps and rejection of session.json access through staged filenames or symlinks.

Executed `go test -count=1 ./...`, `go test -race -count=1 -p 1 ./...`, `go vet ./...`, `go mod verify` and builds of both CLIs. Additional callback and connection-gap cursor tests also passed with the race detector. A configured-secret scan found no tokens or API hashes in application sources, documentation or AGENTS.md.

The current bot has no callback keyboard or inline flow, so live delivery for those features was not confirmed. Photos, reactions and Telegram reconnection were not separately tested live. This is functional verification, not a comparative latency or memory benchmark. The advertised BotFather menu contains historical commands that differ from the actual /start and /help implementation.

The temporary MCP process was stopped after verification without logging out the user session. Copies of one auth key must not run concurrently. The persistent bot service remained running: readiness 200 and restart count unchanged. Credentials and session files are stored outside the repository.

## Universal raw dispatcher — 2026-11-28

The initial checks above describe the former seven-method raw interface. It has been replaced by the [universal API dispatcher](raw-api.md); old implicit raw parameters are no longer the current contract.

- Offline schema coverage: all 869 methods and 1749 generated constructors at layer 233 were instantiated with required and optional sample fields, encoded and decoded with gotd, and serialized without losing long values. No account writes were executed by these tests.
- Regression cases cover signed int64 boundaries, optional zero and empty-vector flags, shared flag groups, incompatible constructors, unknown fields, nested duplicate keys, generic query results, boolean/vector results and bounded inputs.
- Through the real Streamable HTTP MCP interface, `users.getUsers` returned the current user as a vector, including string IDs; the same query worked inside `invokeWithoutUpdates`.
- Explicit `$target` reads worked with `users.getFullUser` and `messages.getHistory`.
- A raw `messages.sendMessage` sent `/start` to our own test bot. `wait_for_reply` received the expected response; the measured send/wait cycle was approximately 128 ms. This is a single functional probe, not a latency benchmark.
- Invalid nested constructors returned MCP `isError`. `tools/list` advertised raw calls as potentially destructive and not read-only. Discovery confirmed account, payment and story methods are callable; those account mutations were not executed live.
- The full suite, race detector, vet and dependency verification passed. After additional codec edge cases, affected packages were checked again.

The temporary MCP service was stopped without logging out the session. The bot service remained active with readiness 200 and NRestarts=0. Universal schema coverage is not evidence that every method succeeds against Telegram for this account; permissions, prerequisites, transport limits and the pinned API layer still apply.

## Isolated AI client launchers — 2026-11-28

The Go `cmd/agent` launcher was built as `bin/tg-agent`. Both provider profiles were prepared under the private per-workspace `~/.local/share/tg-bot-replicator/agents/` root. No credentials were copied and no normal-profile client configuration was edited.

- Installed Codex CLI 0.165.0 reported an existing ChatGPT login through the isolated auth symlink. Its `mcp get tg-replicator` reported Streamable HTTP with an environment-supplied bearer.
- Installed native AGY listed models using the existing OAuth token symlink with only the child HOME/XDG paths redirected. AGY_HOME was not used as an isolation mechanism.
- A real Codex request and a real AGY request each called the MCP `get_me` tool and returned the requested `PROFILE_OK` response. Neither probe sent Telegram messages or modified project files.
- The returned Codex thread ID existed in the isolated sessions tree and isolated `state_5.sqlite`, and was absent from the owner's normal sessions tree and thread database.
- The returned AGY conversation ID existed under the isolated conversations directory and was absent from the owner's normal conversations directory.
- Both auth files remained symlinks after native requests. SHA-256 checks confirmed the owner's Codex and AGY MCP configuration files were unchanged.
- Synthetic tests verified actual child-process writes remain in the selected profile, repeated launches reuse that profile, different workspaces separate histories, Telegram credentials and inherited thread IDs are removed, generated bearer configuration is private, and unexpected auth/config links or global profile roots are rejected. The package passed with the race detector; the full suite and vet also passed.

These checks establish local native-profile separation for the installed versions. They do not establish filesystem sandboxing or separate provider accounts. Model-side service history and explicitly selected remote-agent functionality are outside this local-history check. Native CLI arguments and protocols remain available through the launcher; the Python application's AI-chat orchestration/session manager was not recreated.

The temporary Telegram MCP used for these probes was stopped afterward. The persistent bot runtime remained running.
