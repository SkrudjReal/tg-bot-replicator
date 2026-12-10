# Verification workflow

Verification is scenario-specific. A passing build or provider preview does not prove live parity. Keep account identities, session files, captured dialogs and run-specific reports outside the repository.

## Offline checks

Run checks sequentially, constraining parallelism on memory-limited hosts:

```sh
GOMAXPROCS=2 GOMEMLIMIT=2GiB go test -p=1 ./...
GOMAXPROCS=2 GOMEMLIMIT=2GiB go vet -p=1 ./...
```

Tests cover MCP transport/schema validation, exact long values, selected-chat isolation, typed TL encoding, event persistence/gap recovery, source roles, Luna choices and handoffs, replica replay, deferred media persistence, download integrity and native-profile separation. Consult current tests for exact coverage. Never claim a check passed without running it.

## Live checks through native MCP

1. Reuse an authorized server/session. Verify `get_me` and `resolve_username`, then select explicit source and replica chats.
2. Record a fresh cursor. Investigate source behavior using Luna and batched events with stated pacing and action/decision budgets.
3. Review new messages, edits, deletions and callback-only outcomes together. Resolve input/ambiguity explicitly; never blindly retry a timed-out write.
4. At the end, batch-download queued media and verify the sanitized manifest. Use synthetic fixtures for uploads or optional receipt fields.
5. Replay observed scenarios against the implementation. Compare text, entities, keyboard types/styles, media and expected outcomes.
6. Report matches, real differences, reuse assumptions, source defects and remaining gaps. No fixed source bot or operator account is bundled.

Provider selection and an unpaid preview are distinct from paying. Never debit balances or confirm charges without explicit authorization. Do not infer hidden FSM state, successful delivery or complete coverage from a menu or pending invoice.

Preserve FloodWait deadlines and interrupted-write evidence across restarts. Stop only temporary test services created for the run; preserve existing services and private authorization unless a runtime change is part of the task. Keep measurements separate from functional checks; see [measurement methodology](benchmarking.md).
