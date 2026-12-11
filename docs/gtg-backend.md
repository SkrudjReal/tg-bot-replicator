# GTG MTProto backend

This development branch adds a schema-driven GTG backend alongside the existing
gotd backend. Both implement the same command/module and Mini App contracts.
`TELEGRAM_BACKEND=gotd` remains the default. The native user-account MCP still
uses gotd; selecting the bot backend does not migrate or copy its user session.

## Dependency and build

Use Go 1.27.4. `go.mod` pins upstream GTG `main` revision `5c3f3c11d99c`
(`v0.0.0-20261211154259-5c3f3c11d99c`, December 11, 2026). The upstream module
downloads directly; no modified sibling checkout is required.
The adapter uses `client.CreateAuthKey` for fresh handshakes and
`client.Config.SchemaLoader` for the stateful loader. Existing keys, session
storage and FloodWait checkpoints remain in the same private state directory.

Build against the pinned dependency, independently of local workspaces:

```sh
flock /tmp/tg-bot-replicator-go.lock env GOWORK=off GOMAXPROCS=2 GOMEMLIMIT=2GiB \
  go build -p=1 -o bin/bot ./cmd/bot
```

`go.work.example` is optional and contains no active replacement. When developing
GTG itself, an explicit local replacement may be added after checking API
compatibility. Verify dependency upgrades with `GOWORK=off` before relying on them.

For a production bot executable that includes only GTG, while retaining the
same modules, HTTP health endpoints and authenticated Mini App backend, use:

```sh
flock /tmp/tg-bot-replicator-go.lock env GOWORK=off GOMAXPROCS=2 GOMEMLIMIT=2GiB \
  go build -p=1 -tags=gtgonly -o bin/bot-gtg ./cmd/bot
```

This build requires explicit `TELEGRAM_BACKEND=gtg` in Telegram mode; it fails
clearly if configured for gotd. The ordinary build retains both backends and
defaults to gotd. The MCP executable remains a separate gotd process.
The dependency list was checked to contain no gotd package for this build.
An offline executable probe returned HTTP 200 for health/readiness, HTTP 503 for
Mini App authentication without a token and HTTP 401 with a configured synthetic
token but no authorization. Tagged Mini App/module/application tests passed.

## Configuration

Provide credentials through a private environment file or secret manager:

| Variable | Meaning |
| --- | --- |
| `BOT_MODE=telegram` | Enable the Telegram transport |
| `TELEGRAM_BACKEND=gtg` | Select GTG for the bot |
| `TG_API_ID`, `TG_API_HASH`, `TG_BOT_TOKEN` | Application and bot credentials |
| `STATE_DIR` | Dedicated private directory, mode 0700 |
| `GTG_DC` | Fresh-key seed DC, 1–5; default 2 |
| `GTG_ENDPOINT` | Optional explicit host:port for controlled deployments/tests |
| `GTG_SCHEMA_MODE` | `track` (default), `offline` or `pinned` |

Run `./bin/bot` after exporting configuration. `/readyz` stays unavailable until
identity verification, update recovery and command-menu synchronization finish.
The shared Mini App HTTP authentication is unchanged. Do not start GTG and
gotd bot runtimes concurrently against the same application state.

Track mode fetches and validates the current Telegram Desktop schema, with
validated cache/builtin fallback. Offline mode makes no schema HTTP requests.
Pinned mode uses the embedded schema. See the library's `docs/DYNAMIC-CLIENT.md`
for refresh and unknown-constructor behavior.

## Runtime behavior

- Fresh MTProto 2 key bootstrap, bot authorization and identity verification;
  encrypted key/session persistence and existing-key restore.
- One continuous receiver and ordered writer; commands, private messages and
  callback handlers share the existing `bot.Commands` API.
- Persisted update checkpoints, gap recovery and bounded callback deduplication.
  Send retry identities are derived from the logical incoming event.
- Text, UTF-16 entities/custom emoji, colored inline buttons/icons, URL and
  Mini App buttons, callback answers, edits and replacement-message deletion.
- Photo uploads up to 10 MiB and a bounded single-photo reference cache.
- `NoUpdate` answers callbacks without deleting the current keyboard.
- Bounded reconnect backoff for network failures. FloodWait deadlines are saved
  before returning a failed operation and honored before any Telegram connection
  on restart. Arbitrary application handlers are not automatically replayed
  after FloodWait. A failed operation may need explicit application recovery.
- Signed transport statuses are reported separately from RPC failures. A
  transport flood without a server deadline is returned for explicit review,
  rather than triggering an invented wait or repeated connection attempts.

`gtg.key`, `gtg.session`, `gtg-callbacks.json`, `gtg-floodwait.json`, schema cache
and unsupported raw-event captures are private runtime files. Keep them out of
exports and Git. Never run two clients with copies of one authorization key.

## Verification

The loopback encrypted integration test covers bot authorization with a synthetic key,
command keyboard rendering, callback answer/edit, private encrypted storage and
restart restore. Renderer tests cover exact 64-bit identifiers, UTF-16 ranges,
photo upload/cache and preservation of the keyboard on `NoUpdate`. The fixture
is local test-only code using GTG's public crypto/schema APIs; it does not depend
on the removed upstream `testkit` package and never contacts Telegram.

