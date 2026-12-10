# Event-driven bot exploration

The Go MCP server owns one user MTProto connection. The main agent selects private
bot dialogs, pacing and budgets. Source discovery requires bounded Luna Decisions
navigation. Only exact source-path replay for replica verification runs without
model decisions; it does not discover new branches. The former no-LLM source
crawler has been removed. Configure `MCP_LUNA_KEY_FILE` before source discovery;
a missing provider never falls back to another discovery mode.

## Agent workflow

1. Connect the native MCP integration. Check `get_me` and `resolve_username`.
2. Call `watch_chat {"username":"ExampleBot"}`. Keep the returned numeric `chat`,
   journal path and cursor. Up to 16 additional bot dialogs can be watched.
   The configured `MCP_TARGET` is also watched.
3. Pass `chat` on tools to select that dialog. Omission selects `MCP_TARGET`.
4. First explore the source itself (omit `chat`, or select the source ID).
   Then stop/wait for source discovery and select the replica in `chat` for
   verification. The replica replays only paths observed in the source graph;
   its own published commands and extra buttons never expand the plan. A replica
   run without a source graph is rejected. Roles and the source graph path are
   included in the report.

   Call `start_exploration {"chat":"ID","delay_seconds":8,"max_steps":200,
   "max_depth":12,"max_decisions":100}`. Luna is the source default; optional
   `navigation_mode` accepts only `"luna"`. Replica runs omit Luna-only arguments. The delay is mandatory and chosen by the main agent;
   it applies to commands, replay steps, replies and callbacks.
   Commands and `/start` are discovered automatically from the source bot.
   `source_chat` defaults to configured `MCP_TARGET`; `chat` selects the dialog
   receiving actions. There is no manual command enumeration. Hidden commands
   cannot be enumerated reliably.
5. Call `wait_exploration {"chat":"ID","timeout_seconds":55}`. While it waits,
   the Go worker uses Luna to choose among allowed current-screen controls
   for source discovery, or replays recorded paths for replica verification.
   If still running, wait again. The ordinary agent loop does not call `get_messages`
   (that MCP tool has been removed).
6. On `needs_agent`, inspect `pending_branches`, `graph_path` and `trace_path`.
   Only five pending branches are included in tool summaries; the full graph
   contains all pending, resolved, skipped and blocked branches.
7. Resolve a branch through native MCP, for example:

   ```json
   {
     "chat": "ID",
     "branch_id": 3,
     "actions": [{"kind":"input","text":"2"}]
   }
   ```

   Pass this object to `resume_exploration`. In source discovery, the reviewed
   input executes from the current verified screen and Luna navigation resumes.
   Replica verification replays its recorded root path before the reviewed input. Actions support
   `input`, `command`, `reply` and `callback`; callbacks carry `data_base64`
   and optionally the button label in `text`. Never approve replay of a payment
   or an ambiguous write without checking the trace and actual account state.
   Each resolution action receives a freshly observed dialog state.
8. Use `finish_branch:true` to acknowledge an actual terminal leaf after reviewing
   it; use `skip_branch:true` for an explicitly untested branch. Repeat
   wait/resolve until complete or until an external limitation is recorded.

For replica replay, after a state mismatch caused by a persistent setting such
as language, the main
agent may restore the expected setting through native tools, then call
`resume_exploration` with only the pending `branch_id`. This retries the same
path and preserves its expected result. It does not append a fake action or
declare the branch complete. Empty-action retry is rejected for ambiguous
writes. An explicit FloodWait retry is allowed only after the deadline computed
from the original trace timestamp; restarting does not reset or bypass it.
Until that deadline, Telegram user writes across watched dialogs and traversal
start/resume calls are rejected locally. Named metadata reads remain available. Previously queued top-up, withdrawal and other
consequential controls are checked again immediately before execution.

If investigating a branch manually, stop the executor first, use native tools,
then provide a replayable plan in a subsequent run. Manual sends/clicks/raw calls
are rejected while that dialog's worker is running.

## Events and delivery

`read_events {"chat":"ID","cursor":N,"limit":100,"timeout_seconds":30}` returns
a batch of new/edit/delete events and the next cursor. It is an event wait, not
repeated Telegram history polling. `chat_snapshot` reads local materialized
messages. The private `events.jsonl` can also be inspected with standard file
tools. New events are appended as Telegram delivers them, independently of LLM
activity. The in-memory ring retains 128 records; older cursors can replay from
disk. Journals stop accepting writes at 64 MiB with an explicit error; archive
them deliberately rather than silently losing events.

Files use mode 0600 and contain dialog content, including text inputs: keep them
private, outside Git, and do not put credentials into resolution actions.

The handler records deletion IDs only when they were previously observed in a
selected dialog. Telegram's ordinary private-message deletion update has no
peer field; unrelated deletions must never be guessed into a watched chat.
Connection loss, restart and Telegram gap notifications invalidate the snapshot
and old cursors explicitly. History tools remain available for deliberate
recovery; they are not the ordinary observation loop.

The main agent receives executor completion/handoff through its outstanding
`wait_exploration` call. There is no promise that an arbitrary idle AI client
will awaken from a file change or unsolicited MCP notification. JSONL is the
durable record; the server's own worker consumes events in memory.

