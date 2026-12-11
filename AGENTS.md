# TG Bot Replicator — agent instructions

## Purpose and architecture

This is a reusable Go/gotd Telegram bot template and an MTProto MCP server for AI agents. Investigate a selected bot as a user, record its observable behavior, implement the required modules, and verify them from a separate user account. No particular source bot, operator account, shop catalog or third-party template defines this project.

- `cmd/bot`, `internal/app`, `internal/modules/welcome`: generic bot entrypoint and example module. The default runtime starts offline.
- `internal/bot`, `internal/mtproto`, `internal/miniapp`: command/callback routing, typed replies, Telegram transport and authenticated Mini App backend.
- `cmd/mcp`, `internal/agentmcp`, `internal/userclient`: native MCP tools, selected user dialogs, event journals, Luna navigation and deferred media collection.
- `internal/tljson`: universal JSON-to-TL encoding using the pinned schema.
- `cmd/agent`, `internal/agentprofile`: isolated native AI-client profiles.
- `internal/gtgproto`, `cmd/gtg-smoke`: GTG bot backend and restricted live fixture.
  Read `docs/gtg-backend.md` before building or switching runtimes. GTG is pinned
  in `go.mod`; a sibling checkout or workspace replacement is not required.
  The MCP user session remains on gotd. Use `GOWORK=off` for dependency verification
  so an optional local development override cannot hide API incompatibilities.

MTProto reveals accessible behavior, not a foreign bot's source code, database or hidden FSM. Keep unknown behavior explicit. All source/replica usernames, credentials, fixtures and run-specific records belong to private configuration/state outside this repository.

## Working conventions

- Communicate in Russian unless requested otherwise. Write project documentation and agent instructions in English.
- Use `aas-skill-selector` before changing application logic; skip it for inspection, documentation, Git and simple file operations.
- Preserve unrelated work. Prefer minimal complete changes and relevant regression checks; never fabricate verification.
- Keep code and examples independent of an operator, workstation, service manager instance or historical investigation. Use environment/configuration and neutral synthetic fixtures.
- On memory-limited hosts, serialize Go builds/tests/vet/race across all checkouts. Use `GOMAXPROCS=2 GOMEMLIMIT=2GiB` and `-p=1`; share `/tmp/tg-bot-replicator-go.lock` where several tasks compile this project. Reuse binaries when possible. Do not change host memory/swap limits automatically.
- Do not publish credentials, sessions, private targets, conversations, raw captures or local benchmark snapshots. Preserve required dependency attribution and this project's own repository links.
- Preserve GTG FloodWait checkpoints across restarts. Never delete or replace
  session/deadline state to accelerate retries. Do not replay a failed business
  handler automatically without checking whether it already changed state.

## Native MCP connection

1. Check for native `tg-replicator` tools before installing anything. Reuse an existing server and user session.
2. If missing, use `bash install.sh --client codex` or `--client agy` for the actual client. An existing server can be registered with `--reuse --env-file /path/to/private/mcp.env`.
3. If tool discovery needs a client reload, explain that requirement. Do not create a custom MCP client, automatic restart loop or approval bypass.
4. Verify native `get_me` and `resolve_username` before Telegram interaction. Confirm the account and selected target; never print authorization data.
5. Never run multiple clients with copies of one MTProto auth key. Preserve existing persistent services and private authorization unless a runtime change is part of the task.

Use native MCP tools directly. Do not write Python/shell/HTTP/JSON-RPC wrappers or external crawlers to consume MCP on an agent's behalf. The built-in Go executor is the automation mechanism. Offline helpers may analyze saved files and package exports; they must not navigate Telegram. If the current client lacks tools, fix native integration or use the existing isolated `bin/tg-agent` launcher. Report an actual remaining connection/permission blocker instead of bypassing it.

## Source discovery and replica verification