Run the ordinary suite and the GTG-only application checks against the pin:

```sh
flock /tmp/tg-bot-replicator-go.lock env GOWORK=off GOMAXPROCS=2 GOMEMLIMIT=2GiB \
  go test -p=1 ./...
flock /tmp/tg-bot-replicator-go.lock env GOWORK=off GOMAXPROCS=2 GOMEMLIMIT=2GiB \
  go test -p=1 -tags=gtgonly ./internal/gtgproto ./internal/app ./internal/miniapp
```

Upgrade verification on December 11, 2026 passed the full ordinary suite,
GTG-only application tests, race tests for `internal/gtgproto` and `internal/app`,
`go vet ./...` and `go mod verify`, all with `GOWORK=off`. The integration-tagged
adapter suite compiled and passed with the live-user probe disabled. Ordinary
bot, GTG-only bot, smoke fixture and MCP executables built successfully.
The GTG-only executable's build metadata records the upstream pin without a
replacement, and its package dependencies contain no gotd packages.
Offline executable probes returned HTTP 200 for health/readiness, 503 for
Mini App access without a token and 401 with a synthetic token but no initData;
both processes stopped cleanly on SIGTERM. No live Telegram session or running
service was changed during this upgrade.

The live observations below were made before this dependency upgrade. They
document historical behavior and do not establish live parity of the new pin.

The opt-in `cmd/gtg-smoke` fixture requires `BOT_SMOKE_USER_ID` and the explicit
GTG Telegram configuration above. It restricts its handlers to that test user.
It provides a quantity keyboard, manual input, `/photo` and `/help`; it does not
start AI clients. Use native MCP tools from a separate test user, with an explicit
watched destination, and restore the ordinary bot service after testing.

Real Telegram verification on 2026-12-10 passed fresh authorization, restored
authorization, command replies, colored callback/edit buttons, a callback-only
manual-input prompt, numeric input, photo upload and cached photo reuse. A
command sent while the fixture was stopped was recovered on restart.
Five sequential `/help` round trips measured 285, 201, 207, 201 and 246 ms
(median 207 ms), including both native MCP calls and Telegram delivery.
These are end-to-end samples, not isolated GTG RPC latency or a load test.

One process sample after those flows showed 32,396 KiB RSS and 22,593,536 bytes
of cgroup memory. These are different metrics; neither establishes a steady-state
minimum or a comparison with an equivalent gotd workload.

After GTG started creating its generated-type registry only on the first typed
RPC, the same GTG-only fixture built to about 13 MiB instead of 18 MiB. A restored
live bot still replied; a sample after that request was 26,708 KiB RSS and
19,599,360 bytes cgroup memory. The short before/after workloads differ, so this
is supporting evidence rather than a controlled memory benchmark.

## Remaining limits

This adapter handles private-user bot flows. Group/channel state, inline-query
handlers, arbitrary document/video streaming and large-file transfers are not
yet equivalent to a full Telegram application. Telegram cannot replay ephemeral
callbacks lost during a disconnect. Unknown nested update constructors retain
the complete private TL payload and stop explicitly for schema review.

An additional opt-in read-only user-session probe passed: with the original
MCP client stopped and its state directory exclusively locked, GTG restored the
existing user key, verified the explicitly selected identity, called
`help.getNearestDc` and pinged. The probe completed in 0.34 s; SHA-256 confirmed
that the original session file was unchanged. MCP was restored and its native
identity tool succeeded afterwards. The probe does not request OTPs, create new
account authorizations, send messages, revoke keys or log out. It is gated by
`GTG_LIVE_USER=1` plus private session/API configuration and an expected user ID.
Never run it while another client owns the key.

No live fresh user-account login, production soak, full API behavior matrix or
cross-library performance ranking is established by these results.
Schema-driven access covers accepted TL methods, while permissions and Telegram
server semantics still depend on the authorized account.

## Dependency verification

Latest native-MCP verification repeated commands, colored callback/edit buttons,
manual input and cached photo reuse successfully after the library's concurrency
and schema changes. Five `/help` round trips measured 232, 229, 343, 206 and
215 ms (median 229 ms). One process sample was 27,360 KiB RSS; a nearby cgroup
sample was 20,381,696 bytes. A repeated read-only user probe verified identity in
254 ms and completed RPC/ping checks in 0.39 s without changing its session file.
Normal bot/MCP services were restored, with bot readiness HTTP 200.

The library's separate concurrency/clock diagnostics also observed intermittent
transport `-404` after some successful calls. Successful short fixtures do not
establish that this is resolved. No automatic authorization rotation was added;
this remains a development backend pending that investigation and a longer soak.

The integration's dependency audit identified known module/package advisories in
`golang.org/x/crypto`, Brotli and `klauspost/compress`. The development branch now
uses `x/crypto v0.59.0`, `brotli v1.2.7` and `compress v1.20.2`, with the required
Go submodule updates. A repeated package-level `govulncheck` scan reported no
findings against the fetched database on 2026-12-10. This is not a reachability
claim: full symbol scanning failed because the available analyzer could not
handle this project's Go 1.27 language/version combination.

GTG service retry failures expose only their typed numeric code through public
logs. Connection state and Telegram payloads remain in private local storage.
