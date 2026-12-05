# SSZ as the first stage-2 suite (assessment)

**Status: `int` and `bits` are built in all nine libraries, and a hand-written suite in [examples/ssz](../../examples/ssz) holds Go and Rust workers to SSZ bytes computed from the spec. The importer is built (`serify import ssz`, `internal/sszimport`): all of phase0 under the minimal preset imports as 27 types and 3,321 cases, and the example's workers pass every vector of the two types they implement, roots included. Workers on two clients' own code, Lighthouse's SSZ crates (`examples/ssz/lighthouse`) and Lodestar's types (`examples/ssz/lodestar`), agree with each other and with every phase0 vector, all 3,321, and on random values of every phase0 type that `serify run --random` draws. The root format below is built, as a `one_way` format.** Decision 9 in [idl.md](idl.md) names SSZ,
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
| `uint256` | `int[0..2^256-1]` | stage 2c (`int`) |
| `Container` | record | stage 1 |
| `Vector[T, N]`, `List[T, N]` | `list<T>[N]`, `list<T>[..N]` | stage 1 |
| `ByteVector[N]`, `ByteList[N]` | `bytes[N]`, `bytes[..N]` | stage 1 |
| `Bitvector[N]`, `Bitlist[N]` | `bits[N]`, `bits[..N]` | stage 2c (`bits`) |
| `Union` | sum | stage 1, rarely used by the consensus types |

Nothing in the consensus types is recursive, and no map appears, so stage 2c's
first cut is `int` and `bits` alone. List limits come from preset constants
(`MAX_VALIDATORS_PER_COMMITTEE` and others), so one suite is one (preset, fork)
pair.

## What else is missing

1. **Expected bytes** ([expected-bytes.md](expected-bytes.md)), built. The
   vectors are ground truth, not a reference worker's output: every client is
   checked against `serialized.ssz_snappy`. The importer decompresses it (a
   Snappy block decoder of its own, no dependency) and writes the bytes as hex,
   so the runner never sees Snappy.
2. **An importer**, built, in two halves:
   - the types, from the consensus specs' Python class definitions
     (`class Checkpoint(Container): epoch: Epoch …`) to `.serify`, with each
     alias (`Epoch = uint64`) and preset constant resolved;
   - the cases, from `value.yaml` to case data. That is mostly a copy:
     integers stay integers, `uint256` arrives as a decimal string, which serify
     accepts. Two spellings differ: bytes are `0x`-prefixed hex, which case data
     does not yet accept, and a bitlist is hex with its delimiter bit, where
     serify writes `bits` as a string of `0` and `1`.

   The cases run to thousands per fork. The importer writes `.serify` text
   rather than having the runner read the vector directory: a suite stays
   `.serify` files only, and phase0's 3,321 cases (29 MB, most of it
   `BeaconState`) load in under two seconds. A List limit is part of the type
   (it fixes the Merkle depth), so a length bound may now be as large as
   2^64-1: the validator registry is limited to 2^40.
3. **The root as a format**, built. `hash_tree_root` is not an encoding to
   round-trip, but serify treats a format as an opaque function, so a
   serialize-only format `ssz_root`, whose output is the 32-byte root and whose
   expected bytes come from `roots.yaml`, fits with one new flag:
   `ssz_root(bytes, one_way)` gives its cases a serialize round and no
   deserialize round. Declaring the missing direction as a gap in every
   language was the first idea; a direction gap covers every format of a type,
   so it would have excused `ssz` decoding too.
4. **Libraries.** `int` and `bits` land in Go, Rust, Java and Node first: those
   are the languages of Prysm, Lighthouse, Teku and Lodestar. Lighthouse's
   crates and Lodestar's types run as workers. Nimbus is written
   in Nim, which serify does not support.

## What serify would add

Each client already runs these vectors with its own runner. serify replaces
those runners with one, and adds what a per-client runner does not do:

- comparing the clients with each other on values beyond the vectors;
- `--audit`, for decoders that keep views into the input buffer, which SSZ
  implementations do for speed;
- a declared, reasoned list of what each client cannot cover.

The case for adoption rests on the first two. `serify run --random` draws the
values beyond the vectors: 300 random values of each phase0 type, lists up to
64 long, found Lighthouse and Lodestar in agreement on every encoding, decoding
and root, and `--audit` quiet. `serify run --malformed` probes the decoders with
bytes one change away from valid encodings, held to the reference's verdict;
an import of the clients' fuzzing corpora is not built.

`--audit` does catch what its zero-copy and input probes are for. Lodestar's
default decoding copies; with `deserialize(bytes, {reuseBytes: true})`,
`@chainsafe/ssz` 1.9.1 hands back views into the input and, decoding a Bitlist,
clears the delimiter bit in the caller's buffer, which then encodes a shorter
Bitlist: a known bug ([ChainSafe/ssz#559](https://github.com/ChainSafe/ssz/issues/559)),
whose fix ([#563](https://github.com/ChainSafe/ssz/pull/563)) is not merged. The
Lodestar worker keeps the default.

## Order

1. Stage 2a, so a library that lacks `int` or `bits` says so (implemented).
2. `int` and `bits` in the runner, the IDL and the Go library, then Rust, Java,
   Node.
3. Expected bytes, with Snappy (built).
4. The type importer, then the case importer, for the `minimal` preset of one
   fork (built: phase0; a later fork reads its earlier forks' specs too, untried).
5. `ssz_root` as a serialize-only format (built: `one_way`).

Sources: the `ssz_static` format description in `ethereum/consensus-specs`
(`tests/formats/ssz_static/core.md`) and the `consensus-spec-tests` README;
checked against mirrors on 2026-11-10.
