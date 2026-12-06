# AGENTS.md

Guidance for coding agents. `CLAUDE.md` points here; keep the content in this file. The `.serify` syntax and per-language bindings are in `README.md`, the wire protocol in `docs/protocol.md`, designs ahead of the code in `docs/spec/`.

serify is a cross-language serialization conformance harness: a suite declares types and cases once in `.serify` files, each language ships a small **worker**, and the `serify` CLI (Go, `cmd/serify` → `internal/`) runs every worker through the same cases and compares the results. Worker libraries live in `lib/<lang>/` (Go's is `lib/go/serify`, in the CLI's module).

## Conventions

- **License headers:** every source file starts with `Copyright 2026 Chengxi Luo` and `SPDX-License-Identifier: Apache-2.0` in its comment syntax — not the full boilerplate.
- **Go and Rust are the reference implementations.** Change protocol/library behavior there first, then propagate. All nine libraries are at parity (audit, `map`, `sum`, FieldMap types, model path), and every library carries every stage-2c kind (`int`, `bits`, `float16`/`bfloat16`, `set`/`bag`/`omap`, non-scalar map keys, recursion as `ref<Name>` plus the bind's `definitions`). A kind added later arrives one library at a time: `lib/vectors/partial/` holds vectors of kinds not every library has, and a library round-trips those whose kinds it lists. Model bindings for the 2c kinds beyond `int` and `bits` are tested in Rust only; elsewhere they are carried at the FieldMap level.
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

## Rules that are easy to break

- **Wire changes touch all nine libraries.** Test data travels encoded (64/128-bit ints → decimal strings, floats → IEEE-754 LE hex, `bytes` → hex); keep runner encode and library decode in lockstep. Bump `protocol.ProtocolVersion` on a breaking change, once per release: every change since the last release shares one bump (v0.1.0 shipped 2; unreleased work is 3). It must match exactly. After changing what the runner sends, regenerate `lib/vectors/vectors.json` with `SERIFY_UPDATE_VECTORS=1`.
- **The protocol has a TCP connection of its own**, never stdin/stdout: the runner listens on loopback and passes `SERIFY_ADDR` and `SERIFY_TOKEN`; the worker connects and sends the token first. A worker's stdout and stderr are diagnostics the runner collects. Every library sets `TCP_NODELAY` (one small message per round trip), and PHP lifts its socket read timeout (`default_socket_timeout` would end a quiet worker).
- **The IDL rejects, by name, what the protocol cannot carry** (tuples, empty records, `never`, `nfc`). Lifting a kind needs no protocol bump — a library that lacks it answers `UNSUPPORTED` — but each library's support is its own change. A suite is `.serify` files only — never bring back YAML.
- **Never let a skip pass silently.** A skip not declared in a `gaps` block fails the run (only a `fault` format may be plain-SKIPped). Workers report no capability list; support is answered per (type, format) by a `SKIPPED` bind, and per kind by an `UNSUPPORTED` bind naming the kinds the library lacks (each library lists its kinds; `lib/vectors/kinds.json` holds them to the same answers). `bind` requires non-empty `type` and `format` on both sides — never re-add auto-selection.
- **The bind schema is the type under test, one nameless node** (a record, a sum or an enum), and `data` is its bare value: never a field wrapped around a sum. Options and enums travel tagged like sums (`{"none": null}`, `{"some": x}`, `{"arm": null}`); in each library they keep their old in-memory forms, except that an option whose element is itself an option holds its present value in the library's `Some` wrapper (Rust: `Option<Option<T>>`), or some(none) would read as none. A single sum payload that is itself a model travels as a struct **in both directions** — Node, C# and PHP each once shipped only one half.
- **Model-less registration is not legacy** (the audit fixtures need it). Python, Node, Elixir and PHP tell the two registration shapes apart at run time, so each unit-tests its resolver: one that misreads both yields an all-SKIP "green" run. In Elixir a struct is a map, so clause order in `resolve_registered/3` is load-bearing.
- **Report output is one data layer.** `Report.Records()` is the source of truth; CSV and the lipgloss table are views of it.
- **A case with no value only rejects bytes:** it has a test id only in the formats it has a `reject` block for, and there only a deserialize round. A case in a `one_way` format (a hash: `ssz_root(bytes, one_way)`) has only a serialize round. Code that walks cases × formats × rounds asks `conf.TestCase` (`RunsIn`, `Rejecting`); the report views use the rounds a test id holds.
- Generated cases never touch disk. `run --random` (`internal/gen`) draws each value as a literal and decodes it with `conf.DecodeLiteral`, as the loader would: a value that does not decode is a generator bug, never something to skip; it draws inside every worker's ping domains, so random cases never need case gaps. `run --malformed` (`internal/mutate`, run by `orch/probe.go`) sends every worker byte strings one change away from each case's decoded bytes and holds them to the reference's verdict. Each worker decodes the probes in a goroutine of its own, in probe order and one at a time (`orch.sendProbes`), so no worker waits for another and a worker dies on the same probe in every run of a seed; keep that order. `random_` and `malformed_` case names are reserved, and so are `random` and `malformed`: a known failure names the kind for every generated case of it (`orch.knownFailure`), each a PASS or XFAIL, and `orch.CheckKnownFailures` makes one that matched no failure a single XPASS; a failure shows the case's `.serify` form (`TestCase.Source`, `proto.Literal` for a wire value), and `--seed` repeats a run. A failing random value is shrunk Hypothesis-style (`gen/shrink.go`, `orch.Rechecker`): the generator takes every choice from `gen.source`, which records it, and replays shorter or smaller sequences, so choice 0 must stay the simplest option at every draw, collections draw element by element (a deleted element's span shortens them), and an integer is recorded as one value choice in outward order from 0.
- JSON byte parity needs care (`[]byte`→base64, trailing `.0` on floats); see `examples/appdata/rust/src/customer.rs`.

## Audit mode (`--audit`)

Findings are `StatusWarn`, never a non-zero exit. The per-language helpers XOR-flip buffers in place without synchronization, safe only because each NDJSON loop is sequential — keep them unexported (Node: `lib/node/src/audit.ts`, not npm API). Every binding retains the model instance a call used and re-derives the FieldMap from it at each probe. Load-bearing details:
- The zero-copy probe runs **before** the stability re-call, which overwrites the retained model.
- The baseline before a model serializer runs is a **deep copy** (`to_field_map` shares byte arrays).
- Node encodes the probed model **before** restoring the flipped buffer.
- Go's `cloneValue` returns a **typed** nil; a bare `nil` turns every nil slice into three false findings.
- Rust's `audit_model/mutating` writes through a `Cell<u32>`; the FieldMap-level `audit/mutating` uses a UB `&`→`&mut` cast and holds only while rustc keeps the write.

`test/audit_meta_test.go` pins the expected finding grid per language; `test/wrong_meta_test.go` checks the deliberately faulty workers in `test/cases/wrong/` cell by cell.

## Examples

- `examples/hello/` is the README quick start: keep it tiny; features go in `examples/appdata/`. New workers start as a copy of `examples/hello/<lang>`.
- `examples/taskstore/`: the Go conformance worker registers the **server's own** `MarshalBinary`, so other languages are checked against the bytes the server really writes. `Task` is `TaskItem` everywhere (it collides with Elixir's `Task` and C#'s `System.Threading.Tasks.Task`).
- `examples/audit/`: `handoff` must **scrub** (`clear(f.Payload)`), not reassign `nil` — only the scrub is also unstable. Rust's `handoff` uses `PooledFrame` with a `RefCell`, never an `unsafe` `&`→`&mut` cast (UB; release builds drop the write). `empty`/`no_payload` are quiet by design. Don't "simplify" any of these.
- Rust workers outside the main workspace are standalone crates with an empty `[workspace]`, so their `worker` binaries don't collide.
- `examples/ssz/lighthouse/` and `examples/ssz/lodestar/` run two consensus clients' own SSZ code over every phase0 type (minimal preset; fixtures: one vector per type in `internal/sszimport/testdata`). Lighthouse's `src/types.rs` follows the suite `serify import ssz` writes, so a preset or fork change means regenerating its field types. Lodestar's types come from `@lodestar/types`; its uint→bigint swap is what Lodestar's own `ssz_static` runner does (a uint64 above 2^53-1 does not fit a JS number), not a workaround to remove. Its preset must be set before `@lodestar/types` loads (`src/preset.ts`, imported first).

## Commands

Go module `github.com/chengxilo/serify` (Go 1.25); there is no package at the repo root, so build and test by path.

```bash
go build -o serify ./cmd/serify
go run ./cmd/serify run --ref rust --cases examples/appdata/cases examples/appdata/go examples/appdata/rust
go run ./cmd/serify run --ref rust --cases <suite> --random 100 --malformed 20000 --seed 1 <workers…>   # generated cases, judged by the reference
go run ./cmd/serify import ssz --specs <consensus-specs> --tests <…>/tests/minimal/phase0/ssz_static \
   --preset minimal --fork phase0 --out <dir>     # fixtures: internal/sszimport/testdata (not ours: no headers)
#   --no-build  --audit  --full-matrix  --type <T>  --output table|json|junit  --csv <path>  --startup-timeout <s>

go test ./lib/go/serify ./internal/...
go test -p 1 ./test/... ./examples/appdata/test/...   # integration and meta-tests; every toolchain on PATH
#   -p 1: both packages build workers that compile lib/<lang> in place, and two builds of it at once collide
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

- Library tests add no dependencies, so C# and Java have no test framework; Java's entry point is `VectorsCheck`, not `*Test`, so surefire skips it.
- Pre-commit hook: `git config core.hooksPath .githooks` (addlicense + golangci-lint).
- On Windows the builder rewrites `worker`→`worker.exe` and `python`→`py`; keep `worker.yaml` commands in unix form.
- **Releases:** a `v*` tag runs `.github/workflows/release.yml`. The version lives in eight manifests nothing syncs (`scripts/check-versions.sh` gates it), and `serify-derive` must publish before `serify`.
