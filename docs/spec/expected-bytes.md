# Expected bytes in cases

**Status: implemented.**

A case may state the exact bytes a format must produce for it. Those bytes are
then both the expected serialize output and an input every worker must decode.
They are written by hand, either as hex or in a short annotated notation that
reads like the layout comment a worker author would write anyway. A case with no
value states bytes that every decoder must reject instead
([Cases that must be rejected](#cases-that-must-be-rejected)).

## Why

Today a `bytes` oracle compares every worker against the **reference worker**.
That is differential testing, and it has a known weakness: the reference is an
implementation, not the specification. If it is wrong and the others are wrong
the same way, everything passes. Independent implementations are less
independent than they look — Knight and Leveson's 1986 experiment found that
faults in separately written versions of one program are significantly
correlated, largely because everyone misreads the same ambiguous part of the
spec.

The remedy is an oracle that comes from the specification. Hand-written bytes
are the simplest one, and the established practice: a known-answer test, as used
to validate cryptographic implementations, and the hex test vectors published in
RFC appendices (CBOR's RFC 8949 Appendix A, for one). It also covers bytes that
came out of an algorithm — encrypted, compressed, scrambled — without serify
having to understand the algorithm: paste the hex and say where it came from.

There is a second gap it closes. A worker's deserializer is only ever fed the
reference worker's output today, so if the reference emits one of several legal
encodings (one map order, say), the others are never tried. Hand-written bytes
can supply them.

## Syntax

A case gains optional `expect <format> { … }` blocks, one per format, because a
case's value is shared by every format of its type and the bytes are not:

```
case typical = { id: 42, name: "Ada", active: true }
  expect binary {
    u32le 42       // id
    u32le 3        // name length in bytes
    utf8 "Ada"     // name
    u8 1           // active
  }
  expect json { utf8 '{"active":true,"id":42,"name":"Ada"}' }

case unicode = { id: 4294967295, name: "周树人", active: true }
  expect binary {
    ffffffff       // id
    u32le 9        // name length: three CJK characters, three UTF-8 bytes each
    utf8 "周树人"   // name
    u8 1           // active
  }
```

The format key is always written, even when a type has one format, so there is
one rule.

Bytes produced by an algorithm are written as hex, with the provenance in the
comment:

```
  expect sealed {
    01 0c000000                        // version, length
    9f3a 51c2 07e8 aa41 6b0d 33e2      // body: xor "k3y", then rotate left 3
    5d1e 22c8                          // crc32 of the above
  }
```

### Notation

```ebnf
block   = "expect" FORMAT "{" { item } "}" ;
item    = HEX | prim ;
prim    = int_t INTEGER | float_t FLOAT | "utf8" STRING ;
int_t   = "u8" | "i8"
        | ( "u16" | "i16" | "u32" | "i32" | "u64" | "i64" | "u128" | "i128" ) ( "le" | "be" ) ;
float_t = ( "f32" | "f64" ) ( "le" | "be" ) ;
```

- **A bare token is always hex**: an even number of hex digits, `2a000000`.
  Whitespace between tokens is ignored, so `9f3a 51c2` is four bytes.
- **A primitive is a type followed by its value.** Integer values are decimal or
  `0x` hex and must fit the type. Float values are decimal literals, `nan`,
  `inf` or `-inf`; a specific bit pattern (a NaN payload) is written as hex.
- **`utf8`** takes `"…"` with the escapes of any `.serify` string, or `'…'`
  taken literally (`''` for a single quote), so JSON text can be written
  without escaping its quotes.
- **A comment labels its line.** The bytes a line writes are reported by its
  comment when something goes wrong there.
- **`//` starts a comment**, as everywhere in a `.serify` file.

The primitives match the IDL's fixed-width scalars one for one. There is
deliberately nothing else: no computed lengths, no varints, no transforms. What
the notation cannot say is written as hex.

## What the runner does with it

| Format oracle | Case has an `expect` block for this format | Serialize check | Deserialize check |
|---|---|---|---|
| `bytes` | yes | every worker's output equals the case bytes; the reference worker is not consulted | every worker decodes the case bytes to the case value |
| `semantic` | yes | unchanged: the reference decodes each worker's output | every worker decodes the case bytes to the case value |
| either | no | unchanged | unchanged |

The bytes are therefore checked from both directions. A mistake in them shows
up as every worker failing to match them and failing to decode them to the case
value.

A format whose output differs on every call — encryption with a fresh nonce —
uses the `semantic` oracle and still gains from an `expect` block: every worker
must decode a known ciphertext correctly.

## Diagnostics

A serialize FAIL against case bytes and one against the reference worker mean
different things, so the detail always says which it was, and names the line of
the expect block where the output first departs from it, by that line's
comment. The usual hex dump of both buffers follows:

```
[notification/binary/scalar_payload / python / serialize]
  vs case bytes: offset 5, in the line at cases/notification.serify:46:7 (length in bytes: ☎ is three)
  length: expected 25, got 25
  first divergence at offset 5 (0x5)
  …
```

A deserialize FAIL on case bytes starts `decoding the case bytes:`.

**When every worker produces the same bytes and they differ from the case
bytes**, the bytes are the likelier culprit. The result stays FAIL — nine
implementations can share one misreading — but the detail says where to look
first:

```
  all 9 workers that serialized produce these bytes, which differ from the case bytes: check the case bytes first
```

## Using it well

- Pin a few anchor cases per format — a typical value, the boundaries, Unicode,
  empty values — rather than every case. Changing a layout means rewriting
  every pinned case, which is correct (the spec changed) but should stay cheap.
- Prefer bytes whose source is outside both serify and your workers, such as a
  standard's published test vectors. Bytes you derive yourself are only as
  independent as your reading of the spec.

## What it does not do

- It does not make a suite thorough. Cases are still hand-written; generating
  values from the IDL types (boundary values from refinements, exhaustive small
  values) is a separate mechanism.
- It does not replace the reference worker. A case without an `expect` block is
  judged exactly as today.

## Cases that must be rejected

The same notation gives negative cases: bytes that every worker's decoder must
answer with an error, rather than a value or a crash. Truncated input, a length
prefix past the end, a tag no arm has and a non-canonical encoding of a
canonical format are the usual ones. Such a case has no value, so it is written
without `=`, and its blocks say `reject` instead of `expect`:

```
// The name's length promises three bytes, and two follow.
case truncated_name
  reject binary {
    u32le 42       // id
    u32le 3        // name length
    utf8 "Ad"      // two of the three
  }
  reject json { utf8 '{"id":42,"name":"Ad' }
```

A case has either a value or reject blocks, never both: a non-canonical encoding
of a value is still just bytes to reject. The case has a test id only in the
formats it has a block for, and only a deserialize round there; it is never
serialized, and no oracle applies.

| The worker answers | Verdict |
|---|---|
| `ERROR` | PASS: the decoder rejected the bytes. The detail keeps the worker's error, so the report says why each decoder refused them |
| `OK` with a value | FAIL, naming the block and the value the bytes decoded to |
| nothing: it exits | FAIL. The worker is gone, so its later rounds are ERROR, naming the case it died on |
| nothing: it times out | FAIL, and the worker is killed, as for any timeout |
| `SKIPPED` | SKIP, settled by the language's gaps like any other |

Any `ERROR` counts as rejecting the bytes, whatever caused it: an exception the
decoder raised is its way of refusing input in most languages. Exiting is not.
Go and Rust workers do not recover a panic, so a decoder that panics on bad input
takes its worker down and fails the case, which is the point: by Go's and Rust's
own conventions, as by a fuzzer's, a decoder that panics on malformed input has
a bug.

A known failure applies as usual: a decoder known to accept the bytes is XFAIL,
and XPASS once it rejects them.

When every worker accepts the bytes, the bytes are the likelier mistake: the
case still fails, and the detail says to check that they are malformed first.

## Implementation footprint

Runner only. The loader parses `expect` and `reject` blocks; the orchestrator
swaps the serialize comparison target and feeds the case bytes to deserialize,
or sends a case's rejected bytes alone; the report gains the annotated diff and
the all-agree diagnostics. Deserialize requests already carry hex, and a worker
already answers a decoder's error with `ERROR`, so the protocol and the nine
libraries do not change.
