# Serify NDJSON Protocol

This document specifies the wire protocol between the `serify` CLI runner and
language worker subprocesses. A third-party library author can use this spec to
implement a worker in any language without referencing the Go source.

## Transport

The runner listens on a loopback TCP port, then starts the worker subprocess
with two environment variables:

| Variable | Value |
|----------|-------|
| `SERIFY_ADDR` | The `host:port` to connect to, e.g. `127.0.0.1:41233` |
| `SERIFY_TOKEN` | A random token that proves the connection is the worker's |

The worker connects to `SERIFY_ADDR` and sends `SERIFY_TOKEN` followed by a
newline as its first line. From then on the connection carries the protocol:
requests from the runner, responses from the worker, each a single **JSON object
terminated by a newline (`\n`)** — i.e.
[NDJSON](https://github.com/ndjson/ndjson-spec), in UTF-8. A worker started
without both variables set must fail at once rather than fall back to anything.

The protocol has a connection of its own so that nothing else the worker prints
can corrupt it. The worker's **stdout and stderr** are diagnostic output: the
runner collects both and quotes their last lines when a worker fails to start
or dies mid-run, but never parses them. Stdin carries nothing.

Each request waits for its response, so every message is one small write:
workers should set `TCP_NODELAY`, or Nagle's algorithm holds each response back
until the previous one is acknowledged.

The runner waits `--startup-timeout` seconds for the connection. A worker that
exits before connecting, never connects, or sends the wrong token fails to
start.

## Messages

### Ping (runner → worker)

The first message after startup, and the only one the runner sends before it
knows anything about the worker:

```json
{"op": "ping"}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `op` | string | yes | Must be `"ping"` |

Ping is a health check with a payload. It answers two questions at once: did the
process come up and speak the protocol, and is its worker library the same
revision as the runner?

Ping names no type and carries no schema, so it **binds nothing**. A serialize or
deserialize sent after only a ping must fail the same way it would before any
bind at all. Workers must not treat ping as a reason to change bound state.

### Ping response (worker → runner)

```json
{
  "op": "ping",
  "status": "OK",
  "protocol_version": 3,
  "domains": { "float64": "[finite]" }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `op` | string | yes | Must be `"ping"` |
| `status` | string | yes | Must be `"OK"` — a worker that can answer at all is healthy |
| `protocol_version` | integer | yes | The revision of this document the worker library implements |
| `domains` | object | yes | Scalar type → the refinement of it the library's native representation holds, written as in a `.serify` file (`"[finite]"`, `"[..9007199254740991]"`); `{}` when it holds every value of every type |
| `error` | string | no | Error message (when status is `"ERROR"`) |

`"SKIPPED"` is not a valid ping response: no type was named, so there is nothing
to skip.

`domains` names only the scalars a library cannot hold whole; a type it does not
name is held whole. Before any case runs, the runner checks every case value
against every worker's domains. A value outside them stops the run unless the
suite declares its case a gap for that language, and a declared case gap whose
values the library can hold stops it as well. Of the libraries in this
repository only Elixir's reports anything: a BEAM float has no NaN or infinity,
so it reports `[finite]` for each float type.

### Protocol version

`protocol_version` is a single integer, currently **3**, incremented on every
breaking change to the messages in this document. The runner requires an **exact
match** and refuses to start a worker that reports anything else:

```
Error: start rust worker: ping rust worker: protocol version mismatch:
  worker library speaks 2, this serify needs 3 — rebuild the worker
  against the current library
```

There is no version range and nothing to negotiate. The runner and every worker
library ship from the same repository, so a mismatch never means "an older peer
we should accommodate" — it means one side was built from stale sources, which is
a build problem to fix rather than a case to handle at runtime.

A worker does not report which *types* it implements. That question is answered
per (type, format) by the `"SKIPPED"` bind response below, where it is actually
needed and cannot drift out of date.

### Bind (runner → worker)

Sent before each group of cases for one (type, format). It declares the schema
and tells the worker which type and format to prepare for. Unlike ping, bind
always binds — that is the whole operation, and it happens once per group rather
than once per process, which is why it is not called init.

```json
{
  "op": "bind",
  "schema": {
    "type": "struct",
    "fields": [
      {
        "name": "field_name",
        "type": "uint64",
        "tags": {}
      }
    ]
  },
  "type": "user",
  "format": "binary",
  "audit": false
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `op` | string | yes | Must be `"bind"` |
| `schema` | object | yes | The type under test: a schema field with no `name`, of type `struct` for a record, or a `sum<…>` or an `enum<…>` |
| `type` | string | yes | Type name (e.g. `"user"`) — must be non-empty |
| `format` | string | yes | Format name (e.g. `"binary"`, `"json"`) — must be non-empty |
| `audit` | boolean | no | If true, enable unsafe-behaviour detection checks |
| `definitions` | object | no | Each recursive type the schema refers to as `ref<Name>`, by `Name`: a schema node of type `struct` or `sum<…>`. Absent when the schema refers to none |

The type under test is the schema itself, not a field of it, so a sum under test
needs no field around it: `{"type": "sum<silent, sms: string>", "variants": […]}`
binds a sum, and its cases' `data` is the sum's value.

Each schema field:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Field name; absent on the type under test |
| `type` | string | Type string (see [Type System](#type-system)) |
| `fields` | array | Nested schema for struct/list\<struct\>/map\<K,struct\> |
| `key` | object | The key's own schema node, for a map or an `omap` that travels as `[key, value]` entries; absent otherwise |
| `variants` | array | Arms of a `sum<...>`; absent for every other type |
| `tags` | object | Arbitrary metadata from the suite |

Each entry in `variants`:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Variant tag |
| `payload` | object | The payload's own schema field; **absent for a unit variant** |

The payload is a full schema field, so it nests: a struct payload carries its own
`fields`, and a worker decodes it by re-entering its normal field decoder.

### Bind response (worker → runner)

```json
{
  "op": "bind",
  "status": "OK"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `op` | string | yes | Must be `"bind"` |
| `status` | string | yes | `"OK"`, `"SKIPPED"`, `"UNSUPPORTED"`, or `"ERROR"` |
| `error` | string | no | Error message (when status is `"ERROR"`) |
| `reason` | string | no | Why the type was declined (when status is `"SKIPPED"`) |
| `kinds` | array | when `"UNSUPPORTED"` | The kinds in the schema the library does not implement, sorted |

#### Kinds a library does not implement

A schema field's kind is the name its `type` starts with: `uint64`, `list`,
`map`, `sum`, and so on, at any depth — a list's element, a map's key and value,
a struct's fields, a sum's payloads. Before anything else in a bind for a type
and format it has registered, a worker checks every kind in the schema against those its
library implements. If any is missing, it answers with all of them instead of
binding:

```json
{"op": "bind", "status": "UNSUPPORTED", "kinds": ["bits", "int"]}
```

This is how a kind arrives without a protocol bump: a library that has not
caught up says which kind it lacks, before a single case runs, instead of
failing every case with an error of its own. The runner checks that each kind
named is one the schema holds, and reports every case of the type as skipped
for those kinds. A skip fails the run unless the suite declares it, either for
the type (`type`, `format`, `serialize`, `deserialize`) or for each kind named:

```
gaps elixir {
  kind int: "no big integers in this library yet"
}
```

The shared vectors hold libraries to this: `lib/vectors/kinds.json` lists
schemas and the kinds no library implements in each, and
`lib/vectors/partial/vectors.json` holds round-trip vectors of kinds only some
implement, which a library runs once it lists their kinds.

`SKIPPED` stays the answer for a type or format the worker has not registered.

**Strictness:** The runner requires a non-empty `type` AND `format` in the bind
request; either being empty is a fatal error. A worker never uses bind to report
anything about itself.

### Serialize (runner → worker)

```json
{
  "id": "user/binary/basic",
  "op": "serialize",
  "data": {
    "user_id": "42",
    "score": "00000000",
    "active": true,
    "metadata": "deadbeef"
  }
}
```

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Test identifier (globally unique: `type/format/case`) |
| `op` | string | Must be `"serialize"` |
| `data` | any | The encoded value of the type under test: a record's fields as an object, every field present (an option without a value is `{"none": null}`), a sum's or an enum's value as its one-key object (see [Data Encoding](#data-encoding)). A library fails on a field missing from it, on one the schema does not name, and on one its reply would leave out |

### Serialize response (worker → runner)

```json
{
  "id": "user/binary/basic",
  "op": "serialize",
  "status": "OK",
  "hex": "010000002a0000000000000000000000",
  "audit": {
    "mutations": ["score"],
    "output_zero_copy_fields": ["metadata"],
    "stable": false
  }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `id` | string | yes | Must match the request `id` |
| `op` | string | yes | Must be `"serialize"` |
| `status` | string | yes | `"OK"`, `"ERROR"`, or `"SKIPPED"` |
| `hex` | string | no | Serialized bytes as hex (when OK) |
| `error` | string | no | Error message (when ERROR) |
| `reason` | string | no | Skip reason (when SKIPPED) |
| `audit` | object | no | Audit findings (only when `--audit` is active) |

### Deserialize (runner → worker)

```json
{
  "id": "user/binary/basic",
  "op": "deserialize",
  "hex": "010000002a0000000000000000000000"
}
```

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Test identifier |
| `op` | string | Must be `"deserialize"` |
| `hex` | string | Hex-encoded bytes to deserialize: the reference worker's output, or a case's own bytes |

### Deserialize response (worker → runner)

```json
{
  "id": "user/binary/basic",
  "op": "deserialize",
  "status": "OK",
  "data": {
    "user_id": "42",
    "score": "00000000",
    "active": true,
    "metadata": "deadbeef"
  },
  "audit": {
    "input_mutated": true,
    "deser_stable": false,
    "zero_copy_fields": ["metadata"]
  }
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `id` | string | yes | Must match the request `id` |
| `op` | string | yes | Must be `"deserialize"` |
| `status` | string | yes | `"OK"`, `"ERROR"`, or `"SKIPPED"` |
| `data` | any | no | The decoded value, encoded as in the request (when OK) |
| `audit` | object | no | Audit findings (only when `--audit` is active) |

### Exit (runner → worker)

```json
{"op": "exit"}
```

The worker should terminate cleanly. The runner closes the connection after
sending this message, so a worker that reads end-of-stream should exit too. No
response is expected.

## Status codes

| Status | Meaning |
|--------|---------|
| `OK` | Operation completed successfully |
| `ERROR` | Operation failed (serialization/deserialization error) |
| `SKIPPED` | Operation skipped (e.g. unsupported format, or direction not registered when a format supports only serialize or only deserialize) |
| `UNSUPPORTED` | Bind only: the schema holds kinds the library does not implement, named in `kinds` |

## Audit report

When the `--audit` flag is set, the runner passes `"audit": true` in the bind
message. The worker should enable unsafe-behaviour detection and populate the
`audit` field in serialize/deserialize responses.

Six detections are defined, three per direction. **The `audit` object is not the
same shape in both directions** — a serialize response carries the first four
keys, a deserialize response the last four:

| Direction | Key | Type | Detection | How |
|-----------|-----|------|-----------|-----|
| serialize | `mutations` | array | Serializer mutated the input it was given | Snapshot the FieldMap before, compare after |
| serialize | `output_zero_copy_fields` | array | The returned bytes alias model fields | XOR-flip the returned buffer, re-extract the model, compare |
| serialize | `stable` | boolean | Serializer returns different bytes on a repeat call | Call twice, compare hex |
| serialize | `stable_error` | string | The repeat call failed outright; set with `stable: false` | The error the repeat call raised |
| deserialize | `input_mutated` | boolean | Deserializer modified the raw input bytes | Snapshot the buffer before, compare after |
| deserialize | `deser_stable` | boolean | Deserializer returns a different value on a repeat call | Re-deserialize from a fresh clone, diff FieldMaps |
| deserialize | `deser_stable_error` | string | The repeat call failed outright; set with `deser_stable: false` | The error the repeat call raised |
| deserialize | `zero_copy_fields` | array | Decoded fields alias the input buffer | XOR-flip the buffer, check which fields change |

Every key is optional and **only a finding is reported**: omit the array when it
is empty, and omit `stable`/`deser_stable`/`input_mutated` unless the unsafe
value (`false`, `false`, `true`) applies. An `audit` object with nothing to say
is empty.

Only the worker's own serializer or deserializer is guarded on the repeat call.
An error there is the finding, and its message travels in `stable_error` or
`deser_stable_error`. A failure in the library's own comparison is not a finding:
it fails the request like any other error.

Order matters within a direction. The zero-copy probe destroys the buffer it
tests, so run it last, and take the stability re-call from a pristine clone
rather than from the buffer a previous probe (or the worker itself) may have
corrupted.

Output zero-copy is the one detection a language may legitimately not implement:
it needs a memory model in which a model field can mutably alias the output
buffer. C++, Elixir and PHP cannot express that, and omit the key.

Audit findings are **warnings, not errors** — they appear in the report as
`WARN` and do not cause a non-zero exit.

## Data encoding

Test data values travel through the wire in encoded form to avoid JSON number
precision loss. Workers must decode these representations before applying their
own byte encoding.

| Type kind | Wire encoding | Example |
|-----------|---------------|---------|
| `uint8`–`uint32`, `int8`–`int32` | JSON number (native) | `42` |
| `uint64`, `int64`, `uint128`, `int128`, `int` | Decimal string; `int` of any size | `"18446744073709551615"` |
| `float32`, `float64` | IEEE 754 little-endian hex | `"0000803f"` (1.0f) |
| `bool` | JSON boolean | `true` |
| `string` | JSON string | `"hello"` |
| `bytes` | Hex string | `"deadbeef"` |
| `bits` | String of `0` and `1`, one character a bit | `"101100000001"` |
| `optional<T>` | Single-key object, as the sum `none \| some(T)`: `{"none": null}`, or `{"some": encoded T}`; so an `optional<optional<T>>` nests, and some(none) is `{"some": {"none": null}}` | `{"some": "42"}`, `{"none": null}` |
| `list<T>` | JSON array of encoded `T`; `T` may be any scalar or `struct` | `["42", "43"]` |
| `array<T,N>` | JSON array of encoded `T`, length N | `[1, 2, 3, 4]` |
| `map<K,V>`, `K` a scalar or an enum | JSON object with encoded values | `{"a": "42"}` |
| `map<K,V>`, any other `K` | JSON array of `[encoded key, encoded value]` entries, in no particular order | `[[{"x": 1}, "a"]]` |
| `omap<K,V>` | JSON array of `[encoded key, encoded value]` entries; their order is part of the value | `[["z", 1], ["a", 2]]` |
| `set<T>`, `bag<T>` | JSON array of encoded `T`; their order is not part of the value | `[3, 1, 2]` |
| `float16`, `bfloat16` | IEEE-754 binary16 / bfloat16, little-endian hex; a case value rounds to the nearest, ties to even | `"003c"` (1.0) |
| `ref<Name>` | Encoded as the definition `Name` | |
| `struct` | JSON object with encoded fields | `{"street": "Main", "zip": 12345}` |
| `enum<a,b,c>` | Single-key object `{arm: null}`, as a sum's unit variant; as a map key, the arm's name | `{"b": null}` |
| `sum<a, b: T>` | Single-key object `{tag: encoded payload}`; `null` payload for a unit variant | `{"b": "42"}`, `{"a": null}` |

### Key gotchas

- **64/128-bit integers**: JSON numbers lose precision beyond 2^53. Always
  encode as decimal strings on the wire, parse them into native integers in the
  worker, and use native integer types in the byte format. The runner receives
  decoded data back from workers via JSON, so values that arrive as `float64`
  after the JSON round-trip are compared with go-cmp against the original
  encoded values (strings).

- **Floats**: The wire uses IEEE 754 little-endian hex to avoid any
  decimal↔binary rounding. Workers should parse the hex into native `f32`/`f64`.

- **Bytes**: Encoded as hex. Common mistake: storing bytes in the wire format
  without hex-decoding first.

## Comparison oracles

How a worker's serialize output is judged is declared per **(type, format)**, in
the `formats:` line of the type's test. Declaring it is **mandatory** — there is no
default, because the choice decides whether a disagreement between two workers
is a failure or is allowed wire freedom, and that is not something a file should
pick silently.

```
test Customer {
  formats: binary(semantic)    // holds a map<K,V>, so entry order is free
}

test Ledger {
  formats: binary(bytes)       // no map; byte parity across all nine languages
}
```

Note that both tests name `binary` and resolve it differently. The oracle is a
property of the *pair*, not of the format name: one type holding a map wants
`semantic` for a format that a map-free sibling needs on `bytes`, so a format
declaration carries no oracle.

The suite's `.serify` declares the formats every test picks from, and the
reference:

```
suite { reference: go }
format binary
format json
```

| Oracle | How the verdict is reached | Use it for |
|--------|----------------------------|------------|
| `bytes` | The worker's serialized bytes are compared **byte-for-byte** against the reference worker's. | Canonical/deterministic formats, where the exact wire layout is the contract (a wire protocol whose bytes are hashed, signed, framed, or stored). |
| `semantic` | The reference worker **deserializes the worker's bytes** and the decoded value is compared to the expected case data (order-insensitive for maps). | Non-canonical formats whose serialization is deliberately unordered (e.g. protobuf: map-entry and field order unspecified), where byte comparison would raise false positives. |

Under `semantic`, the two directions together give full conformance: the reference
decodes each worker's output (checks the worker's **serializer**), and each worker
decodes the reference's output (checks its **deserializer** — the deserialize round
below). No byte equality is required.

A case with an `expect` block for the format brings bytes of its own
([spec/expected-bytes.md](spec/expected-bytes.md)): every worker decodes them
instead of the reference's, and under `bytes` every worker, the reference
included, is compared against them instead of against the reference.

A case with a `reject` block instead brings bytes that no decoder may accept.
They arrive as an ordinary deserialize request, and the worker passes by
answering `ERROR`. A worker library must therefore turn a decoder's error or
exception into an `ERROR` response and keep serving: exiting or hanging fails
the case.

### Maps: the format decides, not serify

A `map<K,V>` is unordered, so entry order is a property of the **format**, and
the oracle in the `formats:` line is where the format says which it is. Both are
first-class:

| The format is… | Declare | The worker |
|----------------|---------|-----------|
| canonical over maps — its spec fixes entry order | `name(bytes)` | sorts, explicitly, and every worker agrees byte-for-byte |
| not canonical — entry order is free | `name(semantic)` | emits its own map's order and never sorts |

`examples/appdata` uses both: `ledger`'s `binary` is canonical (`bytes`), while
`customer` and `order` hold maps and leave their order free (`semantic`). The
verdicts themselves — bytes that differ but decode alike fail under `bytes` and
pass under `semantic` — are pinned by the runner's own tests in `internal/orch`.

**serify no longer imposes a collation.** It used to: the `bytes` oracle
demanded *ascending by the key's UTF-8 bytes* for every map, everywhere. That
made `map<K,V>` the one type whose serialization required implementing an order
the language's own map does not have. In UTF-16 languages (JavaScript, Java, C#)
the native string comparator is *wrong* for it — it orders by UTF-16 code unit,
placing astral-plane keys (≥ U+10000) before keys in U+E000–U+FFFF, the reverse
of UTF-8 order — so each of those workers grew a hand-written `byteCompare` that
existed for no other reason.

If you do declare `bytes` over a map, sort on the key's **UTF-8 bytes**, not the
language's default string comparator, for exactly that reason. And do not reach
for an ordered container to get it for free: the C++ library held map values in
a `std::map` for years purely because the old rule made that convenient, which
left it satisfying a contract it had never actually implemented. It is a
`std::unordered_map` now, and its canonical formats sort in the open.

## Type system

The canonical type names used in the `type` field of schema entries:

| Category | Names |
|----------|-------|
| Unsigned ints | `uint8`, `uint16`, `uint32`, `uint64`, `uint128` |
| Signed ints | `int8`, `int16`, `int32`, `int64`, `int128` |
| Floats | `float32`, `float64`, `float16`, `bfloat16` |
| Other scalars | `bool`, `string`, `bytes` |
| Unbounded | `int` (an integer of any size), `bits` (a sequence of bits of any length) |
| Compound | `optional<T>`, `list<T>`, `array<T,N>`, `map<K,V>`, `struct`, `set<T>`, `bag<T>`, `omap<K,V>` |
| Recursion | `ref<Name>`: a recursive type's use inside its own definition, which the bind message's `definitions` hold |

Every library implements every kind above. A kind added later arrives one
library at a time, and a library that lacks it answers a bind holding it
`UNSUPPORTED`.
| Enum | `enum<a,b,c>` — self-describing variant list; the variant name travels as a string, and a worker can derive an ordinal for its byte layout from the declared order |
| Sum | `sum<a, b: T, c: U>` — a tagged union: a value is *exactly one* variant, its tag plus a typed payload |

These are **wire** spellings: what a bind schema carries. A suite declares its
types in `.serify` files instead (see "Case definition syntax" in the README,
and `docs/spec/idl.md`), and the runner lowers each declaration to the forms
above, so a worker library only ever sees these:

| Declared | On the wire |
|----------|-------------|
| a record, `type Point = { x: int32, y: int32 }` | `struct`, its fields inlined at every use |
| a sum whose arms all carry nothing, `type Status = idle \| busy` | `enum<idle,busy>` |
| any other sum, `type Shape = dot \| circle(float64)` | `sum<dot, circle: float64>` |
| `list<T>[N]` | `array<T,N>` |
| `option<T>` | `optional<T>` |
| an alias, `type Pct = uint8[0..100]` | what it names (`uint8`) |

The declared names do not travel, except that a tested type's snake_case name
is the bind message's `type`. Refinements (`[0..100]`) are checked by the
runner against case data and are not sent either.

### `enum` vs `sum`

`sum` is the type-theory name for a **sum type** (a.k.a. tagged union or
coproduct); each of its arms is a **variant**, and a variant's discriminant is
its **tag**. The pick between the two constructs is by whether the variants
carry data:

- **`enum<a,b,c>`** — named constants, no payload: the sum a `.serify` sum
  lowers to when no arm carries anything. On the wire it travels as a sum's
  unit variant does, `{"b": null}`, but a library hands it to your code as *just
  a name*. Model it as a string (or a native enum that maps to its name).
- **`sum<a, b: T>`** — a tagged union whose variants carry typed payloads.

This mirrors the *decision* Protocol Buffers makes with `enum` vs `oneof`, but
serify's `sum` is a genuine sum type, not protobuf's `oneof` (see the
differences below).

Use `sum` whenever a variant has data. Do **not** model a sum type as an
`enum` tag plus separate flat payload fields: every inactive field then has to
be filled with a default on the deserialize round-trip, and nothing stops a case
from setting a payload that does not belong to the declared tag. A `sum`
carries exactly one variant, so both problems disappear.

`sum` is a sum-of-products — a variant's payload is any single type, so arity
needs no special syntax:

| Variant arity | Wire spelling | Declared as |
|---------------|---------------|-------------|
| 0 (unit) | `balanced` | `balanced` |
| 1 | `partition_id: uint32` | `partition_id(uint32)` |
| N | `configured: struct` | `configured(Config)` (payload is a record holding the N fields) |

Two deliberate differences from protobuf's `oneof`: unit variants are allowed,
where protobuf requires every arm to have a type; and a serify `sum` carries
**exactly one** variant, where a protobuf `oneof` also has a "none set" state. A
case value that names zero arms (or two) is a load error, not a default.
(protobuf's `oneof` is also a field-grouping within a message, not a reusable
named type — a serify `sum` is a first-class type you declare once and reference
by name.)

### `sum` and your own types

Every library maps a `sum` onto whatever sum type the language already has, so
in seven of the nine there is nothing to declare beyond the type itself:

| Language | Sum type | What you write |
|----------|----------|----------------|
| Rust | `enum` | nothing — `#[derive(SerifyModel)]` covers it |
| Java | `sealed interface` + records | nothing — `permits` names the arms |
| Python | union of dataclasses (`A \| B`) | nothing — the annotation names the arms |
| PHP | property union type (`A\|B`) | nothing — the declaration names the arms |
| C# | `abstract record` + nested sealed records | nothing — the nested types are the arms |
| Elixir | tagged tuple (`{:sms, v}`) | nothing — the tag is in the data |
| C++ | `std::variant` | `SERIFY_SUM(T, "a", "b")` — C++ has no reflection, so only the *names* are missing |
| Node/TS | (erased at runtime) | `@Serify.sum([A, B])` — the union type does not survive compilation |
| Go | interface | a `serify.Converter` — Go cannot enumerate an interface's implementations |

An arm's tag is its type name in snake_case (`Sms` → `sms`), and its payload
follows the arity rule above: no fields is a unit variant, one field is that
value, N fields is a struct. The **tag ordinal is not on the wire** — only the
name is — so each worker is free to choose its own byte encoding for the tag.

All libraries use these canonical names internally for type negotiation. Aliases
(`float`→`float32`, `double`→`float64`, `boolean`→`bool`) are normalized at
case-file parse time.

## Rebinding

The runner may re-send `bind` at any time to switch the worker to a different
type or format, without restarting the process. After rebinding, the worker's
serialize/deserialize handlers must operate on the new type/format.

A worker that does not implement the requested (type, format) answers
`"SKIPPED"` and clears its bindings, optionally with a `reason`. That is a
declaration, not a failure: the runner records the skip for that group and keeps
the worker for the rest of the run. Startup never sees this, because it uses ping
rather than a throwaway bind.

This is the only place a worker says anything about what it supports, and it says
it about exactly the (type, format) in hand. There is no standing capability list
to keep in sync.

## Response matching

Every response **MUST** echo the `op` it is answering, and — for `serialize` and
`deserialize` — the request's `id`. This holds for `ERROR` and `SKIPPED`
responses too, not just successful ones. The runner validates both and kills the
worker on either mismatch: a desynchronized stream is unrecoverable.

Both fields are load-bearing, for different reasons:

- `id` is what distinguishes one case from another.
- `op` is what distinguishes the two *directions* of the same case. A case's
  serialize and deserialize rounds share one `id`, so `id` alone cannot tell a
  serialize response from a deserialize response. Without the `op` check, a
  stale serialize response consumed as the answer to a deserialize request would
  match on `id`, arrive with `hex` where `data` was expected, and be reported as
  a data mismatch — a transport fault disguised as a conformance failure.

`ping` and `bind` carry no `id` at all, so for them `op` is the only correlation
there is.

A worker answers every line, even one it cannot use: an unknown `op` gets an
`ERROR` response echoing that `op` and `id`, and a line that is not JSON gets an
`ERROR` response with an empty `op`. A dropped request would leave the runner
waiting out its timeout; an answer it did not expect fails the run at once.
