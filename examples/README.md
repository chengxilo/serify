# Serify Worker Examples

| Example | Read it to… | Size |
| --- | --- | --- |
| [`hello/`](hello/) | **Start here.** See what a worker is: one type, one format, Go/Python/Rust. | ~50 lines per language |
| [`appdata/`](appdata/) | Look up how a schema feature (`list`, `map`, `sum`, `int128`, …) is written in your language. | 6 types × 9 languages |
| [`taskstore/`](taskstore/) | See serify on a real project: a Go CRUD server and eight clients that must agree with it byte for byte. | a runnable program |
| [`audit/`](audit/) | See what `serify run --audit` finds that byte comparison cannot. | one type, three codecs |

`hello` is a tutorial and `appdata` is a reference: its cases exist to cover
every corner of the schema language, every scalar width and the boundary values
of each, not to tell a story. `taskstore` is the story. The rest of this file
describes `appdata`.

## Finding a feature in `appdata`

Each type's worker file is named after its case file: `order.go`, `order.py`,
`OrderRecord.java`, and so on.

| You want to see… | Look at |
| --- | --- |
| scalars, `bytes`, `array<T,N>`, `optional<string>` | `customer` |
| a nested struct, `list<struct>`, `map<string,struct>`, `map<string,string>` | `customer` |
| a second format (`json`) beside `binary` | `customer` |
| `enum` | `order` (and `signals`) |
| `optional<struct>`, and a struct nested inside a struct | `order` (through `LineItem` → `Money`) |
| a type only ever nested, shared by several tested types | `Address`, `Money`, `LineItem` in `appdata.serify` |
| `int128` | `ledger` |
| `uint128`, `optional<scalar>`, NaN and ±Inf floats | `telemetry` |
| `list<T>` for every scalar `T` | `signals` |
| `sum` (unit, scalar, `uint64` and struct payloads) | `notification` (its `Channel` is in `appdata.serify`) |

## How a worker is laid out

Every worker is split the same way, so that the part you would actually write
for your own project is easy to tell apart from the part serify needs:

| File | What it is |
| --- | --- |
| `worker.*` (`main.go`) | The worker itself. It names the types it can handle and hands serify one serializer/deserializer pair per format. Nothing else. |
| one file per model (`ledger.*`, `signals.*`, …) | Stand-ins for the types an application already owns: the struct, its schema binding (a derive, tags, attributes or macros), and its byte layout. |
| `wire.*` | Byte-level primitives shared by those models, such as length prefixes. |

## Coverage

Every worker carries every model, with one exception: `telemetry` is absent from
elixir, because the BEAM has no NaN and no infinity and telemetry's float cases
carry both. A worker is only obliged to implement what it claims, so that gap is
declared rather than hidden. See below.

Go is the `--ref` language and owns the byte layout every other worker has to
reproduce; the conventions are documented at the top of
[`appdata/go/wire.go`](appdata/go/wire.go).

A type a worker does not register is reported to the runner as SKIPPED rather
than silently passing, so a partial worker is honest about what it covers. A SKIP
does not change the exit code, though, so the one remaining gap is declared in
[`appdata/cases/expected_skips/`](appdata/cases/expected_skips/): any skip that
is *not* declared there fails the run under `--expect-skips`.
