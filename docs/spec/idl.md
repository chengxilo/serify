# Serify IDL

**Status: stage 1 is implemented** (`internal/idl` parses and checks a suite's
`.serify` files; `internal/conf` lowers its types to the wire and decodes its
cases against them). A suite is written in `.serify` files and nothing else:
configuration, types, tests and declared gaps. Every later stage in
[Stages](#stages) is a proposal, and the runner rejects its constructs by name.

This document defines the language a suite is written in, what each type means,
how its values are written, and how far the language reaches. The companion [expected-bytes.md](expected-bytes.md) covers the bytes a
case may pin down.

## Design rules

1. **Values, never bytes.** The IDL has no field numbers, wire widths or
   encoding hints. A worker still owns its byte layout.
2. **One small, fixed kernel.** Every construct is sugar over products, sums,
   least fixed points and decidable refinements of a fixed set of scalars (see
   [Meaning](#meaning)). Types whose meaning goes beyond their structure — time,
   decimals, self-describing values — are not added to it: they are
   *representation types*, declared in the [Prelude](#prelude) like any other
   type and mapped to native types by each language's converters.
3. **Records and sums are named, top-level declarations.** Language bindings map
   them to a native class or enum, and recursion needs a name to refer back to.
4. **Only decidable checks.** Refinements are drawn from a fixed vocabulary
   (integer intervals and their unions, lengths, a `finite` float flag, Unicode
   normalization, RE2 patterns); an arbitrary predicate would make case
   validation undecidable. Equivalences never reach the runner at all: the
   runner compares kernel values structurally, and a domain's own equality is a
   choice of canonical representation (see
   [Representation types](#representation-types)).

## A suite

```
cases/
  .serify           the suite block, the formats, shared types, gaps
  order.serify      a type and its test; any split into files will do
  customer.serify
```

A directory is a suite when it holds a file named `.serify`. Every `.serify`
file in it is read, and everything declared in any of them is in scope
everywhere in the suite; there is no `import`. A small suite can be `.serify`
alone. A type under test goes by its declared name in snake_case on the wire and
in test ids (`LineItem` → `line_item`), the convention the worker libraries'
model bindings already use for sum tags.

```
// .serify
suite {
  reference: go                // the worker the others are compared against; --ref overrides
}

format binary                  // every format a test may name
format json

type Money = { currency: string[3] ~ /[A-Z]+/, amount_minor: int64 }

gaps elixir {                  // what one language's worker cannot cover, and why
  case Telemetry.float_nan: "a BEAM float is always finite"
}
```

```
// order.serify
type OrderStatus = pending | paid | shipped
type Order = { order_id: uint64, status: OrderStatus, total: Money, tracking: option<string> }

test Order {
  formats: binary(bytes), json(semantic)

  /// placed, not yet shipped
  case paid = { order_id: 700419, status: paid, total: { currency: "USD", amount_minor: 14999 }, tracking: null }
}
```

## Examples

The current example suites, rewritten, with the constraints their comments
describe (ISO codes, a 0–100 percentage) made explicit:

```
type Money = {
  currency:     string[3] ~ /[A-Z]+/,   // ISO 4217
  amount_minor: int64,                  // minor units; negative = refund
}

type Address = { recipient: string, street: string, city: string, country: string[2], postal_code: string }

type LineItem = {
  sku:          string,
  product_name: string,
  quantity:     uint16,
  unit_price:   Money,
  discount_pct: uint8[0..100],
  gift_wrap:    bool,
}

type OrderStatus = pending | paid | shipped | delivered | cancelled

type Order = {
  order_id:         uint64,
  customer_id:      uint64,
  created_at:       int64,
  status:           OrderStatus,
  items:            list<LineItem>,
  subtotal:         Money,
  adjustments:      map<string, Money>,
  total:            Money,
  shipping_address: Address,
  billing_address:  option<Address>,
  coupon_codes:     list<string>,
  tracking_number:  option<string>,
}

type Channel  = silent | sms(string) | push(uint64) | invoice(Money)

type Priority = low | normal | high
type Draft    = { title: string, priority: Priority, tags: list<string>, due_at: option<int64> }
type TaskItem = { id: uint64, title: string, done: bool, priority: Priority, tags: list<string>, due_at: option<int64> }
type Op       = list_all | create(Draft) | read(uint64) | update(TaskItem) | delete(uint64)
type Request  = { request_id: uint32, op: Op }
```

What the language adds beyond that:

```
type Ack     = {}                                       // unit record
type Json    = nil | bool(bool) | num(float64) | str(string)
             | arr(list<Json>) | obj(map<string, Json>) // recursive
type Tree    = { label: string, children: list<Tree> }
type Point   = (int32, int32)                           // tuple
type Grid    = { cells: map<Point, string> }            // any key type
type Uuid    = bytes[16]
type Port    = uint16[1..65535]
type Char    = uint32[0..0xD7FF, 0xE000..0x10FFFF]      // union of intervals
type Name    = string[1..64, nfc]
type Ratio   = float64[finite]
type U256    = int[0..2^256-1]
type Perms   = set<Perm>                                // bit flags
type Headers = omap<string, string>                     // insertion order kept
type Flags   = bits[12]
```

## Grammar

```ebnf
file     = { suite | format | decl | test | gaps | known } ;
suite    = "suite" "{" { ident ":" ident [ "," ] } "}" ;   (* in .serify only; settings: reference *)
format   = "format" fname ;
fname    = ident { "-" ident } ;                   (* no space around "-": zero-copy *)
test     = "test" TypeName "{" [ "formats" ":" use { "," use } ] { case } "}" ;
use      = fname "(" ( "bytes" | "semantic" ) { "," ( "fault" | "one_way" ) } ")" ;
case     = { DOC } "case" ident ( "=" ( value | ident "with" value ) { expect } | reject { reject } ) ;
expect   = "expect" fname "{" BYTES "}" ;          (* expected-bytes.md § Notation *)
reject   = "reject" fname "{" BYTES "}" ;          (* bytes every decoder must reject *)
gaps     = "gaps" ident "{" { gap } "}" ;
gap      = ( "type" | "serialize" | "deserialize" ) TypeName ":" STRING
         | "format" TypeName "." fname ":" STRING
         | "case" TypeName "." ident ":" STRING
         | "kind" ident ":" STRING ;                (* a kind, as the protocol names it *)
known    = "known_failures" ident "{" { TypeName "." fname "." ident ":" STRING } "}" ;
                                                   (* ident: a case, or random/malformed for every generated one *)
value    = ident [ "(" value ")" ]                 (* arm, arm(payload), some(x), null, true, nan *)
         | [ "-" ] ident                           (* -inf *)
         | bound | FLOAT | STRING
         | "{" [ value ":" value { "," value ":" value } [ "," ] ] "}"
         | "[" [ value { "," value } [ "," ] ] "]" ;
decl     = "type" TypeName [ params ] "=" body ;
params   = "<" TypeName { "," TypeName } ">" ;     (* later: generics *)
body     = record | sum | ty ;
record   = [ "open" ] "{" [ field { "," field } [ "," ] ] "}" ;
field    = ident ":" ty [ "=" VALUE ] ;            (* later: "open", defaults *)
sum      = [ "open" ] [ "|" ] arm { "|" arm } ;
arm      = ident [ "(" ty ")" ] ;
ty       = atom [ refine ] [ "~" REGEX ] ;
atom     = scalar
         | "list" "<" ty ">"   | "option" "<" ty ">"
         | "set" "<" ty ">"    | "bag" "<" ty ">"
         | "map" "<" ty "," ty ">" | "omap" "<" ty "," ty ">"
         | "(" ty "," ty { "," ty } ")"
         | "never"
         | TypeName [ "<" ty { "," ty } ">" ] ;
scalar   = "bool" | "string" | "bytes" | "bits" | "int"
         | "uint8" | "uint16" | "uint32" | "uint64" | "uint128"
         | "int8"  | "int16"  | "int32"  | "int64"  | "int128"
         | "float16" | "bfloat16" | "float32" | "float64" ;
refine   = "[" item { "," item } "]" ;
item     = bound | [ bound ] ".." [ bound ] | "finite" | "nfc" ;
bound    = [ "-" ] num [ "^" num ] [ ( "+" | "-" ) num ] ;
num      = DECIMAL | "0x" HEX ;
```

Lexical rules:

- A field name may be any identifier, a keyword included (`{ uint8: uint8 }`).
  So may an arm name, when its `(` or `|` follows it: `bool(bool) | …` is a sum.
- A `TypeName` starts with an uppercase letter. Field and arm names start with a
  lowercase letter. Built-in names are keywords. This alone tells
  `type X = foo` (a one-arm sum) from `type X = Foo` (an alias).
- The [Prelude](#prelude)'s type names are reserved: a suite cannot declare
  `Instant` or `Decimal` itself.
- `//` starts a comment that runs to the end of the line. `///` is a doc
  comment: above a `case`, it is the case's description.
- `suite`, `format`, `test`, `gaps` and `known_failures` are keywords only at
  the start of a declaration; a field or arm may still be called `format`.
- `STRING` is `"…"` on one line, with the escapes `\"` `\\` `\n` `\t` `\r`
  and `\u{hex}`. `FLOAT` is a decimal number with a fraction or an exponent
  (`1.5`, `-0.0`, `1e-9`); `0..9` stays a range.
- `REGEX` is `/…/` in RE2 syntax: linear-time matching, and inclusion between two
  patterns is decidable, which `serify compat` will need.
- A tuple has at least two elements; parentheses do no other grouping.
- `BYTES` is the body of an expect or reject block, in a notation of its own:
  bare hex such as `2a000000` is no token of the language. `expect <format> {`
  and `reject <format> {` open one only after a case, so a field may still be
  named `expect`, `reject` or `with`.

What a refinement constrains depends on the type it follows:

| Base | `[…]` constrains | Allowed items |
|---|---|---|
| integer types, `int` | the value | bounds, ranges, unions of both; must lie inside the base's own range |
| `float*` | the value | `finite` (no NaN, no ±Inf) |
| `string` | the length, in Unicode scalar values | ranges; `nfc` (value must be NFC-normalized); plus a `~` pattern |
| `bytes`, `bits` | the length, in bytes / bits | ranges |
| `list`, `set`, `bag`, `map`, `omap` | the number of elements / entries | ranges |

`list<T>[n]` is the fixed-length array; there is no separate `array` type.

## Meaning

| Construct | Kernel |
|---|---|
| `{ a: S, b: T }` | labelled product; `{}` is the unit type 1 |
| `a \| b(T)` | labelled coproduct; an arm without a payload carries 1 |
| `never` | the empty coproduct 0 |
| `(S, T)` | the product `{ _0: S, _1: T }` |
| `option<T>` | `none \| some(T)` |
| `list<T>` | `μX. nil \| cons({ head: T, tail: X })` |
| a `TypeName` used inside its own declaration | least fixed point μ |
| `set<T>` | lists of distinct elements, quotiented by permutation |
| `bag<T>` | lists quotiented by permutation |
| `map<K,V>` | `set` of `{k: K, v: V}` whose keys are distinct |
| `omap<K,V>` | `list` of `{k: K, v: V}` whose keys are distinct; order is part of the value |
| `int` | ℤ |
| `uint8` … `int128` | refinements of ℤ; the name also tells bindings which native width to use |
| `float16` … `float64` | the set of IEEE-754 bit patterns of that width |
| `bits` | lists of {0, 1}; `bytes` is lists of 0..255; `string` is lists of Unicode scalar values |
| `T[…]`, `T ~ /…/` | refinement `{ x: T \| P(x) }` |

### Equality

Each type has one equivalence `≈`. The `semantic` oracle compares under `≈`;
the `bytes` oracle compares encoded bytes.

| Type | `≈` |
|---|---|
| integers | numeric |
| floats | **bitwise**: `-0 ≉ +0`, and NaNs with different payloads differ |
| `bool`, `string`, `bytes`, `bits` | equal sequences; strings are not normalized unless the type says `nfc` |
| record, tuple | fieldwise |
| sum | same arm, payloads `≈` |
| `list`, `option`, `omap` | elementwise, in order |
| `set`, `bag`, `map` | equal as sets / multisets / key-to-value functions |

That is the whole list, because every equivalence is one of these structural
ones. The contested equalities of particular domains — is `1.0` the same decimal
as `1.00`, is 12:00+08:00 the same moment as 04:00Z — are not decided here.
Each is decided by a representation: `Decimal` against `ScaledDecimal`,
`Instant` (the moment only) against `OffsetDateTime` (the offset too).

### Representation types

A representation type is a declared type whose values a language holds as some
native type that is not simply a record of its fields: a Go `time.Time`, a Java
`BigDecimal`. A language binding maps between the two with a **converter**, a
pair of functions for one (language, native type):

```
to:   native value → kernel value
from: kernel value → native value
```

The runner only ever sees kernel values, so structural equality is the only
equality it implements. A converter must round-trip — `from(to(x))` is `x` —
and its `to` must keep apart any two values the format keeps apart. A `to` that
merges them would hide exactly the bugs serify looks for; that is a converter
bug, not a [gap](#representability).

**A domain equality is a choice of representation.** Where two native values
should count as equal although they differ, the converter maps both to one
*canonical* kernel value, and structural equality does the rest. Where they
should differ, it maps them apart. `Decimal` and `ScaledDecimal` are that choice
made both ways over one shape.

This loses no generality. Kernel values are finite, so there are countably many
and a program can enumerate them. For any decidable equivalence `≈` on them,
`c(v)` — the first value in the enumeration that is `≈ v` — is computable (the
search ends, because `v` itself is in its class), and `v ≈ w` exactly when
`c(v) = c(w)`. Every decidable quotient therefore has a computable canonical
form, and representing it by that form, instead of building quotients into the
language, costs only efficiency. A real converter normalizes directly (it strips
trailing zeros) rather than searching.

The built-in collections use the same mechanism, applied by the runner rather
than by a converter: a `map`, `set` or `bag` is compared through its canonical
representative, its elements sorted into the kernel's total order (kernel values
are finite trees over ordered scalars, so one exists).

Converters are per language and native type. Serify ships them for the native
types common in each language, and a worker author registers one for a type of
their own. Go's `serify.Converter` and Rust's `#[serify(with = …)]` already have
this shape; the other seven libraries need the hook. The values a converter can
produce are its **domain** (see [Representability](#representability)).

### Well-formedness

The loader rejects:

1. a recursive type with no finite value, such as `type Bad = { x: Bad }`.
   Every recursive cycle must pass through a sum arm, `option`, a collection, or
   another construct with a terminating case (a least-fixed-point check over
   the declarations);
2. a refinement outside its base range (`uint8[0..300]`), an empty refinement,
   or an item the base does not allow (`string[finite]`);
3. a duplicate type name, or a duplicate field or arm inside one declaration;
4. a declaration of a [Prelude](#prelude) type's name.

Map keys and set elements may be any type: every IDL type has decidable
equality.

## Values

A case's value is read without its type and checked against the type it tests,
so the type decides what a bare word or a `{ … }` means:

| Type | Written as | Example |
|---|---|---|
| record | `{ field: value, … }` | `{ currency: "CNY", amount_minor: 5800 }` |
| tuple | `[value, …]` | `[3, -1]` |
| arm without payload | the bare arm | `paid` |
| arm with payload | `arm(value)` | `sms("取件码 1234")` |
| `option<T>` | `null` for none, the value for some | `null`, `"SF123"` |
| nested option | `some(…)` makes the outer some explicit | `some(null)` is some(none) |
| `list`, `set`, `bag` | `[value, …]`; a `set` rejects duplicates | `["a", "b"]` |
| `map`, `omap` | `{ key: value, … }`, each key written as a value of the key type | `{ "web": 3 }`, `{ 1: true }`, `{ paid: 2 }`, `{ { x: 0, y: 0 }: "origin" }` |
| integers | decimal, `0x` hex, or a bound expression, any size | `18446744073709551615`, `2^64-1`, `0xff` |
| floats | a number, `nan`, `inf`, `-inf`; `ieee(0x…)` for an exact pattern | `1.5e-3`, `-0.0`, `ieee(0x7ff8000000000001)` |
| `bool` | `true`, `false` | |
| `string` | `"…"` | `"a\u{263A}"` |
| `bytes` | `0x` and two hex digits a byte, leading zeros kept, or a list of 0..255 | `0x00ff`, `[0xde, 0xad]`, `[]` |
| `bits` | a string of `0` and `1` | `"101100000001"` |
| a representation type | its kernel form | `created_at: { nanos: 1751500800000000000 }` |
| a prelude time or decimal type | also a text form, which the loader converts | `"2025-07-03T00:00:00Z"`, `"12.30"` (see [Prelude](#prelude)) |

A type under test that is a sum is written directly: `case text = sms("hi")`.

A case that differs from an earlier case of the same test in a few fields is
written as that case `with` those fields:
`case max_id = typical with { order_id: 2^64-1 }`. Each field named must be one
the earlier case sets, and is replaced whole. Below a case, `expect <format> {
… }` blocks give the bytes it must encode to (see
[expected-bytes.md](expected-bytes.md)).

Every row is implemented but `ieee(…)`, which arrives with a suite that needs an
exact NaN payload; the loader names it when it meets one. A `set` rejects a
repeated element, and a map or an `omap` a repeated key.

A test keeps the test-only settings beside its cases:

```
test Order {
  formats: binary(semantic), json(semantic), zero-copy(bytes, fault)
  case typical = { … }
}
```

`fault` marks a format that exists only to inject a fault for `--audit`, as
serify's own audit fixtures do: a language that cannot commit the fault skips
it, and that skip needs no gap.

`one_way` marks a format whose output cannot be read back, a hash such as
SSZ's `hash_tree_root`: its cases are serialized and judged by their bytes, and
never deserialized, so a worker registers only a serializer for it. It needs
the `bytes` oracle (the `semantic` one decodes the output) and admits no
`reject` block.

## Prelude

The prelude is the set of representation types serify ships: ordinary
declarations, in scope in every suite like the suite's own types. It is a
draft; nothing in it can be built before stage 2's unbounded `int`, recursion
and any-key maps (see [Stages](#stages)).

```
// prelude.serify — shipped with serify, in scope in every suite

// Time. One integer each, so every value is valid and has exactly one form.
// How much of that range and precision a language's native type holds is its
// domain, not a property of the type.
type Instant        = { nanos: int }       // since 1970-01-01T00:00:00Z; POSIX time, no leap seconds
type Duration       = { nanos: int }       // a signed length of time
type Date           = { days: int }        // proleptic Gregorian, since 1970-01-01
type TimeOfDay      = { nanos: int[0..86399999999999] }   // since midnight
type LocalDateTime  = { nanos: int }       // a wall-clock reading with no zone, counted as if it were UTC
type OffsetDateTime = { at: Instant, offset_seconds: int32[-64800..64800] }

// Decimals: value = unscaled × 10^-scale. The two share one shape and differ
// only in whether the converter normalizes.
type Decimal        = { unscaled: int, scale: int32 }     // normalized: 1.0 and 1.00 are one value
type ScaledDecimal  = { unscaled: int, scale: int32 }     // as written: 1.0 and 1.00 differ

// A self-describing value: CBOR's data model, less `undefined` and the other
// simple values. JSON's is the subset with text keys and no bytes or tags.
type Dyn =
  | null
  | bool(bool)
  | int(int)
  | float(float64)
  | text(string)
  | bytes(bytes)
  | list(list<Dyn>)
  | map(map<Dyn, Dyn>)
  | tagged(DynTagged)
type DynTagged = { tag: uint64, value: Dyn }
```

**Why single integers for time.** A pair such as `{ seconds, nanos }` needs a
rule tying its fields together (protobuf's `Duration` requires both to share a
sign) or a convention for negative values (Java's floors the seconds). One
integer needs neither, holds any range and any precision down to the
nanosecond, and two values are equal exactly when they are the same moment or
length. The languages differ, and that is the point: Python's `datetime` holds
microseconds, JavaScript's `Date` milliseconds, C#'s `DateTime` 100-nanosecond
ticks between years 1 and 9999. Each of those is a domain, and a case value
outside one is reported for an explicit decision rather than rounded in
silence; cross-language time precision is among the commonest bugs serify can
catch.

**Why two decimals.** Both equalities are in real use. `Decimal` compares by
number, as Python's `Decimal ==`, Java's `BigDecimal.compareTo` and SQL do; its
converter normalizes, and the runner checks its invariant: `unscaled` is not a
multiple of 10, and zero is `{ unscaled: 0, scale: 0 }`. `ScaledDecimal` keeps
the scale as part of the value, as Java's `BigDecimal.equals` and Amazon Ion do,
so a decoder that turns `1.50` into `1.5` fails against it; a native decimal
that cannot hold a scale has that as a gap in its domain. A decimal whose scale
is fixed by the schema, as in Avro or an Arrow column, needs neither: it is an
integer read at that scale, as `amount_minor: int64` already is.

A zone named by its IANA id ("Europe/Paris") is deliberately absent: what such a
value means depends on the version of the time-zone database, which is not
data.

**Invariants.** A prelude type may carry an invariant the refinement vocabulary
cannot say, such as `Decimal`'s normal form, because the runner implements it.
A suite's own types are limited to refinements.

**Text forms in case data.** Each time and decimal type may also be written as
text, which the loader converts to the kernel form; the kernel form always
works.

| Type | Text form | Example |
|---|---|---|
| `Instant` | RFC 3339 with `Z` or an offset, normalized to UTC | `"2025-07-03T08:00:00+08:00"` |
| `OffsetDateTime` | RFC 3339, the offset kept | `"2025-07-03T08:00:00+08:00"` |
| `LocalDateTime` | RFC 3339 without an offset | `"2025-07-03T08:00:00"` |
| `Date` | RFC 3339 full-date | `"2025-07-03"` |
| `TimeOfDay` | RFC 3339 partial-time | `"08:00:00.5"` |
| `Duration` | seconds with an `s` suffix, as protobuf's JSON mapping writes it | `"1.5s"`, `"-0.000000001s"` |
| `Decimal`, `ScaledDecimal` | a decimal literal, exponent allowed | `"12.30"` is `{123, 1}` as `Decimal`, `{1230, 2}` as `ScaledDecimal` |

RFC 3339 has four-digit years only, so a moment outside years 0000–9999 is
written in kernel form. `Dyn` has no text form beyond its kernel
form: its values are written as its arms, `text("x")`, `uint(5)`.

## Representability

A language may not be able to hold every value of a type: BEAM floats have no
NaN or infinity, a JavaScript `number` holds integers exactly only up to 2⁵³.
Each worker library declares, per scalar type and per converter, the subset of
values its native representation covers (its **domain**), and reports it in the
`ping` response.

Before any case runs, the runner checks every case value against every
worker's domain. A value outside a domain **stops the run** with a diagnostic
naming the case, the field, the value, the language, and the three ways to
resolve it:

1. **Narrow the type** so the value is no longer valid
   (`battery_volts: float32[finite]`). The suite author decides this.
2. **Change the representation** in that language, e.g. an Elixir model that
   holds IEEE specials as tagged values. The worker author decides this.
3. **Accept the gap**, with a reason, in a `gaps` block:

   ```
   gaps elixir {
     case Telemetry.float_nan: "a BEAM float is always finite, so NaN cannot be held"
   }
   ```

   The case is never sent to that worker, and the cell reads **GAP**, listed
   separately in the summary, never as PASS.

Gaps blocks, domains and the check against them are **implemented**: each
library reports its domains as refinements of the scalars it cannot hold whole,
and only Elixir's restricts anything. Converters do not exist
yet, so neither do their domains. Each
entry needs a reason and must name a type, format, direction or case the suite
has, or a kind one of its tested types holds, or the run stops at load. A
`kind` entry is for a worker library that lacks the kind altogether: its bind
answers with the kinds it lacks (protocol.md § Kinds a library does not
implement), and the entry covers every type that holds them. A `case` entry
whose values the worker's library can hold stops the run before any case runs. Elixir's `telemetry` already runs
six of its eight cases this way instead of being skipped wholesale.

A representation that maps two distinct values to one (a JavaScript `number`
holding 2⁵³ + 1) is not a gap. It is the bug class serify exists to find, and it
fails as usual.

## Reach

Two statements of different kinds.

**What can be tested, by construction.** A native type can be tested as soon
as it has a converter: a computable, injective map into some kernel type,
inverted on its image. Every type that can be serialized at all has one, since
its own serialization is an injective map into `bytes`, and `bytes` is a kernel
type. So no serializable data type is out of reach, and adding types to serify
never widens what can be tested. What the kernel type chosen for a
representation decides is how much the runner can say about a value — diff it
field by field, count which shapes the cases cover, generate boundary values.
`bytes` is the degenerate representation that says nothing; a record of named
fields says the most.

**What the kernel is.** Finite, first-order data with decidable equality: the
types generated from the scalars by products, sums, least fixed points and the
refinement vocabulary, plus the collections compared through canonical forms.
Every equivalence a representation needs is reached through a canonical form
(see [Representation types](#representation-types)), so none has to be added.

**Outside, and why:**

- **Functions and closures.** As code a function is data, a `string`. As a
  mathematical function it has no decidable equality: whether two programs
  compute the same function is undecidable.
- **Infinite values that are not finitely representable.** Serializing one
  never finishes; a stream is a finite list of chunks.
- **Handles, sockets and locks.** Their meaning is outside the process.
- **Layout dependencies**, such as one field holding another's length. They
  belong to a worker's byte layout, not to the value.

Shared references and cycles are inside. An object graph is a node list with
references as indices, `{ root: uint32, nodes: list<Node> }`, compared through
its canonical form: the nodes numbered in the order a depth-first walk from the
root reaches them, following fields in declaration order. A converter from a
native object graph needs each object's identity, which a library provides when
a suite needs it.

**What it covers in practice** is an empirical claim, checked against existing
formats:

| Format | Needs, beyond stage 1 |
|---|---|
| Thrift | `set`; struct-typed map keys |
| Protocol Buffers | open enums; unknown-field preservation; `Instant`, `Duration`; `Dyn` for `google.protobuf.Value` (`Any` is a plain record of a URL and bytes) |
| Avro | `Decimal` or a fixed-scale integer, `Date`, `TimeOfDay`, `Instant`; its `duration` is a calendar period, a record of three integers (months, days, milliseconds) |
| Apache Arrow | `float16`, fixed-scale decimals, `Instant` / `OffsetDateTime`, `omap` |
| CBOR, MessagePack | `Dyn`, `float16` |
| ASN.1 | `bits`, character-set patterns, open types, `bag` |
| pickle, Java serialization | object graphs as node lists |

## Stages

| Stage | Constructs | Needs |
|---|---|---|
| 1 — **implemented** | records, sums, aliases, `option`, `list`, `list<T>[n]`, `map` with text-like keys, fixed-width integers, `float32`/`float64`, `bool`, `string`, `bytes`, every refinement but `nfc` | the runner only; refinements constrain case data |
| 1, deferred | `{}` (once each library is confirmed to accept an empty schema), `never`, tuples, `nfc` (it needs a Unicode normalization dependency) | the runner only; built when a suite needs one |
| 2a — **implemented** | a worker answers a bind whose schema holds a kind it does not implement by naming that kind, and the runner reports it as a failure or a declared gap, never as a silent skip | all nine libraries at once, each change small |
| 2b — **implemented** | the breaking wire changes: `option` (`{"none": null}`, `{"some": x}`) and payload-free sums (`{"arm": null}`) as tagged values, and the type under test as the bind schema itself, with no `value:` field around a sum | all nine libraries at once, each change small; nested options followed in all nine, each library holding an option of an option's present value in a `Some` wrapper so that some(none) stays apart from none |
| 2c — **implemented** in all nine, worker domains in `ping` included | one kind at a time, each when a suite needs it: `int` and `bits` first (for SSZ), then recursion (named definitions in the bind schema), any map key (pairs on the wire), `set`, `bag`, `omap`, `float16`, `bfloat16`, worker domains in `ping` | a kind needs no version bump after 2a: a library that lags reports the kind it lacks; Go and Rust first. Domains in `ping` changed the wire, in all nine libraries at once |
| 3 | the [Prelude](#prelude): `Instant`, `Duration`, `Date`, `TimeOfDay`, `LocalDateTime`, `OffsetDateTime`, `Decimal`, `ScaledDecimal`, `Dyn`; their invariants and text forms in the loader; a converter hook in the seven libraries without one | stage 2; then each type's converters, built per library when a suite needs that type |
| 4 | `open` records and sums, field defaults, generics | designed together with schema evolution |

A construct is built when a suite needs it. Stage 2 is the expensive one, so it
is split: protocol versions must match exactly, so a wire change cannot reach one
library before the others. 2a lets every later kind arrive without a wire
change, and 2b takes the breaking wire changes while serify has no users to
break. All of stage 2 rides one protocol version, 3, the first after the
released 2. Stages 3 and 4 are specified here so that the syntax leaves
room for them, not because they are scheduled.

## Decisions

1. The file extension is `.serify`.
2. `import` of files outside the suite is not supported; nothing has needed it.
3. The kernel stays fixed. Types with a meaning beyond their structure are
   representation types in the [Prelude](#prelude), not syntax, and a domain's
   equality is a choice of canonical representation.
4. Time types are single integers (`{ nanos: int }`), not seconds and nanos.
5. Both decimal equalities ship, as `Decimal` and `ScaledDecimal`.
6. A library never takes a required dependency for a kernel type. `int` is
   carried as a dependency-free value with fixed-width byte conversions, since
   a codec needs bytes, not arithmetic. A big-integer type is the user's choice,
   reached through an opt-in adapter (a Cargo feature, a C++ trait
   specialization) or a converter such as Rust's `#[serify(with)]`.
7. A case writes an option as `null` or the bare value, and `some(…)` only
   where a nested option needs the outer some made explicit (`some(null)` is
   some(none)). Always writing `none` / `some(x)` was rejected: it wraps every
   present value of the common case to serve the rare one. The wire's tagged
   form (`{"none": null}`, `{"some": x}`) is a separate matter and
   does not change this.
8. Every map is written `{ key: value }`, its keys read as values of the key
   type, so `{ { x: 0, y: 0 }: "origin" }` needs no other form. (This replaced
   `[key, value]` pairs, which YAML had needed.)
9. The first stage-2 driver is SSZ (Ethereum's consensus serialization): it
   needs `int` (as `uint256`) and `bits`, and its clients already share public
   test vectors in several languages.
10. A suite is written in `.serify` files alone: the suite block, formats,
    types, tests, gaps and known failures. YAML case files, `_config.yaml` and
    their generated JSON Schemas were dropped; editor support comes from
    serify's own grammar for highlighting, then a language server.

## Prior art

Compiled from memory during design; check each before citing it elsewhere.

- Abstract syntax separate from encoding: ASN.1 (ITU-T X.680, X.690).
- Protocol-neutral shapes with constraint traits: Smithy.
- Value space, equality and identity per datatype: XML Schema 1.1 Part 2.
- Decimal and timestamp equivalence with precision: Amazon Ion; the two
  equalities side by side: Java's `BigDecimal` (`equals` and `compareTo`).
- A meaning layered on a plain representation: Avro's logical types, CBOR's
  tags (1: epoch time; 4: decimal fraction), Protocol Buffers' well-known types.
- Writer and reader schema resolution: Apache Avro.
- Containers and quotient containers as the theory of strictly positive and
  quotiented data types: Abbott, Altenkirch, Ghani, McBride.
- Quotients represented by their canonical forms: Altenkirch, Anberrée, Li,
  *Definable quotients in type theory*.
- Decidable refinement logics: Liquid Haskell.
- Abstraction functions and representation invariants: Hoare, *Proof of
  correctness of data representations* (1972).
