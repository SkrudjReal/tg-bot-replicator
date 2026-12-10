> Scope: a generic repository snapshot, not a live Telegram investigation. Private accounts, target-specific fixtures, historical captures and workstation paths are excluded.
> Confidence: 34 same-endpoint records are aggregated in the undirected graph; `extraction.json` retains all original records. No missing/dangling endpoints or self-loops were detected.
> Token usage: unavailable from host subagents. Zero cache counters are schema placeholders, not measured zero cost.
> Raw TL schema declarations are not individual graph nodes; external dependencies are references, not indexed implementations.

# Graph Report - tg-bot-replicator  (2026-12-10)

## Corpus Check
- Corpus is ~49,218 words - fits in a single context window. You may not need a graph.

## Summary
- 652 nodes · 2050 edges · 15 communities (12 shown, 3 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 280 edges (avg confidence: 0.85)
- Token cost: unavailable (host-subagent usage was not reported; no external API extraction)

## Community Hubs (Navigation)
- CLI and MCP Wiring
- User Client and Media
- Exploration Engine and Tests
- Architecture and Agent Workflow
- Bot Replies and Callbacks
- Native Client Installation
- Go Module Dependencies
- Journal and Session Lifecycle
- Universal TL JSON Codec
- Isolated Agent Profiles
- Bot and MiniApp Runtime
- Private State and Uploads
- RPC Test Fixtures
- Shell Installer Entrypoint
- Bounded Download Writer

## God Nodes (most connected - your core abstractions)
1. `Service` - 49 edges
2. `tg-bot-replicator` - 47 edges
3. `Exploration` - 24 edges
4. `Journal` - 19 edges
5. `Object` - 19 edges

## Surprising Connections (you probably didn't know these)
- `Shared interaction-flow ledger` --conceptually_related_to--> `Explicit verification outcomes`  [INFERRED]
  AGENTS.md → docs/mcp-verification.md
- `run()` --calls--> `MCPSettings()`  [EXTRACTED]
  cmd/agent/main.go → internal/agentprofile/profile.go
- `run()` --calls--> `Prepare()`  [EXTRACTED]
  cmd/agent/main.go → internal/agentprofile/profile.go

## Import Cycles
- None detected.

## Communities (15 total, 3 thin omitted)

### Community 1 - "User Client and Media"
Cohesion: 0.07
Nodes (38): fixture, ResolutionAction, Args, Invoke(), MethodCount(), TestViewButtonStyle(), telegramWrite(), chooseNavigation() (+30 more)

### Community 2 - "Exploration Engine and Tests"
Cohesion: 0.06
Nodes (62): TestCallbackCoordinatesAndPrivatePeer(), TestQuantityPromptSendsWithoutEmptyMarkup(), TestRPCBacklog(), TestSchemaMatchesGeneratedRegistry(), TestCallbackOnlyAnswersHaveDistinctObservableStates(), actionFailure(), buttons(), callbackStateID() (+54 more)

### Community 3 - "Architecture and Agent Workflow"
Cohesion: 0.06
Nodes (58): TG Bot Replicator — agent instructions, Generic code and private run state, Native MCP investigation, Observable behavior reproduction, Shared interaction-flow ledger, Authorization-file symlinks, Isolated Codex and AGY profiles, Per-workspace AI history isolation (+50 more)

### Community 4 - "Bot Replies and Callbacks"
Cohesion: 0.06
Nodes (28): Button, ButtonStyle, Entity, Handler, Message, Commands, Reply, TestDispatch() (+20 more)

### Community 5 - "Native Client Installation"
Cohesion: 0.07
Nodes (10): atomic(), codex_config(), InstallError, main(), register(), settings(), unit(), quote() (+2 more)

### Community 6 - "Go Module Dependencies"
Cohesion: 0.04
Nodes (48): github.com/andybalholm/brotli, github.com/cenkalti/backoff/v4, github.com/cespare/xxhash/v2, github.com/coder/websocket, github.com/dlclark/regexp2, github.com/fatih/color, github.com/ghodss/yaml, github.com/go-faster/errors (+40 more)

### Community 7 - "Journal and Session Lifecycle"
Cohesion: 0.08
Nodes (20): authTransport, Backend, main(), Handler(), inputSchema(), TestHTTPBoundary(), TestStreamableProtocol(), TestDiskReplayBeyondRingAndFault() (+12 more)

### Community 8 - "Universal TL JSON Codec"
Cohesion: 0.12
Nodes (29): params(), raw(), sampleObject(), sampleValue(), TestBytes(), TestEntireSchema(), TestFixedIntegersAndLimits(), TestFlagsPrecisionAndNestedObjects() (+21 more)

### Community 9 - "Isolated Agent Profiles"
Cohesion: 0.14
Nodes (18): Config, Plan, main(), run(), authLink(), environment(), MCPSettings(), Prepare() (+10 more)

### Community 10 - "Bot and MiniApp Runtime"
Cohesion: 0.12
Nodes (17): transport, main(), Run(), serve(), TestTransportLifecycle(), env(), Config, Load() (+9 more)

### Community 11 - "Private State and Uploads"
Cohesion: 0.12
Nodes (7): TestPrivateState(), Lock(), TestStagedFiles(), staged(), SessionFile, notice, prompts

### Community 13 - "Shell Installer Entrypoint"
Cohesion: 0.80
Nodes (4): fail(), need_value(), install.sh script, usage()

## Knowledge Gaps
- **57 isolated node(s):** `Observable behavior reproduction`, `Native MCP investigation`, `Generic code and private run state`, `TG Bot Replicator toolkit`, `Recorded scenario coverage` (+52 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 118 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **3 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Native client registration` connect `Architecture and Agent Workflow` to `Native Client Installation`?**
  _High betweenness centrality (0.125) - this node is a cross-community bridge._
- **What connects `Observable behavior reproduction`, `Native MCP investigation`, `Generic code and private run state` to the rest of the system?**
  _57 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `CLI and MCP Wiring` be split into smaller, more focused modules?**
  _Cohesion score 0.09057547956630525 - nodes in this community are weakly interconnected._