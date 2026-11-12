# AGENTS.md

This file provides guidance to coding agents working in this repository.
`CLAUDE.md` is a one-line pointer here; keep the content in this file.

## What this is

serify is a cross-language serialization conformance harness. You define a schema and test cases once; each target language ships a small **worker** program that serializes/deserializes the data, and the `serify` CLI drives every worker through the same cases and compares their output **byte-for-byte**. The schema/field-mapping is shared; each worker owns its byte layout.

## Two halves of the codebase

Understanding this split is essential — they are different audiences with their own languages.

1. **The runner** — the `serify` CLI (Go). `cmd/serify/` (cobra `main` package: `run`, `validate`, `schema`, `table`) → `internal/`:
   - `internal/idl` — parses and checks the `.serify` type language a suite declares its types in (`docs/spec/idl.md`). It implements what today's protocol can carry and rejects every other construct of the language by name.
   - `internal/conf` — loads a suite: lowers the `.serify` types to wire types (`schema.go`), decodes each case file's data against its `type:` (`casedata.go`), and reads `worker.yaml` manifests.
   - `internal/builder` — auto-detects worker language from marker files, resolves build/run commands (with defaults), and builds workers. The build command always runs (unless `--no-build`): each language's build tool is already incremental and knows its own dependency graph, so serify does not second-guess it with a cache of its own.
   - `internal/worker` — manages one worker subprocess and the NDJSON handshake.
   - `internal/proto` — the NDJSON wire format and `EncodeData` (test values → wire-safe forms).
   - `internal/orch` — runs the test rounds across all workers concurrently and compares results.
   - `internal/report` — the canonical result model + renderers (see below).
   - `internal/cmp` — hex and decoded-data diffs.

2. **The worker libraries** — what a worker author imports, one implementation per language:
   - `lib/go/serify` (package `serify`, imported as `github.com/chengxilo/serify/lib/go/serify`) — the **Go** worker lib: `serify.Run`, `Suite`/`Type`/`Format`, `FieldMap`, reflection-based field mapping, and the NDJSON loop. Same module as the CLI (`cmd/serify/`); the Thrift-style `lib/go/serify` path keeps the import's last element equal to the package name.
   - `lib/<lang>/` — equivalents for rust/python/node/csharp/cpp/elixir/java/php. `lib/rust/serify` is the Rust crate (`serify`); `lib/rust/derive` is the proc-macro for `#[derive(SerifyModel)]`.
   - `examples/appdata/<lang>/` — reference worker implementations, exercised by `examples/appdata/test/` (not by `test/`, which drives its own fixtures under `test/cases/`). `examples/appdata/cases/` holds the shared conformance suite (types in `appdata.serify`; one case file per tested type: `customer`, `order`, `telemetry`, `ledger`, `notification`, `signals`, with `Address`/`Money`/`LineItem` only ever nested). `notification` is the `sum` type and is implemented by **all nine** example workers, so `TestExamples_Notification` is what actually guards sum-type parity across the libraries. `signals` plays the same role for `list<T>` and `array<T,N>`: its fields use every scalar the schema allows as a list element, so `TestExamples_Signals` is what keeps a library from quietly dropping one — three libraries once failed *silently* on the element types they did not handle. `telemetry` (**all nine**, but Elixir runs six of its eight cases: a BEAM float is always finite, so `float_nan` and `float_inf` are declared in `examples/appdata/cases/gaps/elixir.yaml`, never sent, and read GAP) carries the only `optional<scalar>`, the only `uint128`, and the float NaN/Inf cases; `customer` (**all nine**) is the only type with a `json` format beside `binary`, so it is what keeps the JSON encoders honest — and, being the only type with nested structs, it is what found the same dead nested-struct branch in the node, csharp, java and php bindings; `order` (**all nine**) is the only type combining `enum`, `list<struct>`, `map<string,struct>` and `optional<struct>`, and through line_item the only struct nested inside a struct. Every worker implements every type; Elixir's two telemetry case gaps are the entire content of `cases/gaps/`. Any skip a suite does not declare in `cases/gaps/<lang>.yaml` fails the run, with or without the directory; a column of SKIP would otherwise read exactly like a passing run. Each case file names its type with `type:` and carries `formats:`/`cases:`; generated JSON Schemas (`.schemas/*.schema.json`, from `scripts/gen-schemas.sh`) give editors save-time validation of case data, refinements included.
   - `examples/hello/` — the **quick-start** example and the root README's first command: one type (`user`: uint32, string, bool), one `binary` format, Go/Python/Rust workers of ~50 lines each. Keep it that small; a feature belongs in `appdata`, not here. Rust is a standalone crate like `examples/audit/rust`. `examples/hello/test/` checks it; CI job: `hello-example`.
   - `examples/taskstore/` — the **project-shaped** example, deliberately separate from the type zoo above: a small CRUD server over TCP. Go leads and writes the server; **all nine** languages ship a codec, a conformance worker and a socket client, so the eight followers are eight real clients rather than eight more workers. Its own `cases/` tests `Request`/`Response`, each a record wrapping a sum (`Op`: list_all/create/read/update/delete; `Result`: accepted/found/listing/failed), declared in `taskstore.serify` with the `Task`/`Draft`/`TaskPage`/`ApiError` they carry; `_config.yaml` names go the leader so no `--ref` is needed, and every format is `oracle: bytes` (nothing here is a map, so there is no wire freedom to grant). The arrangement that makes it worth having: the conformance worker registers the **server's own** `MarshalBinary`, so the bytes the followers are checked against are the bytes the running server writes. `examples/taskstore/test/` runs both halves — the suite, and an end-to-end run that starts the real server on an ephemeral port and drives it with every client (the second is what would notice the server being rewired to a private encoder; every conformance cell would stay green). CI job: `taskstore`, which installs all nine toolchains and sets `SERIFY_REQUIRE`.
     - Two names are taken: **`Task`** shadows Elixir's built-in `Task` module (which breaks `mix` itself, since protocol consolidation calls `Task.async/1`) and C#'s `System.Threading.Tasks.Task` under `ImplicitUsings`. Both are `TaskItem`; a model's class name never reaches the wire.
     - Only **Go and Python** can keep the codec free of a serify dependency — inert struct tags, and applying `@serify_model` late from `worker.py`. Every other binding is a derive, attribute, annotation or macro and must be imported to compile. Rust's escape hatch is `default-features = false` (derive without the runtime).
     - The **Elixir** follower is the only one whose sum payload is not a struct: `serify_field(:op, :sum)` declares nothing, so the binding cannot know which module a struct payload belongs to and it arrives as a plain field map. The codec converts at the boundary with the model's own generated `to_field_map`/`from_field_map`.
     - The Rust follower is a **standalone crate** (its own empty `[workspace]`), like `test/cases/wrong/rust`, so its `worker` binary does not collide with `examples/appdata/rust`'s in the main Cargo workspace.
   - `examples/audit/` — the **idea-shaped** example, and the only user-facing demonstration of `--audit`. One type, three formats over an *identical* byte layout: `safe` copies, `fast` aliases the input buffer, `handoff` scrubs the caller's payload after writing. All three pass conformance (that is the point — the bytes are the same), and `--audit` reports zero-copy on `fast` and, on `handoff`, mutation in both languages *plus* instability in Go. Go's double finding is worth understanding: `serializeAudit` re-calls the serializer to check stability (`lib/go/serify/run.go`), and because the scrubbed bytes are shared with the FieldMap the second call sees them — so this mutating serializer is an unstable one too.
     - Rust implements all three formats. Its serializer receives `&M`, so `handoff` uses a second model, `PooledFrame`, whose payload is a `RefCell<Vec<u8>>` bridged with `#[serify(with = "pooled_bytes")]`: interior mutability is the one way safe Rust lets a serializer write to its input, and the scrub is then one line. Rust reports the mutation but not the instability, because its model owns a copy of the bytes rather than sharing the FieldMap's. Do not replace the `RefCell` with an `unsafe` `&`→`&mut` cast: that write is UB and a release build may drop it.
     - The Go worker registers a **model** (`Model: &Frame{}`, methods on `*Frame`) — what a worker author actually writes. Audit sees through it: `buildSerializer` snapshots the struct with `codec.extract` before and after the call, and the extracted FieldMap shares the struct's backing memory, so aliasing and mutation are caught exactly as at the raw boundary (`test/cases/audit/go` proves it for all nine detections).
       - `handoff` **scrubs** the payload (`clear(f.Payload)`) rather than reassigning `f.Payload = nil`. Both are mutations and audit reports either, but only the scrub is also *unstable*: the model path rebuilds the struct from the same FieldMap for the stability re-call, so a reassigned field is restored while scribbled-on shared bytes are not. Reassigning drops the run from 12 findings to 10 and silently kills the "one bug seen from both ends" point. Do not "simplify" it back.
     - The Rust worker registers a model as well, since `ModelFormat` was fixed to retain the instance and re-derive per probe. Before that it had to stay on `Format::new()`/`&FieldMap`, because the conversion cloned away the alias and all three `fast` findings vanished.
     - The `empty` and `no_payload` cases are deliberately quiet: there is nothing to alias in an empty string and nothing to release in an empty buffer. A finding depends on the data, not only the code — do not "fix" those silences.
   - There is **no `serify init` / `templates/` scaffolding** — it was removed and will be rebuilt once libraries/protocol stabilize; new workers start by copying an `examples/hello/<lang>` worker (into `examples/hello/`, so its `../../../lib/<lang>` path still resolves).

