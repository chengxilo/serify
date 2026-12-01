# Serify Worker Examples

| Example | Read it to… | Size |
| --- | --- | --- |
| [`hello/`](hello/) | **Start here.** See what a worker is: one type, one format, Go/Python/Rust. | ~50 lines per language |
| [`appdata/`](appdata/) | Look up how a schema feature (`list`, `map`, `sum`, `int128`, …) is written in your language. | 7 types × 9 languages |
| [`taskstore/`](taskstore/) | See serify on a real project: a Go CRUD server and eight clients that must agree with it byte for byte. | a runnable program |
| [`audit/`](audit/) | See what `serify run --audit` finds that byte comparison cannot. | one type, three codecs |
| [`ssz/`](ssz/) | See a real format held to its spec: Ethereum consensus types in SSZ, against bytes computed by hand. | 3 types, Go and Rust |

`hello` is a tutorial and `appdata` is a reference: its cases exist to cover
every corner of the schema language, every scalar width and the boundary values
of each, not to tell a story. `taskstore` is the story. The rest of this file
describes `appdata`.

## Finding a feature in `appdata`

Each type's worker file is named after its test file: `order.serify` is tested
by `order.go`, `order.py`, `OrderRecord.java`, and so on. The types themselves
are declared in `cases/.serify`.

| You want to see… | Look at |
| --- | --- |
| scalars, `bytes`, `array<T,N>`, `optional<string>` | `customer` |
| a nested struct, `list<struct>`, `map<string,struct>`, `map<string,string>` | `customer` |
| a second format (`json`) beside `binary` | `customer` |
| `enum` | `order` (and `signals`) |
| `optional<struct>`, and a struct nested inside a struct | `order` (through `LineItem` → `Money`) |
| a type only ever nested, shared by several tested types | `Address`, `Money`, `LineItem` in `.serify` |
| `int128` | `ledger` |
| `uint128`, `optional<scalar>`, NaN and ±Inf floats | `telemetry` |
| `list<T>` for every scalar `T` | `signals` |
| `sum` (unit, scalar, `uint64` and struct payloads) | `notification` (its `Channel` is in `.serify`) |
| `int` and `bits`, laid out as SSZ's uint256, Bitlist and Bitvector | `stake` (Go, Rust, Java and Node only) |

## How a worker is laid out

Every worker is split the same way, so that the part you would actually write
for your own project is easy to tell apart from the part serify needs:

| File | What it is |
| --- | --- |
| `worker.*` (`main.go`) | The worker itself. It names the types it can handle and hands serify one serializer/deserializer pair per format. Nothing else. |
| one file per model (`ledger.*`, `signals.*`, …) | Stand-ins for the types an application already owns: the struct, its schema binding (a derive, tags, attributes or macros), and its byte layout. |
| `wire.*` | Byte-level primitives shared by those models, such as length prefixes. |

## Coverage

Every worker carries every model, with two exceptions: telemetry's NaN and
infinity cases are absent from elixir, because the BEAM has no NaN and no
infinity; and `stake` is in Go, Rust, Java and Node alone, the only libraries
that implement `int` and `bits` so far. A worker is only obliged to implement what it claims,
so those gaps are declared rather than hidden. See below.

Go is the `--ref` language and owns the byte layout every other worker has to
reproduce; the conventions are documented at the top of
[`appdata/go/wire.go`](appdata/go/wire.go).

The gaps blocks in [`appdata/cases/.serify`](appdata/cases/.serify) declare
both: two telemetry cases Elixir cannot represent (a BEAM float is always
finite, so no NaN or ±Inf), and `stake` in the five workers whose libraries
lack `int` and `bits`. The runner never sends a declared gap to its worker, and
it reads `GAP`. Any skip not declared in a gaps block fails the run.
