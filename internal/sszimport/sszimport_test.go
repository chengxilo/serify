// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package sszimport

import (
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
)

const (
	specsDir = "testdata/consensus-specs"
	testsDir = "testdata/consensus-spec-tests/tests/minimal/phase0/ssz_static"
)

func TestUnsnappy(t *testing.T) {
	for name, tc := range map[string]struct {
		block []byte
		want  string
	}{
		"literal":          {[]byte{3, 2 << 2, 'a', 'b', 'c'}, "abc"},
		"overlapping copy": {[]byte{6, 0, 'a', 1 | 0<<2 | 0<<5, 1, 0 << 2, 'b'}, "aaaaab"},
		"two-byte offset":  {[]byte{6, 1 << 2, 'x', 'y', 2 | 3<<2, 2, 0}, "xyxyxy"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := unsnappy(tc.block)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
		})
	}
}

func TestUnsnappyRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		block []byte
		want  string
	}{
		"no length":        {nil, "bad decoded length"},
		"short literal":    {[]byte{3, 2 << 2, 'a'}, "truncated literal"},
		"copy before data": {[]byte{4, 1, 1}, "outside the 0 bytes"},
		"length mismatch":  {[]byte{5, 2 << 2, 'a', 'b', 'c'}, "the header says 5"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := unsnappy(tc.block)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// Every fixture's serialized bytes decode to an SSZ encoding of the length its
// type takes: a Checkpoint is 40 bytes, an Attestation 228 and then its bits.
func TestUnsnappy_Vectors(t *testing.T) {
	for _, c := range []string{"Checkpoint/ssz_random/case_0", "Attestation/ssz_max/case_0"} {
		b, err := os.ReadFile(filepath.Join(testsDir, c, "serialized.ssz_snappy"))
		require.NoError(t, err)
		got, err := unsnappy(b)
		require.NoError(t, err)
		if strings.HasPrefix(c, "Checkpoint") {
			assert.Len(t, got, 40)
		} else {
			assert.Greater(t, len(got), 228)
		}
	}
}

func loadSpec(t *testing.T) *Spec {
	t.Helper()
	s, err := LoadSpec(specsDir, "minimal", "phase0")
	require.NoError(t, err)
	return s
}

func TestLoadSpec(t *testing.T) {
	s := loadSpec(t)
	assert.Equal(t, "uint64", s.Aliases["Slot"])
	assert.Equal(t, "Bytes32", s.Aliases["Root"])
	assert.Equal(t, []Field{{"epoch", "Epoch"}, {"root", "Root"}}, s.Containers["Checkpoint"])
	assert.Equal(t, "Vector[Gwei, EPOCHS_PER_SLASHINGS_VECTOR]", s.Containers["BeaconState"][14].Type,
		"a trailing comment is not part of the type")

	for expr, want := range map[string]string{
		"MAX_VALIDATORS_PER_COMMITTEE":             "2048", // the preset's value
		"SLOTS_PER_HISTORICAL_ROOT":                "64",   // the minimal preset's, not mainnet's 8192
		"DEPOSIT_CONTRACT_TREE_DEPTH + 1":          "33",   // a constant: uint64(2**5)
		"MAX_ATTESTATIONS * SLOTS_PER_EPOCH":       "1024", // two preset values
		"VALIDATOR_REGISTRY_LIMIT":                 "1099511627776",
		"2**64 - 1":                                "18446744073709551615",
		"(EPOCHS_PER_ETH1_VOTING_PERIOD * 2) // 4": "2",
	} {
		v, err := s.Eval(expr)
		require.NoError(t, err, expr)
		assert.Equal(t, want, v.String(), expr)
	}
	_, err := s.Eval("NO_SUCH_CONSTANT")
	assert.ErrorContains(t, err, "no constant or preset value NO_SUCH_CONSTANT")
}

func TestLoadSpec_UnknownFork(t *testing.T) {
	_, err := LoadSpec(specsDir, "minimal", "phase9")
	assert.ErrorContains(t, err, `unknown fork "phase9"`)
}

func TestSerifyType(t *testing.T) {
	s := loadSpec(t)
	for expr, want := range map[string]string{
		"uint64":                                "uint64",
		"uint256":                               "int[0..2^256-1]",
		"boolean":                               "bool",
		"Bytes32":                               "bytes[32]",
		"Bitvector[JUSTIFICATION_BITS_LENGTH]":  "bits[4]",
		"Bitlist[MAX_VALIDATORS_PER_COMMITTEE]": "bits[..2048]",
		"Vector[Root, SLOTS_PER_HISTORICAL_ROOT]":   "list<Root>[64]",
		"List[Validator, VALIDATOR_REGISTRY_LIMIT]": "list<Validator>[..1099511627776]",
		"Vector[byte, 3]":                           "bytes[3]",
		"ByteList[7]":                               "bytes[..7]",
	} {
		got, err := s.serifyType(expr, map[string]bool{})
		require.NoError(t, err, expr)
		assert.Equal(t, want, got, expr)
	}
	_, err := s.serifyType("Union[None, uint8]", map[string]bool{})
	assert.ErrorContains(t, err, "unknown SSZ type constructor Union")
	_, err = s.serifyType("Shrubbery", map[string]bool{})
	assert.ErrorContains(t, err, "unknown SSZ type Shrubbery")
}

func TestUnpackBits(t *testing.T) {
	vec := &shape{kind: shapeBits, fixed: true, n: big.NewInt(4)}
	got, err := unpackBits([]byte{0b0101}, vec)
	require.NoError(t, err)
	assert.Equal(t, "1010", got, "least significant bit first")

	list := &shape{kind: shapeBits, n: big.NewInt(2048)}
	got, err = unpackBits([]byte{0b101101}, list)
	require.NoError(t, err)
	assert.Equal(t, "10110", got, "the highest set bit is the delimiter")
	got, err = unpackBits([]byte{1}, list)
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = unpackBits([]byte{0xff, 0x01}, list)
	require.NoError(t, err)
	assert.Equal(t, "11111111", got)

	_, err = unpackBits([]byte{0xff, 0}, list)
	assert.ErrorContains(t, err, "never zero")
	_, err = unpackBits([]byte{1, 0}, vec)
	assert.ErrorContains(t, err, "a Bitvector[4] is 1 bytes")
}

// The imported suite loads, and holds each vector as a case whose value and
// expected bytes are the vector's.
func TestImport(t *testing.T) {
	out := filepath.Join(t.TempDir(), "suite")
	require.NoError(t, Import(Options{
		SpecsDir: specsDir, TestsDir: testsDir, Preset: "minimal", Fork: "phase0",
		Types: []string{"Checkpoint", "Attestation"}, Reference: "go", Out: out,
	}))

	set, err := conf.LoadSuite(out)
	require.NoError(t, err)
	require.Len(t, set.Types, 2)
	byName := map[string]*conf.CasesFile{}
	for _, ty := range set.Types {
		byName[ty.TypeName] = ty
	}
	att := byName["Attestation"]
	require.NotNil(t, att)
	names := make([]string, len(att.Cases))
	for i, c := range att.Cases {
		names[i] = c.Name
	}
	assert.Equal(t, []string{"ssz_max_case_0", "ssz_nil_case_0", "ssz_random_case_0", "ssz_zero_case_0"}, names)

	maxCase := att.Cases[0]
	data := maxCase.Data.(map[string]any)
	assert.Equal(t, "1111", data["aggregation_bits"], "0x1f: four bits under the delimiter, its highest set bit")
	assert.Equal(t, uint64(18446744073709551615), data["data"].(map[string]any)["slot"])
	raw, err := os.ReadFile(filepath.Join(testsDir, "Attestation/ssz_max/case_0/serialized.ssz_snappy"))
	require.NoError(t, err)
	want, err := unsnappy(raw)
	require.NoError(t, err)
	assert.Equal(t, want, maxCase.Expects["ssz"].Bytes)
	assert.Equal(t, "48a7484da13b8377a85a90380b898c9891c709fcb8a6b1704d25c9dc47c9caa6", hex.EncodeToString(maxCase.Expects["ssz_root"].Bytes))
	assert.True(t, att.OneWay["ssz_root"])

	text, err := os.ReadFile(filepath.Join(out, ".serify"))
	require.NoError(t, err)
	assert.Contains(t, string(text), "suite { reference: go }")
	assert.Contains(t, string(text), "aggregation_bits: bits[..2048],")
	assert.NotContains(t, string(text), "type BeaconState", "only the types under test and what they use")
}

// Every phase0 type the fixtures hold imports, the specs' validator.md ones
// (Eth1Block, AggregateAndProof) included, and the suite loads.
func TestImport_AllPhase0(t *testing.T) {
	out := filepath.Join(t.TempDir(), "suite")
	require.NoError(t, Import(Options{SpecsDir: specsDir, TestsDir: testsDir, Preset: "minimal", Fork: "phase0", Out: out}))
	set, err := conf.LoadSuite(out)
	require.NoError(t, err)
	assert.Len(t, set.Types, 27)
}

func TestImport_Rejects(t *testing.T) {
	base := Options{SpecsDir: specsDir, TestsDir: testsDir, Preset: "minimal", Fork: "phase0"}

	o := base
	o.Out = filepath.Join(t.TempDir(), "suite")
	o.Types = []string{"Shrubbery"}
	assert.ErrorContains(t, Import(o), "holds no vectors for Shrubbery")

	o = base
	o.Out = t.TempDir()
	assert.ErrorContains(t, Import(o), "already exists")
}
