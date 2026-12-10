# Universal Telegram API calls

`raw_call` exposes all methods declared in the pinned gotd v0.179.0 Telegram API schema, **layer 236**, without a method allowlist. The codec uses the same schema and generated binary objects as gotd. Constructors are nested values, not standalone RPC methods.

API coverage does not guarantee Telegram will accept an operation for the current account. Account type, permissions, authorization state, prerequisites, DC selection and Telegram limits still apply. The server maintains a user session. The separate MTProto transport/authentication schema and higher-level workflows such as calculating SRP proofs from a plain password are outside this interface.

## Discover and call

1. Find methods and constructors with `raw_search`, for example `{"query":"payments.getStar"}`. Paginate with `limit` and `skip`.
2. Inspect `raw_describe {"method":"messages.sendMessage"}`. It returns fields, optional flag groups, result type, layer and method count. `callable:true` identifies a method. Describe nested constructors too.
3. Call `raw_call` with the method name and fields in `params`. Supply every required field; omit absent optional fields. Unknown fields and incompatible constructors fail before the network call.

```json
{
  "method": "messages.sendMessage",
  "params": {
    "peer": {"_": "$target"},
    "message": "/start",
    "random_id": "9007199254740993",
    "entities": []
  }
}
```

Generate a fresh signed 64-bit `random_id` for each new send, retaining it when reconciling the same operation. A timeout does not prove a write failed. Inspect history and updates before sending again. The dispatcher does not automatically replay a tool call.

## JSON encoding

| TL type | JSON representation |
| --- | --- |
| `int` | Signed 32-bit JSON integer |
| `long` | Signed 64-bit decimal **string**, also inside vectors and objects |
| `double` | Finite JSON number |
| `string` | JSON string |
| `Bool` | JSON boolean |
| `true` | Boolean flag; true enables its bit, false leaves it absent |
| `bytes` | Standard padded base64 string |
| `int128`, `int256` | Hex string of exactly 32 or 64 characters |
| `Vector<T>` | JSON array of values encoded as `T` |
| Object or class | Object with `_` naming a compatible TL constructor |
| Generic `!X` | Nested method object with `_` naming the method |

An explicit peer looks like `{"_":"inputPeerUser","user_id":"123456789","access_hash":"987654321012345678"}`. The local shorthand `{"_":"$target"}` resolves to the configured bot in an `InputPeer` or `InputUser` field. It does not change the configured target. Other recipients require compatible constructors with actual IDs and access hashes.

Flag words such as `flags` and `flags2` are derived automatically and cannot be supplied directly. An optional zero, empty string or empty vector still sets its bit. If payload fields share a bit, supply them all together. A `true` field sharing that bit is enabled automatically; an explicitly conflicting false is rejected. Omit absent optional fields instead of sending null. Duplicate keys inside nested objects are rejected.

Results use `_` for constructor names and TL field names. Longs remain decimal strings, bytes remain base64 and fixed-width integers remain hex. Result vectors are arrays and `Bool` results are booleans. Limits: nesting depth 32, input vectors 10,000 entries, top-level result vectors 10,000 entries, HTTP bodies 128 KiB and MCP output 2 MiB. Large raw upload parts may exceed the body limit; use named file tools for ordinary file transfers.

## Examples

Read the current user; the result is a vector:

```json
{
  "method": "users.getUsers",
  "params": {"id": [{"_": "inputUserSelf"}]}
}
```

Use a generic wrapper:

```json
{
  "method": "invokeWithoutUpdates",
  "params": {
    "query": {
      "_": "users.getUsers",
      "id": [{"_": "inputUserSelf"}]
    }
  }
}
```

Read history with all required fields:

```json
{
  "method": "messages.getHistory",
  "params": {
    "peer": {"_": "$target"},
    "offset_id": 0,
    "offset_date": 0,
    "add_offset": 0,
    "limit": 20,
    "max_id": 0,
    "min_id": 0,
    "hash": "0"
  }
}
```

## Scope and migration

Named tools remain bound to the configured private bot dialog. **Raw calls use explicit parameters and can access other dialogs or mutate the account**, including contacts, groups, channels, settings and payment state when permitted by Telegram. The bearer grants this full raw surface. Do not share it with clients intended to have only target-dialog access. `raw_call` is annotated as potentially destructive and not read-only; annotations are hints, not per-method authorization.

Only incoming new/edit messages from the configured bot enter the journal. Calling another dialog does not subscribe it to `get_updates`; query its state explicitly. Keep secret-bearing raw inputs and outputs, tokens, private data and session material out of logs and fixtures.

The previous seven-method dispatcher supplied the target and defaults implicitly. The universal dispatcher requires explicit required parameters: update old raw calls accordingly. Named tool arguments are unchanged. Description fields `call_params`/`peer_binding` are replaced by schema `fields`, `result_type`, `scope` and encoding instructions.

## Updating the schema

The embedded schema is copied from the pinned dependency's `_schema/telegram.tl` and retains its upstream source and layer header. No source checkout or schema fetch is needed at runtime. After updating gotd:

```sh
go generate ./internal/tljson
go test ./...
go test -race -p 1 ./...
go vet ./...
go build -o bin/tg-mcp ./cmd/mcp
```

The entire-schema test builds every method and constructor, includes optional fields and verifies binary round trips. Generic decoders are initialized with their nested query as required by gotd. Separate regressions cover zero-valued optionals, shared flags, int64 boundaries, invalid input, vectors, booleans and generic results. Codec tests execute no account mutations. Selected live calls were checked against the owner's test bot; see [verification evidence](mcp-verification.md).
