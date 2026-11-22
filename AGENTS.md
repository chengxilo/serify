# AGENTS.md

Guidance for coding agents working in this repository. `CLAUDE.md` is a one-line pointer here; keep the content in this file. User-facing material (per-language binding examples, the `.serify` syntax) lives in `README.md`; the wire protocol in `docs/protocol.md`.

## What this is

serify is a cross-language serialization conformance harness. A suite declares types and test cases once; each target language ships a small **worker** that serializes/deserializes the data, and the `serify` CLI drives every worker through the same cases and compares output **byte-for-byte**. The schema/field mapping is shared; each worker owns its byte layout.

## Layout

**The runner** — the `serify` CLI (Go). `cmd/serify/` (cobra: `run`, `validate`, `table`) → `internal/`:
- `idl` — parses and checks the `.serify` type language (`docs/spec/idl.md`). Implements what today's protocol can carry and rejects every other construct by name.
- `conf` — loads a suite: lowers types to wire types (`schema.go`), decodes each `test` block's values against the tested type (`casedata.go`), collects `gaps`/`known_failures` (`gaps.go`), reads `worker.yaml`.
- `builder` — detects worker language, resolves build/run commands, builds. The build always runs (unless `--no-build`); each toolchain is already incremental, so serify keeps no cache of its own.
- `worker` (one subprocess + NDJSON handshake), `proto` (wire format, `EncodeData`), `orch` (runs rounds concurrently, compares), `report` (result model + renderers), `cmp` (hex and data diffs).

**The worker libraries** — `lib/go/serify` (package `serify`, same module as the CLI; Thrift-style path so the last element equals the package name), `lib/rust/serify` + `lib/rust/derive` (`#[derive(SerifyModel)]`), and `lib/<lang>/` for python/node/csharp/cpp/elixir/java/php.

**`lib/vectors/`** — wire-form round-trip vectors (`vectors.json`, generated from its `.serify`) that every library's unit tests decode and re-encode; `TestVectorsMatchTheRunner` in `internal/orch` keeps the JSON in step with what the runner sends (`SERIFY_UPDATE_VECTORS=1` rewrites it). A round trip cannot see a value passed through unconverted (float hex handed to the worker as-is round-trips fine), so checks on the decoded value stay in each library's own tests.

**Examples**
- `examples/appdata/` — the shared conformance suite (`cases/`, one `<type>.serify` per tested type) and nine reference workers, checked by `examples/appdata/test/`. Every worker implements every type; each type guards something specific:
  - `notification` — the `sum` type.
  - `signals` — `list<T>`/`list<T>[N]` over every scalar allowed as an element; three libraries once failed *silently* on element types they did not handle.
  - `telemetry` — the only `option<scalar>`, `uint128` and NaN/Inf cases. Elixir declares `float_nan`/`float_inf` in the `gaps elixir` block of `cases/.serify` (BEAM floats are always finite) — the suite's only gaps.
  - `customer` — the only `json` format and nested structs.
  - `order` — the only mix of `enum`, `list<struct>`, `map<string,struct>`, `option<struct>`, and struct-in-struct.
- `examples/hello/` — the README quick start: one type, one format, Go/Python/Rust workers of ~50 lines. Keep it that small; features belong in `appdata`.
- `examples/taskstore/` — a small TCP CRUD server in Go; all nine languages ship a codec, a conformance worker and a socket client. The Go conformance worker registers the **server's own** `MarshalBinary`, so followers are checked against the bytes the server actually writes. `test/` runs the suite plus an end-to-end run against the real server (the only thing that notices the server being rewired to a private encoder). Every format uses the `bytes` oracle.
  - `Task` is `TaskItem` everywhere: it collides with Elixir's `Task` (breaks `mix`) and C#'s `System.Threading.Tasks.Task`.
  - Only Go and Python codecs can avoid depending on serify; Rust's escape hatch is `default-features = false`.
  - Elixir's sum payload arrives as a plain field map (the binding cannot know the payload's module); the codec converts with the model's `to_field_map`/`from_field_map`.
