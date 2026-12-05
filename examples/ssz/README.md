# SSZ

A few of Ethereum's consensus types in SSZ (Simple Serialize), the first suite
of stage 2 ([docs/spec/ssz.md](../../docs/spec/ssz.md)). It uses the two kinds
SSZ needs beyond stage 1: `int`, for a uint256, and `bits`, for a Bitlist.

| Test | What it covers |
| --- | --- |
| `Checkpoint` | a fixed-size container: a uint64 and a 32-byte root |
| `Attestation` | a variable-size container: the Bitlist's 4-byte offset in the fixed part, its bytes after it, its delimiter bit, and the offset check a decoder must make |
| `ExecutionFee` | a uint256, 32 bytes little-endian |

The expected bytes in each test are SSZ's rules applied by hand, not a worker's
output, so every worker, the reference included, is held to the spec. Each test
also has bytes every decoder must reject.

```bash
go run ./cmd/serify run --cases examples/ssz/cases examples/ssz/go examples/ssz/rust
```

The Go and Rust workers implement the types, and `hash_tree_root` for
`Checkpoint` and `Attestation` as the one-way `ssz_root` format. They pass the
consensus clients' own `ssz_static` vectors for those two, encoding, decoding
and root, which [`serify import ssz`](../../README.md#serify-import-ssz) turns
into a suite:

```bash
go run ./cmd/serify import ssz --specs <consensus-specs> \
  --tests <consensus-spec-tests>/tests/minimal/phase0/ssz_static \
  --preset minimal --fork phase0 --type Checkpoint --type Attestation \
  --reference go --out /tmp/ssz-cases
go run ./cmd/serify run --cases /tmp/ssz-cases examples/ssz/go examples/ssz/rust
```

## Lighthouse

`lighthouse/` is a worker on [Lighthouse](https://github.com/sigp/lighthouse)'s
own SSZ crates: `ethereum_ssz` encodes and decodes, `tree_hash` computes the
root, and `ssz_types` holds each list's length in its type. It declares every
phase0 container under the minimal preset (`src/types.rs`, the field types read
off the suite the importer writes), each deriving Lighthouse's codec beside
serify's model binding; `src/bridge.rs` carries Lighthouse's containers in and
out of serify's FieldMap. A signature and a public key are their bytes, where
Lighthouse wraps them in BLS types that check the curve: SSZ encodes both alike.

It passes every phase0 vector of the minimal preset, 3,321 cases, encoding,
decoding and root:

```bash
go run ./cmd/serify import ssz --specs <consensus-specs> \
  --tests <consensus-spec-tests>/tests/minimal/phase0/ssz_static \
  --preset minimal --fork phase0 --out /tmp/phase0
go run ./cmd/serify run --ref rust --cases /tmp/phase0 examples/ssz/lighthouse
```

It is a Rust worker like `rust/`, and a run takes one worker per language, so
the two run in separate runs.

## Lodestar

`lodestar/` is a worker on [Lodestar](https://github.com/ChainSafe/lodestar)'s
own types: it registers every phase0 container `@lodestar/types` exports, under
the minimal preset, and `@chainsafe/ssz` encodes, decodes and computes the
root. Nothing is declared twice: `src/fieldmap.ts` walks Lodestar's type tree
to move a value in and out of serify's FieldMap.

Lodestar holds a uint64 as a JS number, and decoding one above 2^53-1 throws;
most consensus vectors hold such values (2,892 of the 3,321 in phase0). So the
worker swaps each uint for its bigint twin first (`src/bigint.ts`), as
Lodestar's own `ssz_static` runner does; the containers, lists, bitfields and
merkleization stay Lodestar's.

Run beside Lighthouse, the two clients agree on every phase0 vector, encoding,
decoding and root:

```bash
go run ./cmd/serify run --ref rust --cases /tmp/phase0 \
  examples/ssz/lighthouse examples/ssz/lodestar
```

## Prysm

`prysm/` is a worker on [Prysm](https://github.com/OffchainLabs/prysm)'s own
types: the phase0 containers of its `v1alpha1` protos and the plain Go structs
it writes for the state, with the SSZ code Prysm generates for them. Built with
the `minimal` tag, as Prysm's own minimal-preset tests are, they take the
minimal preset. `fieldmap.go` walks each container by reflection to move it in
and out of serify's FieldMap. SSZ is positional, so Prysm's codec never needs
the spec's field names. Prysm records a different name in a `spec-name` tag
for `pubkey` only; the six other renames it makes are listed in
`untaggedRenames`.

Prysm has no `Eth1Block`, which its own `ssz_static` runner skips as unused, so
the worker declares that gap in `prysm/gaps.serify`, to be copied into the
imported suite. With it, the three clients agree on every phase0 vector:

```bash
cp examples/ssz/prysm/gaps.serify /tmp/phase0/prysm_gaps.serify
go run ./cmd/serify run --ref rust --cases /tmp/phase0 \
  examples/ssz/lighthouse examples/ssz/lodestar examples/ssz/prysm
```

Prysm's module needs Go 1.26.10.
