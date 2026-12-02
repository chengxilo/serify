Copied unchanged, as fixtures for the importer's tests:

- `consensus-specs/`: from [ethereum/consensus-specs](https://github.com/ethereum/consensus-specs) v1.5.0, under CC0 (`consensus-specs/LICENSE`).
- `consensus-spec-tests/`: `ssz_static` vectors (`ssz_random/case_0` of every phase0 type, and a few more of `Checkpoint` and `Attestation`) from [ethereum/consensus-spec-tests](https://github.com/ethereum/consensus-spec-tests) v1.5.0, under the MIT License (`consensus-spec-tests/LICENSE`).

addlicense skips this directory (`.githooks/pre-commit`, `.github/workflows/ci.yml`): none of it is this project's to license.