- `examples/audit/` — the user-facing demo of `--audit`: one byte layout, three formats (`safe` copies, `fast` aliases the input, `handoff` scrubs the payload after writing). All pass conformance; `--audit` reports zero-copy on `fast` and mutation (plus instability in Go) on `handoff`.
  - `handoff` must **scrub** (`clear(f.Payload)`), not reassign `nil`: only the scrub is also unstable, because the stability re-call rebuilds the model from the shared FieldMap. Reassigning drops 12 findings to 10. Do not "simplify" it.
  - Rust's `handoff` uses `PooledFrame` with a `RefCell<Vec<u8>>` (`#[serify(with = "pooled_bytes")]`). Never replace it with an `unsafe` `&`→`&mut` cast: that write is UB and release builds drop it.
  - `empty`/`no_payload` are quiet by design — a finding depends on the data. Don't "fix" them.
- Rust workers outside the main workspace (`examples/hello/rust`, `examples/audit/rust`, `examples/taskstore/rust`, `test/cases/wrong/rust`) are standalone crates with an empty `[workspace]` so their `worker` binaries don't collide.
- There is no `serify init`; new workers start by copying an `examples/hello/<lang>` worker (inside `examples/hello/`, so `../../../lib/<lang>` resolves).

## Conventions

- **License headers:** every source file starts with `Copyright 2026 Chengxi Luo` and `SPDX-License-Identifier: Apache-2.0` in its comment syntax — not the full boilerplate.
- **Go and Rust are the reference implementations.** Change protocol/library behavior there first, then propagate. All nine libraries are at parity (audit, `map`, `sum`, FieldMap types, model path).
- **Published 0.x API.** Breaking changes are allowed but must ride a release. No compatibility shims.
- **No fallback code. Fail fast** to prevent hiding broken functionality.
- Go code follows the [Google Go Style Guide](https://google.github.io/styleguide/go/).
- The Go tree is `gofmt`-clean (CI checks `gofmt -l .`). Non-Go example workers are hand-aligned and deliberately outside any formatter.
- **No Unrequested Fallbacks**: Never implement fallback logic, dummy data, mock returns, or empty `try/except`/`try/catch` blocks unless explicitly requested.
- **Fail Fast**: If a required parameter, environment variable, or dependency is missing, throw an immediate, descriptive error rather than masking it with a default value.
- **Direct Implementation**: Write the direct, primary path first. Do not hedge against edge cases that were not specified in the task.

## Comments

Write self-explanatory code instead of comments. Use clear, descriptive names
and structure code so its intent is obvious.

**Never write comments that:**
- Restate what the code does (`// increment counter`, `// loop through users`)
- Describe your changes or the history of the code (`// added validation`,
  `// fixed bug`, `// updated to use new API`). That belongs in commit
  messages.

**A comment is allowed only when it explains *why* and the code can't
express it:**
- A non-obvious workaround (link the issue or bug when possible)
- A business rule or external constraint that isn't visible in the code
- A complex algorithm that can't be simplified further

If you're tempted to explain *what* the code does, rename or extract a
function instead. Limit such refactors to code you're already changing.

## How a run works

- A suite is a directory of `.serify` files in one scope, no imports; the file named `.serify` holds the `suite` block. Files declare types, `format`s, `test` blocks (a formats line + cases), `gaps` and `known_failures`.
- A type's wire name is its declared name in snake_case (`LineItem` → `line_item`). Refinements ride on `FieldType.Refine`, for the loader only.
- Case values are parsed untyped (`idl.Value`) and decoded **against** the type (`casedata.go`). Integers are exact via `big.Int` (decimal, hex, `2^64-1`, quoted or bare). Loading rejects unknown fields, bad enum variants, floats in integer fields, out-of-range values, `null` outside `option<T>`, shape mismatches and refinement violations — all with file:line:col. Map keys are scalar or enum and travel as text.
- A case may be `base with { … }` (an earlier case with whole fields replaced, resolved in the parser) and carry `expect <format> { … }` blocks (`internal/idl/expect.go`; the lexer hands the body over raw, since bare hex is no token). Case bytes replace the reference's bytes as the input every worker decodes and, under the `bytes` oracle, as the output every worker — the reference included — must produce.
- The runner iterates **type × format**: rebind every worker, then per case serialize on all → compare against the reference → deserialize the reference bytes everywhere → compare data. `--full-matrix` adds N×N cross-deserialize. Test id is `type/format/case`.
- **Test data travels encoded**: 64/128-bit ints → decimal strings, floats → IEEE-754 LE hex, `bytes` → hex. Keep runner encode and library decode in lockstep when adding types.
- Language is **auto-detected** from markers (`go.mod`/`*.go`, `Cargo.toml`, `pom.xml`, `mix.exs`, `*.csproj`, `package.json`, `*.py`, `*.cpp`, `composer.json`/`*.php`). Defaults live in `internal/builder/defaults.go`; an optional `worker.yaml` overrides `build:`/`run:` only.
- **Output is one data layer, two views.** `Report.Records()` is the single source of truth; `WriteCSV`/`ReadCSV` and `RenderTable` (lipgloss — not tablewriter) are views of it. `serify table <csv>` re-renders a saved run.

## Strictness rules

- A suite is `.serify` files only — no YAML, no generated JSON Schema. Editor support is the TextMate grammar in `editors/vscode/`. Two `test` blocks for one type is a load error.
- A test with cases needs a `formats:` line; each format is declared with `format` and names its oracle (`bytes` = canonical, the worker sorts maps; `semantic` = map order is free; see `docs/protocol.md` § Maps).
- **The IDL rejects what the protocol cannot carry, by name, at load** (recursive types, `int`, `set`/`bag`/`omap`, `float16`/`bits`, tuples, non-scalar map keys, `option<option<T>>`, empty records, `nfc`). Lifting one is a protocol change in all nine libraries. Prelude names (`Instant`, `Decimal`, `Dyn`, …) are reserved.
- A sum is declared with `|`: arms that all carry nothing lower to `enum<…>`, otherwise `sum<…>` (wire spellings only). As a field it *is* the field's type; as the type under test it travels under the single key `value` (`sumValueKey`), which the bindings hardcode too.
- `bind` requires non-empty `type` and `format`, on both sides — never re-add auto-selection.
- Startup is `ping`; `protocol_version` must match `protocol.ProtocolVersion` exactly — bump it on any breaking wire change. Workers report no capability list; support is answered per (type, format) by a `SKIPPED` bind (a hardcoded list drifted before).
- **Any skip not declared in a `gaps` block fails the run** — a column of SKIP would otherwise read like a pass. Exception: a `fault` format (audit fixtures only) may be plain-SKIPped by a language that cannot commit the fault.
- JSON byte parity needs care (`[]byte`→base64, trailing `.0` on floats); see `examples/appdata/rust/src/customer.rs`.

## Model bindings

Each library maps native types to a FieldMap idiomatically: Go struct tags, Rust derive, Python `@serify_model` on dataclasses, Node `@Serify.Model`/`@Serify.field` (`experimentalDecorators`), C# `[SerifyModel]`/`[SerifyField]`, Java `@SerifyModel`/`@SerifyField`, C++ `SERIFY_TO`/`SERIFY_FROM` macros (view kinds `string_view`/`bytes_view`/`list_string_view` store copies), Elixir `use WorkerLib.Serify.Model`, PHP `#[SerifyModel]`/`#[SerifyField]`. Examples are in `README.md`.

**`sum`** binds onto the language's own sum type (Rust enum, Java sealed interface, Python union, PHP union, C# abstract record, Elixir tagged tuple) with nothing declared. C++ (`SERIFY_SUM`), Node (`@Serify.sum`) and Go (`serify.Converter`) must declare arms. Shared arity rule: 0 fields → unit, 1 field → the value is the payload, N → a struct; tags are the arm's type name in snake_case. **A single payload that is itself a model travels as a struct, in both directions** — Node, C# and PHP each once shipped only one half. Check both when adding a language.

**Registration** (model path vs model-less path):

| Language | Model path | Model-less path |
|---|---|---|
| Go | `Type{Model: &T{}, Formats: …}` | `Model: nil` → `func(*FieldMap)` pairs |
| Rust | `Format::model::<M>()` | `Format::new()` |
| Python | `Type(M, {...})` | `Type(None, …)` or a plain dict |
| Node | `type(M, {...})` | a plain record |
| C# | `TypeEntry.Model<M>(…)` | `TypeEntry.Formats(…)` |
| Java | `TypeEntry.model(M.class, …)` | `TypeEntry.formats(…)` |
| C++ | `model_format<M>(…)` | a plain `FormatPair` |
| Elixir | `%WorkerLib.Type{model: M, …}` | `model: nil` or a plain map |
| PHP | `new Type(M::class, …)` | `new Type(null, …)` or a plain array |

The model-less path is not legacy (the audit fixtures need it). Go, Rust, C#, Java and C++ tell the paths apart statically; Python, Node, Elixir and PHP at run time, so those four unit-test their resolver — a resolver that misreads both shapes yields an all-SKIP "green" run. In Elixir a struct is a map, so clause order in `resolve_registered/3` is load-bearing. C++'s `model_format` is a template; `lib/cpp/test/model_format_test.cpp` exists to instantiate both overloads.

## Audit mode (`--audit`)

`--audit` sends `"audit": true` in `bind`; libraries report findings as `StatusWarn` — warnings, never a non-zero exit. Six detections: **serialize mutation** (snapshot before/after), **serialize instability** (call twice), **output zero-copy** (XOR-flip the returned buffer, re-extract the model), **deserialize zero-copy** (XOR-flip the input, see which fields change), **input-buffer mutation**, **deserialize instability**. Output zero-copy is impossible, and absent, in C++, Elixir and PHP; Elixir's `detect_zero_copy` is a no-op.

Go: `lib/go/serify/auditcheck.go`, `run.go`, `suite.go`. Runner side: `internal/proto` (`AuditReport`), `internal/orch`, `internal/report` (`StatusWarn`, `OpAudit*`). The per-language helpers are unexported on purpose: they XOR-flip buffers in place with no synchronization, which is safe only because each NDJSON loop is sequential. (Node keeps them in `lib/node/src/audit.ts` so they are not npm API.)

**Audit sees through the model path in every binding**: retain the model instance the call used and re-derive the FieldMap from it at each probe, rather than converting once and discarding (Go `buildSerializer`; Rust `ModelFormat`/`ModelHook`; Python `Format._bind`; Node `ModelProbed`; C#/Java/C++ a `ModelAuditHook` on `FormatPair`; PHP the invokable `ModelSerializer`). Load-bearing details:
- The zero-copy probe runs **before** the stability re-call, which overwrites the retained model with one that never viewed the buffer.
- The baseline before a model serializer runs must be a **deep copy** (`to_field_map` shares byte arrays); `audit_model/value-mutating` catches a shared baseline.
- Node: encode the probed model **before** restoring the flipped buffer.
- The output-zero-copy probe reads the live model in every binding that has one.
- Only Go, Rust, Node and C++ can alias input on deserialize, so only they exercise that half.
- Rust's `audit_model/mutating` writes through a `Cell<u32>` (`cell_u32`); its FieldMap-level `audit/mutating` uses the UB cast and holds only while rustc keeps the write.
- `cloneValue` must return a **typed** nil (`lib/go/serify/auditcheck.go`); a bare `nil` made any nil slice read as three false findings. `TestCompareFieldMaps_NilValuesAreNotMutations` guards it.

## Meta-fixtures

- `test/cases/wrong/` — deliberately faulty workers in all nine languages, kept out of the real suite. Four `bool` directives (`<format>_serialize`/`_deserialize`) plus `langs: list<string>`; when a directive is set the worker drops its own name from `langs`. `test/wrong_meta_test.go` runs the real CLI, expects a non-zero exit, and checks the CSV cell by cell.
- `test/cases/audit/` — workers committing each fault (clean, mutating, value-mutating, zero-copy, list-zero-copy, unstable, deser-unstable, input-mutating, output-zero-copy). `audit_model.serify` is its twin through each binding's model path; `test/audit_meta_test.go` (`auditModelWarnings`) pins the expected grid: `unstable` all nine (positive control), `mutating` and `value-mutating` all but Elixir, `zero-copy` Go/Rust/Node/C++ only. Output zero-copy through a model is unreachable in C#/Java (a `byte[]` cannot view a sub-range) and is intentionally not a fixture format.

## Commands

Go module `github.com/chengxilo/serify` (Go 1.25); no Go package at the repo root, so build and test by path. Rust is a Cargo workspace.

```bash
go build -o serify ./cmd/serify
go run ./cmd/serify run --ref rust --cases examples/appdata/cases examples/appdata/go examples/appdata/rust
#   --no-build  --audit  --full-matrix  --output table|json|junit  --csv <path>
#   --startup-timeout <s>  (separate from --timeout: cold JVM/dotnet/BEAM start is not a slow response)
go run ./cmd/serify table out.csv

go test ./lib/go/serify ./internal/...
go test ./test/...                      # integration, CLI and meta-tests
cargo build --release                   # a harmless rlib name-collision warning is expected

(cd lib/rust && cargo test)
(cd lib/python && pytest -q)            # plus: mypy --strict lib/python/serify.py
npm test                                # node, from the repo root
(cd lib/elixir && mix deps.get && mix test)
php lib/php/test/worker_test.php
g++ -O2 -std=c++17 -Ilib/cpp -o /tmp/t lib/cpp/test/model_format_test.cpp && /tmp/t
dotnet run --project lib/csharp/test -- lib/vectors/vectors.json
(cd lib/java && mvn -q test-compile org.codehaus.mojo:exec-maven-plugin:3.5.0:java \
   -Dexec.mainClass=io.serify.VectorsCheck -Dexec.classpathScope=test -Dexec.args=../vectors/vectors.json)
```

Library tests add no dependencies. C# and Java therefore have no test framework: each runs `lib/vectors/` from a plain entry point, and the compiler plus the conformance/meta runs cover the rest. Java's is named `VectorsCheck`, not `*Test`, so surefire does not pick it up during `mvn package`.

Notes:
- `serify run` builds workers by default, so the toolchains must be on PATH.
- Pre-commit hook: `git config core.hooksPath .githooks` (addlicense + golangci-lint).
- On Windows the builder rewrites `worker`→`worker.exe` and `python`→`py`; keep `worker.yaml` commands in unix form.
- npm and Composer publish manifests are the root `package.json`/`composer.json`. `prepack` (not `prepare`) builds `lib/node/dist`; in-repo node workers link `lib/node` via `file:` and build it themselves. PHP workers `require_once` `lib/php/src/*.php`.
- **Releases:** pushing a `v*` tag runs `.github/workflows/release.yml` (goreleaser + one job per registry); its header comment holds the external setup. The version lives in eight manifests nothing syncs — `scripts/check-versions.sh` gates the release — and `serify-derive` must publish before `serify`.
- `docs/spec/` holds designs ahead of the code: `idl.md` (stage 1 is what `internal/idl` implements; the rest is proposal), `expected-bytes.md` (not implemented), `ssz.md` (the first stage-2 suite). `docs/protocol.md` describes what the code does today.
