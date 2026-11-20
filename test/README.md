# tests

This directory contains integration and meta-tests for the `serify` CLI.
Each test builds the real `serify` binary and drives fixture workers through
it end-to-end.

## Structure

```
test/
  main_test.go       — TestMain: builds all fixture workers
  helpers_test.go    — shared grid helpers (resultGrid, readResultGrid, assertCell)
  cli_test.go        — full-board run + table re-render, validate, and every invocation that must fail
  run_flags_test.go  — --full-matrix, --output json/junit, --build-only
  faults_test.go     — error/timeout/crash/known-failures coverage
  wrong_meta_test.go — byte-diff detection via the `wrong` fixture
  audit_meta_test.go — audit warning detection via the `audit` fixture
  coverage_meta_test.go — gaps blocks end-to-end (undeclared / declared / case / stale / bad)
  cases/             — fixture worker directories
```

## Case directories

| Directory | Purpose |
|-----------|---------|
| `cases/wrong/` | Deliberately-faulty workers (see below) |
| `cases/invalid_schema/` | Type with no `formats:` — exercises config validation |
| `cases/audit/` | Audit meta-fixture (clean, mutating, zero-copy, unstable formats) |

`wrong` and `audit` carry a worker in **every one of the nine languages**, and
`requireWorkers` treats a missing toolchain as a failure rather than a skip — so
these tests need the full toolchain set, not just go and cargo. The CLI tests
exercise the runner, not the libraries, so they drive the Go and Rust workers of
`examples/appdata`; `examples/appdata/test` holds all nine to that suite.

## Fault formats (wrong worker)

The `wrong` worker registers four formats beyond `binary` and `json`:

| Format | Behaviour |
|--------|-----------|
| `err_ser` | Serializer returns `errors.New("injected serialize error")` |
| `err_deser` | Deserializer returns `errors.New("injected deserialize error")` |
| `hang` | Serializer sleeps 3 s then marshals normally |
| `crash` | Serializer calls `os.Exit(3)` / `std::process::exit(3)` |

Corresponding case directories (`cases_error/`, `cases_hang/`, `cases_crash/`)
each contain a `wrong.serify` test that uses only those formats, and their own
copy of the `Wrong` type in `.serify` (a suite sees only the `.serify` files in
its own directory). They live outside the main `cases/` dir because
`conf.LoadSuite` loads every `.serify` file in the `--cases` directory, and
mixing fault formats into a normal run would cause spurious errors.

`known_failures.serify` holds a `known_failures` block per worker for the
`cases_error` suite. It sits outside that suite, so the suite runs without it;
`TestCLI_KnownFailures` runs it as it is, then with the file added to a copy,
asserting FAIL→XFAIL, exit-code 0, XPASS for the op that succeeds despite its
entry, and that SKIPs are untouched.

## Coverage enforcement (gaps blocks)

`TestCLI_Gaps` drives the `audit` fixture with go and python. python's worker
does not register three formats, so it reports six genuine (non-cascade)
skips while go reports none: the smallest real subject in the repo.

Each subtest copies the fixture's suite into `t.TempDir()`, without its gaps
blocks, and adds its own, because the outcomes need different states, one of
them "no gaps at all". It also takes the fixture's `fault` marks off, so
python's skips are ordinary ones the check must catch.

Every format in the audit fixture but `clean` is marked `fault`: it exists
only to inject its fault. A language that cannot commit the fault at all (any
mutation in Elixir, anything that views a PHP string, a decoded string viewing
its input in Node, Java, C# or Python) does not register the format, and that
plain SKIP needs no declaration. A fault the language could commit but its
library cannot yet express (Java and C# have no view-typed fields, Python's
deserializer gets a `bytes` copy) is declared in a gaps block in `cases/.serify`
and reads GAP.
`audit_meta_test.go` asserts both.

## Toolchain gating

Tests that start workers call `requireWorkers(t, case)` which fails the test if
the required language toolchain isn't available (e.g. `cargo` not on PATH).

## Multi-language tests

`examples/appdata/test/` drives all example workers (`examples/appdata/<lang>/`) through the
shared conformance suite; `examples/appdata/test/example_test.go` documents itself.
Multi-language builds may need network (first `npm install` / `mix deps.get` /
`composer install`). serify always invokes the build command and lets each
language's build tool decide what to recompile, so repeat runs are cheap without
serify caching anything itself.

## Running

```bash
# Run integration tests (needs every one of the nine toolchains on PATH)
go test ./test/... -v

# Run multi-language conformance (example workers — needs all toolchains)
go test ./examples/appdata/test/... -v
```
