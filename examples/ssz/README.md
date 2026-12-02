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

The Go and Rust workers implement the types. They also pass the consensus
clients' own `ssz_static` vectors for `Checkpoint` and `Attestation`, which
[`serify import ssz`](../../README.md#serify-import-ssz) turns into a suite:

```bash
go run ./cmd/serify import ssz --specs <consensus-specs> \
  --tests <consensus-spec-tests>/tests/minimal/phase0/ssz_static \
  --preset minimal --fork phase0 --type Checkpoint --type Attestation \
  --reference go --out /tmp/ssz-cases
go run ./cmd/serify run --cases /tmp/ssz-cases examples/ssz/go examples/ssz/rust
```

`hash_tree_root` as a format is the next step
([docs/spec/ssz.md](../../docs/spec/ssz.md)).
