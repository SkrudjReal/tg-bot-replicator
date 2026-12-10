# Deferred media collection

The Go update handler records media references automatically. Luna chooses
navigation controls; it does not collect file IDs, call download tools or stop
for images. Keep ordinary traversal budgets. No one-decision pauses are needed
for media collection.

For each selected incoming photo or document, the handler captures its type/ID,
data center, size, access hash, file reference and chosen photo size **before**
another update can replace or delete the message. Duplicate media are merged;
later observations refresh transport references. Each watched chat has its own
private registry, independent of the exploration graph. Latest/history/search
pages deliberately read through the service also register accessible media.
Capture performs no Telegram requests and no model calls.

## Native MCP workflow

1. Run Luna discovery normally through `start_exploration`,
   `wait_exploration` and reviewed handoffs. Do not fetch each message or download
   each image while the crawler is navigating.
2. At the end, inspect `get_media_queue {"chat":"ID","limit":100}` if needed.
   It returns counts, sanitized metadata, pagination and the manifest path.
3. Call `download_queued_media {"chat":"ID","limit":100}`. The existing Go
   session downloads registered locations directly, without navigating or
   asking Telegram for their original messages. The executor must be idle.
4. Inspect the returned `counts`, per-file `results` and `stopped_reason`.
   Additional batches are needed only if pending items remain. Normal batches
   skip already downloaded valid files and failed/skipped items.
5. Package downloaded files with `media-manifest.json`. Preserve its media-ID,
   message-ID, relative filename, size, SHA-256, status and error mapping.

No external Python/HTTP MCP wrapper, second MTProto session or extra AI agent
is needed. Single-message `download_media` remains available for exceptional
manual tasks. The new tools require native client tool discovery; clients that
cache their tool list may need one reload after the server upgrade.

## Persistence, errors and bounds

- `media-queue.json` stores complete transport references with mode 0600.
  **Do not export this private file or feed it to a model.**
  `media-manifest.json` contains exportable metadata without access hashes or
  file references. Both files are updated atomically; the queue survives restart.
- Edits/deletions do not remove earlier captured attachments. This cannot
  reconstruct references that were never captured before this feature existed.
- Each batch is sequential, bounded at 100 attempted files, 128 MiB of declared
  file sizes and 45 seconds. Each file retains the existing 16 MiB limit.
  Per-chat registries are bounded at 2,048 unique attachments and 16 MiB. A
  registry failure is surfaced through the event journal, not silently ignored.
- Files are downloaded privately and checked against declared size and SHA-256.
  Successful files are reused; a missing/corrupt local file becomes eligible
  for download again. Partial downloads are removed.
- Telegram file references can expire. `FILE_REFERENCE_EXPIRED` remains an
  explicit failed item; there is no blind retry or automatic navigation loop.
  A later observation with a fresh reference makes it eligible again. Explicit
  `retry_failed:true` retries failed items once in the requested batch.
- Protected/TTL media and oversized files remain skipped with a reason.
  Cancellation/time limits leave unfinished work pending. FloodWait stops the
  batch, persists the deadline and blocks further writes/download attempts until
  that deadline; restarting does not erase it.
- New automatic capture does not implement interaction-flow deduplication or
  autonomous FSM text input. Those are separate behaviors.