- Select watched bot dialogs through `watch_chat`; pass explicit `chat` and `source_chat`. Additional dialogs default to verification targets unless deliberately selected as a source.
- Discover source commands through Go's bot metadata request. Do not invent command lists with an LLM or import the replica's command menu as source evidence.
- Source discovery uses Luna Decisions exclusively, including when `navigation_mode` is omitted. Explicit `deterministic` mode is rejected. Configure the private `MCP_LUNA_KEY_FILE` first; there is no blind fallback when Luna is unavailable.
- Go supplies allowed current-screen options and executes the selected action. Luna selects a closed option ID or requests main-agent review. Confidence ranks alternatives; it does not authorize actions or require a fixed high cutoff when several safe choices are equally useful.
- Set click pacing and bounded action/decision budgets. Resume the same graph after a budget or reviewed handoff; do not create a new plan or repeatedly send `/start` for ordinary branches. A new source plan bootstraps start once.
- Replica verification is strict replay of recorded source paths, without discovery or model-selected deviations. Preserve expected comparisons and report differences honestly.
- Persisted legacy source queues are provenance, not executable no-LLM discovery. Migrate only from reviewed current `message_ids` matching an observed graph node.

## Events, input and recovery

- Observe batched `read_events` and local `chat_snapshot`, including new messages, edits, deletions and callback-only answers. The newest message ID is not necessarily the active UI. Observe the full response burst; a deletion may precede a delayed replacement or FSM prompt.
- A running executor owns its dialog. Main-agent writes require an idle/reviewed handoff; avoid concurrent controllers clicking the same dialog.
- Telegram does not expose a foreign framework's FSM state. Input wording, ForceReply, terminal replies and ambiguous acknowledgements require review, not an assumption that the bot crashed.
- Supply reviewed input or actual Back/navigation through native tools, then return control to the executor. Acknowledge trace-verified terminal/no-op outcomes explicitly. Do not end the entire task at every routine handoff.
- Use task-appropriate synthetic inputs within scope. An observed test value is not a universal FSM answer. Never enter real secrets, credentials or identity documents as fixtures.
- Recover genuine event gaps with the latest `get_history` path, confirm `snapshot_recovered`, then return to event observation. Do not poll individual messages on each step.
- After a timeout/interruption, inspect events and actual state before any retry. Preserve FloodWait timestamps/deadlines; never restart, rotate sessions or clear state to bypass them. A rejected request containing `/start` does not prove a start-only rate limit.
- Treat a broken source branch as a source limitation, not a reason to stop unrelated work. Record the observed failure without inventing its internal cause. Historical menus/prices may be superseded; never force an absent saved callback.
- Distinguish Telegram errors, Luna/provider failures, native-client errors and account quota limits. Inspect final structured events and persisted state; a stderr diagnostic alone may not explain termination.

## Reuse interaction flows in any bot domain

- The unit of reuse is an observed interaction flow, not a shop, product or individual button. It may be navigation, pagination, search/filtering, a form/FSM, settings, scheduling, file processing, generation, quantity selection, checkout or another workflow.
- Fully record the first representative flow within scope: controls, inputs, representative boundaries, validation/error responses, outcomes, Back/cancel and return navigation. Do not traverse an established subtree again merely because it appears under a different entity or branch.
- Still capture each new branch's unique content, current keyboard, media and context. Entity names/IDs, text, amounts, dates and counters may be parameters rather than new behavior. Preserve their actual values and payloads; do not reuse another entity's callbacks or stale IDs.
- Similar labels/keyboards alone do not prove equivalence. Compare control semantics, layout/types, required fields, permissions, availability, prior inputs, relevant state and outcomes. Test actual differences as linked variations; record uncertainty rather than silently merging it.
- Maintain a ledger with a shared-flow ID, representative path, evidence cursors, comparison basis, parameters and per-occurrence references. Mark inferred reuse `covered_by_shared_flow`, not `unexplored` or `individually_executed`. Do not edit raw graph JSON to manufacture completion. Automatic structural deduplication is not implied by this instruction.
- Avoid duplicate side effects solely to prove reuse: repeated orders, subscriptions, notifications, submissions, jobs or every counter integer. Reuse established evidence and clean up only within the authorized scope.

