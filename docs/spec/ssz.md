# SSZ as the first stage-2 suite (assessment)

**Status: `int` and `bits` are built (Go, Rust, Java and Node), and a hand-written suite in [examples/ssz](../../examples/ssz) holds Go and Rust workers to SSZ bytes computed from the spec. The importer, Snappy and the root format below are not built.** Decision 9 in [idl.md](idl.md) names SSZ,
Ethereum's consensus serialization, as the first suite to drive stage 2. This
page lists what serify needs before it can run the consensus clients' shared
`ssz_static` vectors, and what it would add once it can.

## The vectors

`ethereum/consensus-spec-tests` holds, per preset (`mainnet`, `minimal`), per
fork and per type, a set of cases. Each `ssz_static` case is three files:

| File | Holds |
|---|---|
| `value.yaml` | the value, in YAML |
| `serialized.ssz_snappy` | its SSZ encoding, Snappy block-compressed |
| `roots.yaml` | its `hash_tree_root`, as a `0x`-prefixed hex string |

A client checks that encoding the value gives the bytes, decoding the bytes
gives the value, and merkleizing gives the root. The files are tracked with Git
LFS. `ssz_generic` adds invalid encodings, which `ssz_static` leaves out.

## What SSZ needs from the type language

| SSZ | serify | Status |
|---|---|---|
| `uint8` … `uint128`, `boolean` | the same scalars | stage 1 |
| `uint256` | `int[0..2^256-1]` | stage 2c (`int`), in Go, Rust, Java and Node |
| `Container` | record | stage 1 |
| `Vector[T, N]`, `List[T, N]` | `list<T>[N]`, `list<T>[..N]` | stage 1 |
| `ByteVector[N]`, `ByteList[N]` | `bytes[N]`, `bytes[..N]` | stage 1 |
| `Bitvector[N]`, `Bitlist[N]` | `bits[N]`, `bits[..N]` | stage 2c (`bits`), in Go, Rust, Java and Node |
| `Union` | sum | stage 1, rarely used by the consensus types |

Nothing in the consensus types is recursive, and no map appears, so stage 2c's
first cut is `int` and `bits` alone. List limits come from preset constants
(`MAX_VALIDATORS_PER_COMMITTEE` and others), so one suite is one (preset, fork)
pair.

## What else is missing

1. **Expected bytes** ([expected-bytes.md](expected-bytes.md)). The vectors are
   ground truth, not a reference worker's output: every client is checked
   against `serialized.ssz_snappy`. The runner also needs Snappy block
   decompression, one Go dependency.
2. **An importer**, in two halves:
   - the types, from the consensus specs' Python class definitions
     (`class Checkpoint(Container): epoch: Epoch …`) to `.serify`, with each
     alias (`Epoch = uint64`) and preset constant resolved;
   - the cases, from `value.yaml` to case data. That is mostly a copy:
     integers stay integers, `uint256` arrives as a decimal string, which serify
     accepts. Two spellings differ: bytes are `0x`-prefixed hex, which case data
     does not yet accept, and a bitlist is hex with its delimiter bit, where
     serify writes `bits` as a string of `0` and `1`.

   The cases run to thousands per fork. Reading the vector directory directly,
   rather than generating `.serify` text from it, is worth weighing when the importer is
   built.
3. **The root as a format.** `hash_tree_root` is not an encoding to round-trip,
   but serify treats a format as an opaque function, so a serialize-only format
   `ssz_root`, whose output is the 32-byte root and whose expected bytes come
   from `roots.yaml`, fits without new concepts. Its missing direction is
   declared as a gap, `deserialize SszRoot: "…"`, in each language's gaps
   block.
4. **Libraries.** `int` and `bits` land in Go, Rust, Java and Node first: those
   are the languages of Prysm, Lighthouse, Teku and Lodestar. Nimbus is written
   in Nim, which serify does not support.

## What serify would add

Each client already runs these vectors with its own runner. serify replaces
those runners with one, and adds what a per-client runner does not do:

- comparing the clients with each other on values beyond the vectors;
- `--audit`, for decoders that keep views into the input buffer, which SSZ
  implementations do for speed;
- a declared, reasoned list of what each client cannot cover.

The case for adoption rests on the first two. serify only runs the values it is
given, so comparing clients on values beyond the vectors needs either a case
generator or importing the clients' fuzzing corpora. Neither is planned yet,
and an SSZ suite without one is a second runner for vectors the clients already
pass.

## Order

1. Stage 2a, so a library that lacks `int` or `bits` says so (implemented).
2. `int` and `bits` in the runner, the IDL and the Go library, then Rust, Java,
   Node.
3. Expected bytes, with Snappy.
4. The type importer, then the case importer, for the `minimal` preset of one
   fork.
5. `ssz_root` as a serialize-only format.

Sources: the `ssz_static` format description in `ethereum/consensus-specs`
(`tests/formats/ssz_static/core.md`) and the `consensus-spec-tests` README;
checked against mirrors on 2026-11-10.
