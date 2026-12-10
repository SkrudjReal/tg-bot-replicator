# TG Bot Replicator — project graph

This snapshot maps the reusable Go/gotd bot template and native MTProto MCP
server. It contains no fixed source bot, operator account, captured shop or
historical workstation benchmark. It is a code/concept graph, not a Telegram
dialog exploration plan.

## Files

- [graph.html](graph.html): interactive graph with named communities.
- [GRAPH_REPORT.md](GRAPH_REPORT.md): architectural hubs and coverage notes.
- [graph.json](graph.json): portable nodes/links with source locations.
- [extraction.json](extraction.json): relationships before same-endpoint records
  are combined by the undirected visual graph.
- [BUILD_INFO.json](BUILD_INFO.json): snapshot time, source hashes and tool version.
- [coverage.json](coverage.json), [DIAGNOSTICS.md](DIAGNOSTICS.md): extraction and
  integrity checks.

## Research in another chat

Read `AGENTS.md`, query the existing graph, then verify the referenced source:

```sh
graphify query "luna journal media queue" --budget 1800
graphify explain userclient_service
graphify path userclient_service userclient_journal --undirected
```

Run from the project root, or select `--graph graphify-out/graph.json` explicitly.
Expand questions into vocabulary present in graph labels. Query results can be
truncated; use a precise seed/context rather than treating omitted nodes as absent.

Start with `internal/userclient` for native tools, Luna, journals and deferred
media; `internal/agentmcp` for schemas; `internal/tljson` for raw TL conversion;
`internal/mtproto` for bot transport/replies; `internal/modules/welcome` for the
generic module; and `internal/agentprofile` for isolated native AI clients.

Source discovery is Luna-only. Shared interaction-flow reuse is an agent
workflow instruction, not a claim that arbitrary equivalent subtrees are already
deduplicated by the executor. Automatic media capture and deferred downloading
are implemented in Go. No captured source-specific module is bundled.

## Scope and maintenance

The graph covers 81 detected files, including 14 fully read Markdown documents.
Raw `.tl` declarations are not expanded into individual nodes. External package
nodes are references, not dependency source implementations. There are no
missing/dangling endpoints or self-loops; 34 same-endpoint relationship records
are combined in the graph and retained in `extraction.json`.

Private sessions, env files, account identities, media-reference registries,
dialog journals, run exports and machine-specific caches are excluded.
Host-subagent token usage was unavailable; zero intermediate schema counters
are placeholders. Source hashes in `BUILD_INFO.json` identify the captured
working-tree state, which may differ from later changes.

Use the Graphify skill for a full update after documentation changes.
`graphify update .` can refresh AST data but does not replace semantic extraction
of changed documents. Query source evidence before making code changes. No
watcher, global graph registration, Git hook or additional MCP server is needed.