The Go handler also retains complete photo/document download locations in a
private per-chat queue before edits/deletions can replace them. Luna does not
stop to collect or download images. At the end of traversal, call native
`download_queued_media` to download the deduplicated list and obtain a sanitized
manifest. See [deferred media collection](media-collection.md).

## Traversal and limits

Source discovery uses [Luna current-screen navigation](luna-navigation.md)
by default and exclusively. It follows current controls and observed return
routes rather than resetting for every branch. An explicit `deterministic`
mode is rejected. Historical source queues remain provenance; resuming an old
source plan requires Luna and reviewed current `message_ids` matching an observed
node. The old queue is preserved in `luna.legacy_queue`, never executed.

Replica verification queues only source-observed paths and replays from `/start`
for comparison. It never expands the replica keyboard into discovery branches. Fingerprints exclude message IDs, timestamps
and volatile photo IDs. Before replaying a button it verifies the observed state
and finds its current message ID from stable button content.

Callback and ordinary text reply buttons are supported. Reply keyboards remain
active across messages until removed/replaced. URLs, WebViews, payment buttons,
contact/location/password requests and other native UI button types are recorded
as skipped, never pressed automatically. Consequential callback labels are
deferred to the main agent rather than interpreted as authorization.

Each action captures a response burst: up to 5 seconds for the first incoming
message or edit, then 350 ms of quiet, capped at 10 seconds. A deletion before
the replacement message does not shorten that first-reply window. New messages, edits and deletions
are applied together. Late responses beyond that window require agent review;
they are still present in the event journal. Ambiguous writes and FloodWait stop
automatic progress instead of being retried. The click delay does not override
Telegram flood restrictions.

Each new trace entry records `started_at`, `rpc_ms`, `elapsed_ms` and, when an
incoming message or edit was observed, `first_update_ms`. Pacing before the
request is excluded. `elapsed_ms` includes the response-burst quiet window;
`rpc_ms` measures the Telegram method call, and `first_update_ms` measures
request start to the first journaled incoming update. These values do not
measure model inference or pure MCP transport overhead. Older entries lack
these fields and must not be assigned inferred timings.

New entries with `timing_clock: "monotonic"` use process-local monotonic
arrival times, so WSL wall-clock corrections do not inflate response latency.
First-update timing is omitted for disk-replayed events that have no live
monotonic timestamp. Earlier wall-clock-derived samples whose first-update
latency exceeds elapsed time are invalid and must be excluded from aggregates.

FSM is application-internal: there is no Telegram update exposing a foreign
bot's FSM state. Input wording and ForceReply are conservative handoff signals.
Leaves without usable controls also require agent review, so an unrecognized
input prompt is not silently declared finished. An observable fingerprint
cannot prove equality of hidden server state.

Luna hands input and ambiguous states to the main agent, which resolves them
and resumes current-screen navigation. Replica reset/replay mismatches also
require review. Repeated equivalent unresolved states become blocked
after repeated attempts. Loops are bounded by graph deduplication, depth and
step budgets. `complete` means the reachable eligible queue is exhausted and
all handoffs were resolved or acknowledged; it does not prove complete access
to hidden commands, inaccessible content or server internals.
`complete_with_limits` preserves skipped/blocked branches. `budget_reached`,
`failed`, `stopped` and `interrupted` are not completion.

Graph checkpoints are atomic. On restart, the latest graph for each restored
watch is loaded without replaying writes. An interrupted active branch becomes
an agent handoff. Watch selections survive restart; user sessions are shared,
never duplicated.

A snapshot remains invalid after a gap until the latest `get_history` page
explicitly recovers it. That read returns `snapshot_recovered` and a fresh
`cursor`; private `seed` and `recovered` journal records make the repair durable.
Older pagination and search results never seed a current snapshot. Updates
arriving during the history request reject recovery so stale data cannot replace
a newer edit or deletion. Review that conflict and request fresh history explicitly.

## Verification

`go test -race ./internal/userclient ./internal/agentmcp` covers event batches,
chat isolation, edits/deletes, persistence, the native MCP protocol and a fixture
bot traversal with an injected Luna decider that defers a quantity prompt,
consumes an agent-supplied input and resumes. This is an offline integration test,
not evidence of a live Telegram walkthrough.

Replica comparison maps the source bot's own `https://t.me/<username>` text links to the replica username, adjusting UTF-16 entity ranges. Other text, third-party links and keyboard styles remain exact comparisons. A difference is recorded as a handoff, never silently accepted.

To change pacing after a pause, pass `delay_seconds` on `resume_exploration`. To extend a reached step budget without discarding the graph or queue, pass only a larger `max_steps` (and optional reviewed `reset_actions`). Neither operation bypasses an active FloodWait.

`get_chat` exports observed command names and descriptions to a private `commands_file`. A replica runtime can explicitly set `BOT_COMMANDS_FILE` to that source file. On startup, after validating its own bot identity, it publishes that observed menu through its own bot account; no LLM-maintained list is used.

Command-menu synchronization covers default, all-private and the observed private peer when the bot already knows that peer. The observer ID is exported automatically with source metadata; access hashes are resolved only inside the bot account and are never copied between accounts. A failed menu update is logged without stopping the bot runtime.