**License headers:** every source file starts with two lines, `Copyright 2026 Chengxi Luo` and `SPDX-License-Identifier: Apache-2.0`, in that file's comment syntax — not the full Apache boilerplate. The `LICENSE` files carry the text.

**Go and Rust are the reference implementations.** When changing protocol or library behavior, update Go (`lib/go/serify`) and Rust (`lib/rust/`) first, then propagate to the other languages. All 9 libraries are currently at parity for core features (audit, `map<K,V>`, `sum<...>`, FieldMap types), at the FieldMap boundary and through the model path alike — the latter only since the fix described in the next section.

## Audit on the model path

**All nine bindings now see through the model path.** They did not: eight of nine wrapped a model format as a pure conversion — convert the FieldMap in, call the worker, throw the model away — while the run loop's audit probes compared the *outer FieldMap*, which the model never touched. A serializer that scribbled on the object it was handed was invisible, and so was a decoder that returned a model viewing the input buffer. Only Go was ever right.

`Format::model` and its equivalents are what every binding's documentation calls the canonical worker pattern, so the workers most likely to be audited were exactly the ones audit could not see.

The fix is one shape everywhere: **retain the model instance the call used, and re-derive the FieldMap from it at each probe point** instead of converting once and discarding. How each binding spells it:

| Language | Where | Mechanism |
|---|---|---|
| Go | `lib/go/serify/suite.go:210-262` | the original — `buildSerializer` keeps `msgPtr` alive and re-extracts with `codec.extract` before the call, after it, and again after the XOR flip |
| Rust | `lib/rust/serify/src/lib.rs` | `ModelFormat` holds the instance in an `Rc<RefCell<Option<M>>>` and exposes a `ModelHook { before, probe }` |
| Python | `lib/python/serify.py` | `Format._bind` retains it and hangs `serify_model_probe` / `serify_model_before` on the wrapper closures |
| Node | `lib/node/src/workerlib.ts` | same idea — `serifyModelProbe` / `serifyModelBefore` properties on the wrapper functions (`ModelProbed`) |
| C# | `lib/csharp/Serify.cs` | `ModelAuditHook` carried as a third member of `FormatPair` |
| Java | `lib/java/.../WorkerLib.java` | `ModelAuditHook` as a third component of the `FormatPair` record |
| PHP | `lib/php/src/Type.php` | `ModelSerializer`, an invokable class — a PHP closure cannot carry the state alongside itself |
| C++ | `lib/cpp/serify.hpp` | `shared_ptr<ModelAuditHook>` on `FormatPair`; the wrapper keeps the model in a `shared_ptr<M>` the probe captures, in both directions (`probe`, `deser_probe`), since a `BytesView` / `std::string_view` field can alias |
| Elixir | `lib/elixir/lib/serify.ex` | untouched — BEAM terms are immutable and cannot alias, so there is nothing for these probes to catch |

