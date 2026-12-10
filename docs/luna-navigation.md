# Luna Decisions navigation

Luna is the required source-discovery navigator inside the Go MCP server. It
chooses one opaque ID from Go's current allowed controls using `gpt-6-luna` at
the OpenAI Decisions API. It cannot generate Telegram requests, callback data,
chat selectors or text inputs. The main agent still selects chats, pacing and
budgets, and resolves FSM input through native MCP tools.

## Configuration

Store only an OpenAI API key in a private regular file (0600), outside the
repository. Set this variable in the MCP server's private environment:

```dotenv
MCP_LUNA_KEY_FILE=/path/to/private/luna.key
```

Restart the existing server; do not start a second MTProto client with the same
session. Connect through the native MCP integration. Selected bot-message text
and allowed button labels are sent to OpenAI. Sessions, credentials, callback
payloads, unrelated dialogs and native client history are not sent to Luna.

No additional runtime dependency or provider CLI is required. The request has
a ten-second timeout, bounded input/output and no automatic retry. Refusal,
malformed/unknown choices or invalid probability/confidence values cause a
main-agent handoff. Confidence ranks equally safe alternatives; it does not
authorize actions. An explicit `agent` choice requests review. A failed API call never falls back to
blind Telegram navigation.

## Native workflow

First verify `get_me` and both bot roles. Recover a journal gap deliberately
with `get_history`, then use `chat_snapshot` and batched `read_events`.

`luna_preview {"message_ids":[123]}` plans one current-screen action without
executing any Telegram request. It can be used during FloodWait. IDs must
belong to incoming messages in the current local snapshot. The result includes
the closed candidates, choice, confidence and decision latency, with
`executed:false`.

For a new source plan (`navigation_mode` can be omitted; Luna is the default):

```json
{"navigation_mode":"luna","delay_seconds":8,"max_steps":150,"max_decisions":100}
```

Pass this to `start_exploration` with the selected source chat. A new plan
bootstraps `/start` once; advertised commands are discovered by Go and exercised
at most once. Ordinary branches use current buttons and observed return paths.
Replica verification always replays the source graph deterministically; it is
verification, not an alternative discovery mode. Omit Luna-only arguments for
replica runs. `navigation_mode: "deterministic"` is no longer accepted, and
unconfigured Luna fails before any source Telegram request.

To switch an existing paused source graph without a reset, review a pending
branch and current snapshot, then pass `navigation_mode:"luna"`, its reviewed
resolution, and `message_ids` to `resume_exploration`. The selected messages must
match an already observed graph node, providing a verified replay path. The old
queue moves into the persisted `luna.legacy_queue` as descriptive provenance;
existing nodes, handoffs and step counts are preserved. No legacy path is blindly
replayed by Luna. A fresh or externally changed screen requires main-agent review.

Use `wait_exploration` while the executor runs. Unknown safe transitions are
visited first. Known return edges are offered only when they move closer to an
unexplored state; visited cycles are not offered indefinitely. An unreachable
frontier is handed to the main agent, not silently counted as complete.

Media references are captured automatically by Go. Do not reduce the decision
budget or pause per image. At the end, use `download_queued_media` to download
the deduplicated list without additional model decisions or message fetches.
See [deferred media collection](media-collection.md).

FSM wording, ForceReply, terminal/ambiguous replies or Luna's `agent` option pause
the executor. Supply reviewed `actions` to `resume_exploration`; these execute
from the current verified screen, without replaying its root. `finish_branch`
acknowledges a verified leaf; `skip_branch` preserves an explicit coverage limit.
Increasing `max_decisions` resolves a reached decision budget without inventing
another Telegram action. Action and decision limits are separate and bounded
at 2,000 each. Graph and decision-call counts survive restart.

Steps remain in the private `steps.jsonl`; selected decisions have a separate
`steps.jsonl.decisions.jsonl` audit containing IDs, confidence, latency and the
actual allowed action. The credential is never serialized. Monotonic action
timings remain separate from model decision time and configured pacing.

## Telegram limits and verification

Luna reduces repeated resets. It does not remove Telegram limits. The existing
write gate, explicit post-deadline FloodWait resolution, ambiguous-write rules,
selected-chat ownership and current-keyboard checks apply unchanged. A rejected
`messages.sendMessage` containing `/start` does not prove a command-string-only
limit; Telegram documents waiting before repeating the action in its
[RPC error guidance](https://core.telegram.org/api/errors#420-flood).

Offline integration tests cover a branched bot, return navigation, a quantity
FSM round trip, one initial `/start`, safe option filtering, decision budgets,
unknown/refused API answers, a private key file and read-only previews during
FloodWait. Live preview proves the provider path, not a completed Telegram crawl.
Do not report a live walk until its journal shows the actual transitions.
