# Reproducible measurements

Measure the current application and pinned dependencies under an explicit
workload. Do not reuse memory/speed claims from another template, operator
machine or historical bot investigation.

- Record OS, architecture, toolchain/dependency revisions and build flags.
  Distinguish the process manager/launcher from the actual bot, MCP, AI CLI and
  optional external services.
- Separate startup, connected-idle and representative load. Report RSS/peak RSS
  and swapped pages separately. Repeat matching scenarios and disclose variation.
- Separate model decisions, MCP transport, Telegram RPC, first update, response
  collection and configured click pacing. Use monotonic live timings; do not
  invent arrival latencies for historical disk-replayed events.
- Report sample count, median, tail latency, errors and workload details.
  Small live samples do not establish universal language or protocol rankings.
- Respect Telegram limits. Do not create paid transactions, copy auth keys into
  concurrent clients or bypass FloodWait to improve a result.

Keep raw process captures, credentials and dialog logs in private state outside
Git. Publish only deliberately reviewed, depersonalized results.