Two details are load-bearing:

- **The zero-copy probe must run *before* the stability re-call** (Go, Rust, Python, Node). That re-call overwrites the retained model with one built from the pristine snapshot — a model that never viewed the buffer and so cannot react to the flip.
- **Only Go, Rust, Node and C++ can exercise the deserialize half.** A Node `Buffer` views part of another through `subarray`, and a C++ model can hold a `BytesView` or `std::string_view` (the `bytes_view`, `string_view` and `list_string_view` kinds; a FieldMap still owns everything it stores). Everywhere else a string or array cannot, or (Python) the deserializer is handed a `bytes` copy, so a model can never alias the input.
- **The baseline taken before a model serializer runs must be a deep copy** (Go `snapshotFieldMap`, Python `_snapshot`, Node `snapshotFieldMap`, Java `snapshot`, C# `Worker.Snapshot`). `to_field_map` hands the model's byte arrays to the FieldMap as the same objects, and the run loop encodes the baseline only after the call, so a shared baseline changes with the model and an in-place edit goes unseen. Python, Node, Java and C# all had exactly that until `audit_model/value-mutating` existed to catch it. Rust and C++ copy by construction; PHP strings are values. Those bindings implement the serialize (mutation) half only, and say so where the counterpart would go.
- **Encode the probed model before restoring the flipped buffer** (Node). A Node model's `Buffer` field reaches the probed FieldMap as the same object, still viewing the input, so encoding it after the restore reads the restored bytes. Node's `audit_model/zero-copy` was silent for exactly that reason until the order was fixed.
- **The output-zero-copy probe reads the live model too, in every binding that has one** (Go, Rust, Python, Node, C#, Java, C++). C# and Java lagged the other four here for a while: they routed the *mutation* check through the hook but left the flip comparing the caller's FieldMap, which happened to work only because `FromFieldMap` hands the model the same array rather than a copy. Reading the model directly costs nothing and stops the detection resting on that.
  - **No fixture reaches the C#/Java version of it, and none can.** The fault needs a model field that views a *sub-range* of the returned buffer, and a `byte[]` cannot: an array aliases another array only by being the same object. That is why `audit`'s `output-zero-copy` is Go, Rust, Python (a `memoryview` into a returned `bytearray`) and Node (a `subarray` of the returned `Buffer`) only, and why `audit_model` does not carry the format at all — Rust cannot express it through a model either (it would need the `&`→`&mut` cast its FieldMap-level fixture uses, or interior mutability plus an aliasing `Vec::from_raw_parts`), and Go's `audit` type is already model-backed, so a second row would duplicate coverage rather than add it. A serialize-only format whose whole output *is* the payload would reach it (`return m.Payload` aliases by identity); that is a different byte layout from `audit`'s and a deliberate change to the fixture's design, not a gap to be closed silently.

What was silently off before the fix: **mutation**, **mutation-induced instability** (the model is rebuilt from an untouched FieldMap for the stability re-call), **input zero-copy** (the conversion copies, so the alias is gone before `detect_zero_copy` flips the buffer) and **output zero-copy**. Still working: `input_mutated`, `deser_stable`, and instability that is visible in the returned bytes (a counter, a timestamp).

All measured, not inferred:
- Before the fix, porting `examples/audit/rust` to `Format::model` made all three of its `fast` zero-copy findings vanish (WARN 10 → 7). It now runs on the model path with all ten intact.
- Before the fix, a Python model worker whose serializer scrubs `f.payload` — the exact bug Go's `handoff` reports — passed conformance and reported nothing. It now reports `audit-mutation`.
- On Rust's model path, an `unsafe` `&`→`&mut` write is UB and a release build discards it (verified with a standalone `rustc -O` probe). Rust's `audit_model/mutating` therefore writes through a `Cell<u32>` field (`AuditModelCell`, bridged with `#[serify(with = "cell_u32")]`) in safe Rust, which is how a real Rust model would mutate through `&M`. Rust's FieldMap-level `audit/mutating` still uses the cast, since a worker cannot give serify's `FieldMap` interior mutability; that expectation holds only while rustc keeps the write.

Why it matters: `Format::model` is what every doc calls the canonical worker pattern, so the workers most likely to be audited are the ones audit cannot see.

**The `audit_model` fixture pins this down.** `test/cases/audit/cases/audit_model.yaml` is `audit`'s twin — the same faults over the same byte layout, registered through each binding's model path — and all nine workers implement it. Its split is what makes the evidence unambiguous:

| format | reports | reads as |
|---|---|---|
| `unstable` | **all nine** | the positive control: this fault is visible in the returned bytes, so it does not need the model to survive the call. Proof every worker was built, bound, driven and audited — which is what made `mutating`'s original silence damning rather than ambiguous. |
| `mutating` | **eight** (elixir silent) | the subject. Elixir is legitimately silent (immutable terms); Rust mutates through a `Cell`, the one way safe Rust can write through `&M`. |
| `value-mutating` | **eight** (elixir a declared gap) | the payload edited in place through the model; it reports only where the baseline is a deep copy, which is what caught four bindings sharing theirs. |
| `zero-copy` | **go, rust, node, cpp** (five declared gaps) | the deserialize half. Go and Rust view the input through slices, Node through `subarray`, C++ through a `BytesView` field; every other binding's model holds a copy by construction. |

`test/audit_meta_test.go`'s `auditModelWarnings` holds that grid. It is now a plain regression test: a binding that drifts back to a pure conversion goes silent and its `warn` assertion fails.

## Model-binding mechanisms per language

Each library provides an idiomatic way to map native structs/classes to FieldMap, avoiding manual `set_*`/`get_*` calls.

| Language | Mechanism | Key features |
|----------|-----------|-------------|
| **Go** | Struct tags | `serify:"field_name"` on struct fields; reflection-based `reflectFill`/`reflectExtract` |
| **Rust** | Derive macro | `#[derive(SerifyModel)]` + `#[serify(rename = "key")]`; compile-time codegen in `lib/rust/derive` |
| **Python** | Decorator | `@serify_model` on `@dataclass`; field names → schema keys; `metadata={"serify": "key"}` for renames |
| **Node/TS** | Decorator | `@Serify.Model()` class + `@Serify.field({rename: "key"})` property decorators; `WeakMap`-based metadata, no external deps |
| **C#** | Attribute | `[SerifyModel]` class + `[SerifyField("key")]` property attributes; `SerifyModel.ToFieldMap`/`FromFieldMap<T>` reflection helpers |
| **Java** | Annotation | `@SerifyModel` class + `@SerifyField("key")` field annotations; `SerifyModelHelper.toFieldMap`/`fromFieldMap` reflection helpers |
| **C++** | Macro | `SERIFY_TO(Type, ...)` / `SERIFY_FROM(Type, ...)` blocks with `SERIFY_FIELD(name, kind)`; generates free functions `to_field_map`/`from_field_map`. View kinds `string_view`, `bytes_view`, `list_string_view` read into the FieldMap's own storage and store copies |
| **Elixir** | `use` macro | `use WorkerLib.Serify.Model` + `serify_field :name, :type, key: "key"`; compile-time `@serify_fields` → `to_field_map/1`/`from_field_map/1` |
| **PHP** | Attributes | `#[SerifyModel]` class + `#[SerifyField('key')]` property attributes; `SerifyModelHelper::toFieldMap`/`fromFieldMap` reflection helpers |

### Python — `@serify_model`

```python
from dataclasses import dataclass, field
from serify import serify_model

@serify_model
@dataclass
class User:
    user_id: int
    name: str
    email: str = field(default="", metadata={"serify": "email_addr"})
```

Generates `to_field_map()` and `from_field_map(fm)` class methods. Nested structs work via `@serify_model` on the nested type. `dict[str, X]` maps to `map<string,X>`.

### Node — `@Serify.Model` / `@Serify.field`

```typescript
@Serify.Model()
class User {
  @Serify.field() userId: number = 0;
  @Serify.field({ rename: 'email_addr' }) email: string = '';
}
// Serify.toFieldMap(user) / Serify.fromFieldMap(User, fm)
```

Requires `experimentalDecorators: true` in tsconfig. No `reflect-metadata` needed.

### C# — `[SerifyModel]` / `[SerifyField]`

```csharp
[SerifyModel]
public class User {
    [SerifyField("user_id")] public ulong UserId { get; set; }
    [SerifyField] public string Name { get; set; }
}
// SerifyModel.ToFieldMap(user) / SerifyModel.FromFieldMap<User>(fm)
```

### Java — `@SerifyModel` / `@SerifyField`

```java
@SerifyModel
public class User {
    @SerifyField("user_id") public long userId;
    @SerifyField public String name;
}
// SerifyModelHelper.toFieldMap(user) / SerifyModelHelper.fromFieldMap(fm, User.class)
```

### C++ — `SERIFY_TO` / `SERIFY_FROM`

```cpp
struct User { uint64_t user_id; std::string name; };

SERIFY_TO(User,
    SERIFY_FIELD(user_id, u64)
    SERIFY_FIELD(name, string)
)
SERIFY_FROM(User,
    SERIFY_FROM_FIELD(user_id, u64)
    SERIFY_FROM_FIELD(name, string)
)
// auto fm = to_field_map(user); auto u = from_field_map(fm);
```

For renamed fields: `SERIFY_FIELD_RENAMED(email, string, "email_addr")` / `SERIFY_FROM_FIELD_RENAMED(email, string, "email_addr")`.

### Elixir — `use WorkerLib.Serify.Model`

```elixir
defmodule MyApp.User do
  use WorkerLib.Serify.Model

  serify_field :user_id, :u64
  serify_field :name,    :string
  serify_field :email,   :string, key: "email_addr"
  serify_field :address, :struct, module: Address
  serify_field :scores,  :map, of: :u32
  serify_field :labels,  :map, of: {:struct, Label}
end
# User.to_field_map(user) / User.from_field_map(fm)
```

### PHP — `#[SerifyModel]` / `#[SerifyField]`

```php
use Serify\Attributes\SerifyModel;
use Serify\Attributes\SerifyField;

#[SerifyModel]
class User
{
    #[SerifyField('user_id')]
    public int $userId;

    #[SerifyField]
    public string $name;

    #[SerifyField('email_addr')]
    public string $email;
}
// SerifyModelHelper::toFieldMap($user) / SerifyModelHelper::fromFieldMap($fm, User::class)
```

### `sum` fields

A `sum` binds onto whatever sum type the language already has — a Rust `enum`,
a Java `sealed interface`, a Python union of dataclasses, a PHP property union
type, a C# `abstract record` hierarchy, an Elixir tagged tuple. Those six need
**nothing declared**: the binding reads the arms off the type itself. The three
that cannot be introspected declare the arms instead — C++ `SERIFY_SUM(T,
"a", "b")` (no reflection), Node `@Serify.sum([A, B])` (union types are erased
at runtime), Go a `serify.Converter` (implementations of an interface cannot be
enumerated).

All nine share one arity rule: **0 fields → unit variant, 1 field → that value is
the payload, N fields → the payload is a struct**; tags are the arm's type name
in snake_case.

The 1-field case has a sub-rule that is easy to half-implement: **a single
payload that is itself a model travels as a struct**, and it has to work in
*both* directions. Node, C# and PHP each shipped only one half — node converted
out but handed the arm a raw `FieldMap` coming back, C# had the way back but
never converted going out, and PHP's outbound branch tested
`method_exists($payload, 'toFieldMap')`, a duck-type no model satisfies because
the binding exposes `toFieldMap` as a static helper. All three were fixed for
`examples/taskstore`, whose `create`/`update`/`found` arms are exactly this
shape; `lib/node/test/`, `lib/php/test/` and the taskstore conformance run guard
them now. Check both directions when adding a tenth language. See "`sum` and your own types" in `docs/protocol.md` for the
full table, and `examples/appdata/*/notification.*` for a worked example per language.

### Registering a model with the suite

The binding above says how a type maps to a FieldMap. **Registration** says the
worker's serialize/deserialize functions speak that type, so the library
converts on either side and the FieldMap never reaches the worker. Every
library has it; each spells it the way its type system wants:

| Language | Model path | Model-less path |
|----------|-----------|-----------------|
| **Go** | `Type{Model: &T{}, Formats: …}` | `Model: nil` → `func(*FieldMap)` pairs |
| **Rust** | `Format::model::<M>().serializer(…).deserializer(…)` | `Format::new()` |
| **Python** | `Type(M, {"binary": Format(ser, deser)})` | `Type(None, …)`, or the plain format dict |
| **Node** | `type(M, {binary: {serialize, deserialize}})` | the plain format record |
| **C#** | `TypeEntry.Model<M>(…)` | `TypeEntry.Formats(…)` |
| **Java** | `TypeEntry.model(M.class, …)` | `TypeEntry.formats(…)` |
| **C++** | `model_format<M>(marshal, unmarshal)` | a plain `FormatPair` |
| **Elixir** | `%WorkerLib.Type{model: M, formats: …}` | `model: nil`, or the plain format map |
| **PHP** | `new Serify\Type(M::class, …)` | `new Type(null, …)`, or the plain format array |

The model-less path is not legacy: a type with no natural struct needs it, and
the audit fixtures are exactly that — they mutate a FieldMap on purpose. It is
no longer the only path audit can see through, in Rust or anywhere else — see
"Audit on the model path" above.

Two things about *how* the two paths are told apart, because they decide
whether a language needs a unit test for its resolver:

- **Statically, in Go, Rust, C#, Java and C++** — separate factories, separate
  types, so a registration serify cannot resolve does not compile.
- **At run time, in Python, Node, Elixir and PHP** — an `isinstance`/shape
  check. Those four have unit tests for it (`lib/*/test*`), because an
  unresolved (type, format) is reported **SKIPPED**: a resolver that
  understands neither shape yields a *green* run made entirely of SKIPs, which
  reads exactly like a worker that honestly does not implement the type.
  Elixir is the sharpest case — a struct *is* a map, so `is_map(%Type{})` is
  true and the clause order in `resolve_registered/3` is load-bearing.

C++ has its own failure mode instead: `model_format` is a template, so an
overload nothing calls is never compiled. `lib/cpp/test/model_format_test.cpp`
exists first of all to name both of them.

## How a run works (the data flow)

- The `serify` CLI reads a **suite directory** and auto-detects each worker's language from marker files in its directory. The suite's types are declared in its `.serify` files (`internal/idl`), all in one scope with no imports; each non-`_` `.yaml` is a case file (`loadCaseFile`) holding the `type:` it tests, a `formats:` list and `cases:`. The type's wire name — the bind message's `type` and the first part of every test id — is its declared name in snake_case (`LineItem` → `line_item`), and its lowered `FieldType` is what the bind schema carries; refinements ride on `FieldType.Refine` for the loader alone. Case data is decoded **schema-directed** (`casedata.go`): 64/128-bit integer fields are parsed exactly from their literal text (bare or quoted, any size), and loading rejects unknown fields (nested ones too), bad enum variants at any depth, float forms in integer fields, out-of-range values, `null` outside `optional<T>`, any value whose shape is not its field's type, and any value outside its type's refinements. Map keys must be a scalar or enum type, and a key's text is checked against it.
- It iterates **type × format**. For each `(type, format)` it re-inits every worker, then for each case runs: serialize on all workers → compare each non-reference worker's bytes against the reference's → deserialize the reference's bytes on every worker → compare decoded data. Optional: full N×N cross-deserialize matrix (`--full-matrix`).
- Global test id is **`type/format/case`** (`config.TestIDFmt`); it appears in the report and is sent as the request id.
- **Test data travels encoded, not raw** (`protocol.EncodeData` / `encodeValue`): 64/128-bit ints → decimal strings, `f32`/`f64` → IEEE-754 little-endian hex, `bytes` → hex. Workers decode this into a `FieldMap`, apply their own byte encoding, and return hex. Keep encode (runner) and decode (worker libs) in lockstep when adding types.

## Worker detection and configuration

**Language is always auto-detected** from marker files in the worker directory — it is a derived property, not a configuration value:

| Marker file | Language |
|-------------|----------|
| `go.mod` or `*.go` | `go` |
| `Cargo.toml` | `rust` |
| `pom.xml` | `java` |
| `mix.exs` | `elixir` |
| `*.csproj` | `csharp` |
| `package.json` | `node` |
| `*.py` | `python` |
| `*.cpp` | `cpp` |
| `composer.json` or `*.php` | `php` |

Each detected language has **default build/run commands** (defined in `internal/builder/defaults.go`). A `worker.yaml` is **optional** — if present, its `build:` and/or `run:` fields override the defaults. There is no `language:` field.

## Output is one data layer, two views (`internal/report`)

The terminal table is **not** a separate code path — it's a view of the same data the CSV holds. `Report.Records()` flattens results into a flat `[]Record` (columns `test_id,type,format,case,language,operation,status,detail`); that slice is the single source of truth. `WriteCSV`/`ReadCSV` dump/parse it, and `RenderTable` (lipgloss static table) renders it. So: inspecting the CSV verifies the run; the table is just a readable rendering of identical data. `serify run --csv <path>` writes the CSV; `serify table <path>` re-renders any saved CSV through the same `RenderTable`. The table groups rows by case (`type/case`) with formats adjacent; only serialize/deserialize rows form the grid (matrix rows stay in the CSV). Use lipgloss (not tablewriter — removed) for any new tables.

## Strictness rules

- **Types live in `.serify` files, cases in YAML.** A case file names one declared type with `type:`; two case files testing the same type are a load error, and so is a `fields:`/`variants:`/`import:`/`transparent:` key, with a message saying where the type went. `checkKeys` rejects any other unknown top-level key, so a misspelled `cases:` is a load error rather than a type with nothing to test. A type needs a case file only to be tested.
- A case file with **`cases:` must declare `formats:`** — `conf` rejects it otherwise. One with no cases yet loads (`serify schema` serves it) and contributes nothing to a run.
- **The IDL rejects what the protocol cannot carry, by name, at load.** Recursive types, `int`, `set`/`bag`/`omap`, `float16`/`bits`, tuples, a map key that is not a scalar or a payload-free sum, `option<option<T>>` (none and some(none) are both `null` on the wire), empty records (not every library accepts an empty schema) and the `nfc` refinement are all in `docs/spec/idl.md` and all errors here. Lifting one is a protocol change in all nine libraries, not a loader change. The prelude's type names (`Instant`, `Decimal`, `Dyn`, …; `docs/spec/idl.md` § Prelude) are reserved already, so no suite can claim one before stage 3 ships it.
- **A sum is declared with `|`, and its shape decides its wire form**: arms that all carry nothing lower to `enum<…>`, otherwise `sum<…>`. `sum<...>` and `enum<...>` are *wire* spellings only. A sum referenced as a field *is* that field's type — no wrapping struct. As the type under test it is carried under the single key `value` (`sumValueKey`), because a schema's top level is a field list and a bare sum is not one; case data writes it directly, and the worker libraries' model bindings hardcode the same name.
- **64/128-bit integer case values are decoded schema-directed from their literal text** (`internal/conf/casedata.go`): bare literals of any size and quoted decimal strings are both exact; float forms (`1e3`) and out-of-range values are load-time errors. There is no quoting requirement.
- The **`bind` message requires a non-empty `type` AND `format`**. Empty values are errors on both the runner side (`internal/worker`) and inside each worker library — do not re-add single-type/single-format auto-selection.
- **Startup is `ping`, not a binding message.** The worker answers with `protocol_version` and the runner requires an exact match against `protocol.ProtocolVersion`; bump that constant on any breaking wire change. Workers report no standing capability list — whether a worker implements a type is answered per (type, format) by a `SKIPPED` bind. A hardcoded list is exactly what drifted before: the Rust lib spent an unknown stretch declaring it did not support `map`/`enum`/`sum` while passing every one of those cases.
- JSON byte-parity across languages is achievable but needs care: Go's `encoding/json` vs Rust's `serde_json` differ on `[]byte`→base64 and trailing `.0` on floats. See the hand-written `to_json`/`from_json` in `examples/appdata/rust/src/customer.rs` for how the Rust example matches Go exactly. Map-key ordering is no longer a hazard serify imposes: entry order is a property of the **format**, declared per (type, format) as `oracle: bytes` (canonical — the worker sorts explicitly) or `oracle: semantic` (free — the worker emits its own map's order). See `docs/protocol.md` § Maps: the format decides, not serify.

## Self-tests: the `wrong` meta-fixture (`test/cases/wrong`)

To verify that serify itself *reports* disagreements correctly (not just that honest workers agree), there is a deliberately-faulty `wrong` type — kept **out** of `examples/appdata/cases` so it never pollutes the real conformance suite:

- `test/cases/wrong/cases/wrong.yaml` — schema is four `bool` fault directives (`<format>_serialize` / `<format>_deserialize`) plus a `langs: list<string>` payload. Each case toggles the directives.
- `test/cases/wrong/<lang>/` — faulty workers, one per language, all nine. When a format's directive is off, the worker **drops its own language name** from `langs` (go drops `"go"`, php drops `"php"`), so its output diverges from the others; otherwise it round-trips all five fields faithfully and byte-identically. The directives must round-trip (they ride in the bytes) so the deserializer can read them back. The Rust worker is a **standalone crate** (its own empty `[workspace]`) so its `worker` binary does not collide with the example worker in the main Cargo workspace.
- `test/wrong_meta_test.go` (`TestWrongWorkerErrorsAreReported`) drives the **real `serify` CLI** (`serify run … --csv`), asserts it **exits non-zero**, then reads the exported CSV (`report.ReadCSV`) and checks it cell-by-cell against the outcome each case's flags predict.

## Audit mode: the `audit` meta-fixture (`test/cases/audit`)

The `--audit` CLI flag enables unsafe-behaviour detection inside workers. It sends `"audit": true` in the bind message; each worker library then runs additional checks and reports findings as warnings. Findings are **warnings, not failures** — they appear in the report/CSV with `StatusWarn` and do NOT cause a non-zero exit.

Six unsafe behaviours are detected:

| Detection | When | How |
|-----------|------|-----|
| **Serialize mutation** | Serializer mutates the input struct/FieldMap it was supposed to only read | Snapshot FieldMap before serialization, compare after |
| **Serialize instability** | Serializer produces different output on repeat calls | Call serializer twice, compare hex |
| **Output zero-copy** | Serializer's returned `[]byte` aliases model fields (dangerous if buffer is reused) | XOR-flip returned buffer after serialization, re-extract model, compare, flip back |
| **Deserialize zero-copy** | Deserialized fields alias the input buffer (dangerous if reused) | XOR-flip input buffer after deserialization, check which FieldMap entries change, restore |
| **Input-buffer mutation** | Deserializer modifies the raw input bytes | Snapshot buffer before deserialization, compare after |
| **Deserialize instability** | Deserializer produces different result on repeat calls | Re-deserialize from a fresh clone of the input, diff FieldMaps |

Key files:

| File | Purpose |
|------|---------|
| `lib/go/serify/auditcheck.go` | Go lib: `detectZeroCopy`, `snapshotFieldMap`, `compareFieldMaps`, `detectInputMutation`, `serializeAuditHolder` (all unexported — used only by `run.go`/`suite.go` in the same package) |
| `lib/go/serify/auditcheck_test.go` | Go library unit tests for audit detection functions |
| `lib/go/serify/run.go` | Go library: NDJSON loop audit logic (stability, mutation, zero-copy, input-mutation) |
| `lib/go/serify/suite.go` | Go lib: `buildSerializer` returns `*serializeAuditHolder` for mutation detection |
| `lib/rust/serify/src/lib.rs` | Rust lib: `detect_zero_copy`, `field_map_diffs` (both `pub(crate)`); audit in serialize/deserialize handlers, where the output-zero-copy flip is written inline against the live model |
| `lib/python/serify.py` | Python lib: `_detect_zero_copy`, `_collect_bytes_snaps`, `_dict_diffs`; audit in serialize/deserialize handlers |
| `lib/node/src/audit.ts` | Node lib: `detectZeroCopy`, `collectByteSnaps`, `dictDiffs` — a separate module rather than `workerlib.ts`, because that file is the package's `main` entry and exporting them there would be public npm API; the unit tests import `detectZeroCopy` from `dist/audit.js`. Audit in serialize/deserialize handlers stays in `workerlib.ts` |
| `lib/csharp/Serify.cs` | C# lib: `DetectZeroCopy`, `CollectByteSnaps`, `DictDiffs` (private, on `Worker`); audit in serialize/deserialize handlers |
| `lib/cpp/serify.hpp` | C++ lib: `detail::detect_zero_copy_cpp`, `detail::collect_byte_snaps`, `detail::dict_diffs` (moved out of `namespace serify` into a nested `detail` namespace); audit in serialize/deserialize handlers |
| `lib/java/src/main/java/io/serify/WorkerLib.java` | Java lib: `detectZeroCopy`, `collectByteSnaps`, `dictDiffs` (private, on `WorkerLib`); audit in serialize/deserialize handlers |
| `lib/elixir/lib/serify.ex` | Elixir lib: `detect_zero_copy`, `collect_bin_snaps`, `dict_diffs` (all `defp`); `detect_zero_copy` is a permanent no-op (`[]`) since BEAM binaries are immutable — nothing to XOR-flip, so this one carries no mutation risk regardless of visibility; audit in serialize/deserialize handlers |
| `lib/php/src/Worker.php` | PHP lib: `detectZeroCopy`, `collectByteSnaps`, `dictDiffs` (private, on `Worker`); audit in serialize/deserialize handlers |

All of the above (except Elixir's stub) mutate their buffer argument in place via XOR-flip with no synchronization, safe only because each language's NDJSON loop calls them strictly sequentially — none are exported/public, to avoid inviting reuse against a buffer shared with concurrent code.
| `internal/proto/proto.go` | `BindRequest.Audit`, `Response.Audit`, `AuditReport` type |
| `internal/worker/worker.go` | `Bind` passes audit flag to the worker |
| `internal/orch/orch.go` | `Options.Audit`; collects audit results into report |
| `internal/report/report.go` | `StatusWarn`, `OpAudit*` constants, `Warnings` slice |
| `cmd/serify/run.go` | `--audit` flag |
| `test/cases/audit/` | Meta-test fixture with deliberately-broken workers in all nine languages (clean, mutating, value-mutating, zero-copy, list-zero-copy, unstable, deser-unstable, input-mutating, output-zero-copy formats) |
| `test/audit_meta_test.go` | Integration test asserting the expected audit warnings per language |

**Audit support by language:**

| Language | Audit support |
|----------|---------------|
| Go | ✅ Full (mutation, stability, output-ZC, zero-copy, input-mutation, deser-stability) |
| Rust | ✅ Full (mutation via unsafe, stability, output-ZC, zero-copy, input-mutation, deser-stability) |
| Python | ✅ Full (mutation, stability, zero-copy, input-mutation, deser-stability; output-ZC only for mutable returns — bytearray/memoryview) |
| Node | ✅ Full (mutation, stability, output-ZC, zero-copy, input-mutation, deser-stability) |
| C# | ✅ Full (mutation, stability, output-ZC, zero-copy, input-mutation, deser-stability) |
| Java | ✅ Full (mutation, stability, output-ZC, zero-copy, input-mutation, deser-stability) |
| C++ | ✅ Full except output-ZC (FieldValue only holds owning containers — output aliasing is impossible) |
| Elixir | ✅ Full except output-ZC (BEAM binaries are immutable — output aliasing is impossible) |
| PHP | ✅ Full except output-ZC (strings are copy-on-write values — output aliasing is impossible) |

**A typed nil is load-bearing in `cloneValue`** (`lib/go/serify/auditcheck.go`). It returns a nil slice, map or variant *as itself* rather than as a bare `nil`, because `return nil` yields an interface with no type in it: `valuesEqual`'s `a.([]byte)` and every other typed branch then fail to match, the comparison falls through to `reflect.DeepEqual(nil, []byte(nil))`, and the field reads as changed. Six value kinds had this, so any worker holding a nil slice was told it had mutated its input, aliased its output and deserialized unstably — three false findings for code that did nothing. `TestCompareFieldMaps_NilValuesAreNotMutations` guards it; `examples/audit` is what surfaced it.

Each language wires the same detections into its NDJSON loop. The XOR-flip active overwrite for zero-copy/output-ZC detection, the double-serialize/deserialize for stability, and the before/after comparison for mutation work identically across languages — except output-ZC, which only applies where the language's memory model lets a model field mutably alias the output buffer.

**This is a published 0.x API.** The nine libraries are on their registries, so a breaking change is now a version bump rather than a free edit — but 0.x is exactly the promise that breaking changes are still allowed. Design decisions should stay clean and appropriate, not burdened by backward-compatibility concerns; compatibility shims still have no upside. What changed is only that a break must ride a release, not that it must be avoided.

## Commands

Go module is `github.com/chengxilo/serify` (Go 1.25). Rust is a Cargo workspace (`Cargo.toml`); `lib/` holds the per-language libraries (formerly `sdks/`), with the Go library at `lib/go/serify` (Thrift-style: import path ends in the package name).

**Releases:** pushing a `v*` tag ships all ten artifacts, and `.github/workflows/release.yml` is the whole procedure — there is no release doc, deliberately; its header comment carries the external setup (registry tokens, PyPI trusted publisher, Maven namespace) that cannot be re-derived from the repo. goreleaser (`.goreleaser.yaml`) builds the CLI, then one job per registry publishes the libraries. Two things are easy to get wrong from inside the code: the version lives in eight manifests that nothing keeps in sync (the CLI is not one of them — it reads its version from the tag), and `serify-derive` must reach crates.io before `serify`, which names it by version. `scripts/check-versions.sh` enforces the first and is the release's gate: it fails the run before any upload, which is all that stands between a forgotten bump and five registries carrying one version while the sixth carries another, unfixably.

Also Thrift-style, the npm and Composer **publish** manifests live at the repo root — `package.json` and `composer.json` are the source of truth for entry points and autoload paths; don't restate their contents elsewhere. `npm test` runs the node library tests; `prepack` (not `prepare` — installs must stay side-effect-free so fresh clones work) builds `lib/node/dist` at publish time. In-repo node workers link the library via `file:` deps on `lib/node` (which keeps a minimal `private: true` manifest as the link target) and build it themselves via `npx tsc -p node_modules/@chengxilo/serify` in their build commands. PHP workers `require_once` `lib/php/src/*.php` directly.

The CLI is `./cmd/serify`; the importable Go library (package `serify`) lives at `lib/go/serify`. The repo root has no Go package — build/run/test the CLI and library by their paths, not `.`.

```bash
# Build the CLI
go build -o serify ./cmd/serify    # building the whole tree: go build ./...

# Run conformance tests (--ref overrides the suite's reference_language; --cases defaults to "cases")
go run ./cmd/serify run --ref rust --cases examples/appdata/cases examples/appdata/go examples/appdata/rust
#   --no-build       skip building workers (workers must already be built)
#   --startup-timeout  seconds for a worker's start-up ping (default 60). Separate
#                      from --timeout because a cold `dotnet run` / JVM / BEAM start
#                      is a runtime cost, not a slow response — sharing one number
#                      meant either false-failing csharp or blunting hang detection.
#   --audit          enable unsafe-behaviour auditing (mutation, zero-copy, stability)
#   --full-matrix    N×N cross-language deserialize matrix
#   --output table|json|junit
#   --csv <path>     also dump the full results as CSV (canonical data)
#   --known-failures <dir>  per-language <lang>.yaml of expected failures; a listed
#                      FAIL becomes XFAIL (exit 0), an unexpected pass becomes XPASS
#   (no flag)        <cases>/gaps/<lang>.yaml declares, with a reason, what a worker
#                      cannot cover: types, type/format pairs, one direction of a type,
#                      or single cases (never sent to it). A declared skip reads GAP;
#                      any other SKIP fails the run, gaps directory or not. That is
#                      the only thing standing between a worker that honestly declines
#                      a type and one that quietly declines everything.
#                      Exception: a format marked `fault: true` (serify's own audit
#                      fixtures only; it exists to inject a fault) may be skipped by a
#                      language that cannot commit the fault. That reads plain SKIP.

# Re-render a saved results CSV as the same table (offline, no workers)
go run ./cmd/serify table out.csv

# Regenerate the checked-in .schemas/*.schema.json for every case dir in the repo
scripts/gen-schemas.sh
scripts/gen-schemas.sh --check   # what CI runs: fails if the schemas are stale

# Tests
go test ./lib/go/serify                                 # Go library (package serify) tests
go test ./internal/...                                  # runner unit tests
go test ./test/...                                      # integration + CLI + meta-tests (builds go+rust workers)

# Rust workspace (lib + examples). A harmless rlib name-collision warning is expected.
cargo build --release
```

Seven of the nine libraries have unit tests of their own, one CI job each
(`test-go`, `test-rust`, `test-python`, `test-node`, `test-cpp`, `test-elixir`,
`test-php`). Each runs with the tooling that language already has, and none
added a dependency:

```bash
(cd lib/rust && cargo test)
(cd lib/python && pytest -q)          # plus: mypy --strict lib/python/serify.py
npm test                              # node, from the repo root
(cd lib/elixir && mix deps.get && mix test)
php lib/php/test/worker_test.php      # no PHPUnit, no composer; exits non-zero on failure
g++ -O2 -std=c++17 -Ilib/cpp -o /tmp/t lib/cpp/test/model_format_test.cpp && /tmp/t
```

C# and Java have none: their libraries' testable surface is checked by the
compiler (see "Registering a model with the suite"), and everything else about
them is covered by the conformance and meta-test runs.

Notes:
- `docs/spec/` holds designs ahead of the code. `idl.md` is the whole type language; its stage 1 is what `internal/idl` implements, and the rest is proposal. Its design is a fixed kernel plus a prelude of representation types (time, decimals, `Dyn`) mapped to native types by per-language converters: a domain's equality is a choice of canonical representation, never a new kernel construct. `expected-bytes.md` (hand-written expected bytes per case) is not implemented. `ssz.md` assesses SSZ, the first stage-2 suite: what running the consensus clients' `ssz_static` vectors still needs. `docs/protocol.md` is what the code does today.
- The `.schemas/` JSON Schemas are generated per case file from the `.serify` type it names, and are **checked in**; `serify schema` also deletes any whose case file is gone. Enable the hook that keeps them in sync once per clone: `git config core.hooksPath .githooks`. It fails a commit whose schemas are stale.
- `serify run` **builds workers by default**, so it needs the relevant toolchains (go, cargo, etc.) on PATH; pass `--no-build` to skip.
- On Windows the builder rewrites manifest commands (`worker`→`worker.exe`, `python`/`python3`→`py`); keep `worker.yaml` commands in the unix form.
- The Go tree is `gofmt`-clean and CI enforces it (`gofmt -l .` must be empty). The example workers in the other languages are hand-aligned on purpose and are deliberately outside any formatter.
