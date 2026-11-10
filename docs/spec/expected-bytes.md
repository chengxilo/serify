# Expected bytes in cases (draft)

**Status: proposal, not implemented.**

A case may state the exact bytes a format must produce for it. Those bytes are
then both the expected serialize output and an input every worker must decode.
They are written by hand, either as hex or in a short annotated notation that
reads like the layout comment a worker author would write anyway.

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

A case gains an optional `bytes:` mapping, keyed by format name, because a
case's `data` is shared by every format of its type and the bytes are not:

```yaml
cases:
  - name: typical
    data: { id: 42, name: "Ada", active: true }
    bytes:
      binary: |
        u32le 42       # id
        u32le 3        # name length in bytes
        utf8 "Ada"     # name
        u8 1           # active
      json: |
        utf8 '{"active":true,"id":42,"name":"Ada"}'

  - name: unicode
    data: { id: 4294967295, name: "周树人", active: true }
    bytes:
      binary: |
        ffffffff       # id
        u32le 9        # name length: three CJK characters, three UTF-8 bytes each
        utf8 "周树人"   # name
        u8 1           # active
```

The format key is always written, even when a type has one format, so there is
one rule.

Bytes produced by an algorithm are written as hex, with the provenance in the
comment:

```yaml
      sealed: |
        01 0c000000                        # version, length
        9f3a 51c2 07e8 aa41 6b0d 33e2      # body: xor "k3y", then rotate left 3
        5d1e 22c8                          # crc32 of the above
```

### Notation

```ebnf
block   = { line } ;
line    = { item } [ "#" COMMENT ] NEWLINE ;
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
- **`utf8`** takes `"…"` with JSON escapes, or `'…'` taken literally (`''` for a
  single quote), so JSON text can be written without escaping its quotes.
- **`#` starts a comment.** Inside a YAML `|` block, `#` is not a YAML comment;
  the line reaches serify intact.

The primitives match the IDL's fixed-width scalars one for one. There is
deliberately nothing else: no computed lengths, no varints, no transforms. What
the notation cannot say is written as hex.

## What the runner does with it

| Format oracle | Case has `bytes` for this format | Serialize check | Deserialize check |
|---|---|---|---|
| `bytes` | yes | every worker's output equals the case bytes; the reference worker is not consulted | every worker decodes the case bytes to `data` |
| `semantic` | yes | unchanged: the reference decodes each worker's output | every worker decodes the case bytes to `data` |
| either | no | unchanged | unchanged |

The bytes are therefore checked from both directions. A mistake in them shows
up as every worker failing to match them and failing to decode them to `data`.

A format whose output differs on every call — encryption with a fresh nonce —
uses `oracle: semantic` and still gains from `bytes`: every worker must decode a
known ciphertext correctly.

## Diagnostics

**When every worker agrees with each other but not with the case bytes**, the
bytes are the likelier culprit. The result stays FAIL — nine implementations can
share one misreading — but the report says where to look first:

```
user/unicode  binary: all 9 workers produce the same bytes, which differ from the case bytes
  → check the case bytes first: line 2 declares length 3, but "周树人" is 9 bytes in UTF-8
```

**The comparison target is always stated.** A serialize FAIL against case bytes
and one against the reference worker mean different things, so the CSV
`detail` column and the table say which it was.

**Failures are annotated by line.** The parser keeps each line's byte offset and
comment, so a mismatch is shown against the author's own labels:

```
user/typical  python  serialize  FAIL (vs case bytes)
  offset  expected      actual        line
  0000    2a 00 00 00   2a 00 00 00   id
  0004    03 00 00 00   03 00 00 00   name length in bytes
  0008    41 64 61      41 64 61      name
  000b    01            00            active   ✗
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
- It does not replace the reference worker. A case without `bytes` is judged
  exactly as today.

## Later: cases that must be rejected

The same notation gives negative cases: `bytes` with no `data`, plus
`reject: true`, meaning every worker's decoder must return an error rather than
a value or a crash. Truncated input, a wrong length prefix and a non-canonical
encoding of a canonical format are the usual ones. Not part of the first
version.

## Implementation footprint

Runner only. The loader parses `bytes:`; the orchestrator swaps the serialize
comparison target and feeds the case bytes to deserialize; the report gains the
annotated diff and the all-agree diagnostic. Deserialize requests already carry
hex, so the protocol and the nine libraries do not change.