## Payment and external UI

- When the task authorizes checkout recording, the main agent may press Buy/payment/provider buttons and inspect unpaid payment links. Viewing a preview or selecting a provider is distinct from settling a payment. An executor guard is a review boundary, not a reason to abandon the task.
- Do not actually pay, debit balances, confirm a charge or perform identity verification without separate explicit authorization. A button that directly spends funds is recorded without execution.
- Record common checkout/provider/receipt/cancellation behavior once and treat service, quantity, total, order ID and deadline as parameters. Keep optional fields and genuine differences. A pending invoice does not prove payment success or fulfillment.
- Automatic URL/native UI traversal remains disabled. Other external actions must stay within the task's authorization. Do not invent unsupported cleanup controls or toggle account settings repeatedly.

## Deferred media collection

- Go automatically captures unique incoming photo/document IDs and complete private MTProto locations before edits/deletions can replace them. Luna does not collect file IDs or request an agent per image.
- Keep normal traversal budgets. Never pause or limit the run to one decision merely to download an image.
- At the end, call native `download_queued_media` with the selected chat and a bounded limit. Go downloads through the existing session without model decisions, navigation or individual message fetches. Batch downloading requires an idle executor; it does not stop a running crawl.
- Inspect `get_media_queue` and package files with sanitized `media-manifest.json`, sizes and SHA-256. Never export private `media-queue.json`, access hashes or file references.
- Valid downloaded files are reused. Failed items require explicit retry or a newly observed fresh reference. Expired references are explicit coverage errors, not permission for automatic root-reset loops. Protected/TTL/oversized media remain skipped; FloodWait survives restart.
- Old IDs whose full references were never recorded cannot reconstruct a deleted attachment retroactively. Single-message `download_media` remains an exceptional tool, not the normal crawl loop.

## Evidence, profiles and publication

- Keep graphs, journals, account identities and run-specific handoffs in private state outside Git. Separate tested transitions, inferred shared flows, historical records, source defects and unresolved work.
- Export JSON/JSONL, media, sanitized manifests and a clear coverage report. Verify ZIP integrity, hashes, decoded media and exclusion of secrets. Recording source behavior does not update the implementation automatically.
- A provider preview, unit test, compiled binary or historical timing does not establish current live parity. Report measurements by scenario; see `docs/benchmarking.md`.
- Launch project-owned native AI processes with `bin/tg-agent`; reuse only authorized auth-file symlinks. Keep conversations/databases/MCP configuration in isolated per-workspace profiles, never linked wholesale to normal history. Client isolation is not provider-account isolation or a security sandbox.
- Before any GitHub push, apply the installed `github-markdown-style` skill and inspect outgoing files/history for portability, private data and credentials. Do not publish without authorization.

## Project knowledge graph

When `graphify-out/graph.json` exists, use its existing code/concept graph for project-structure research before rebuilding. Start at `graphify-out/START_HERE.md`; use `graphify query`, `path` and `explain`, then verify actual source files. This is a repository snapshot, not a Telegram interaction graph or live runtime proof. Do not index private runtime/session directories.

## Documentation

- `docs/architecture.md`: runtime/module structure.
- `docs/gtg-backend.md`: development GTG dependency, configuration and verification.
- `docs/install.md`, `docs/telegram-mcp.md`: native client/server setup.
- `docs/exploration.md`, `docs/luna-navigation.md`: investigation and replay.
- `docs/media-collection.md`: automatic capture and deferred downloads.
- `docs/raw-api.md`, `docs/tool-coverage.md`: pinned-schema encoding and tool scope.
- `docs/agent-profiles.md`, `docs/mcp-verification.md`: isolation and checks.
