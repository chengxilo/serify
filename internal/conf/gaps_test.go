// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gapsSuite is a two-case suite tested in two formats, with go as the
// reference, plus the extra text given.
func gapsSuite(t *testing.T, extra string) (*CasesSet, error) {
	t.Helper()
	return load(t, `
type Reading = { v: float64 }
test Reading {
  formats: binary(bytes), json(semantic)
  case finite = { v: 1.5 }
  case nan = { v: nan }
}
`+extra)
}

func TestGaps_NoneDeclared(t *testing.T) {
	set, err := gapsSuite(t, "")
	require.NoError(t, err)
	assert.Empty(t, set.Gaps, "without gaps blocks every worker must cover everything")
}

func TestGaps_EveryGranularity(t *testing.T) {
	set, err := gapsSuite(t, `
gaps elixir {
  case Reading.nan: "BEAM floats have no NaN"
}
gaps python {
  type Reading: "no decoder for it yet"
}
gaps php {
  format Reading.json: "ext-json rewrites floats"
  deserialize Reading: "the SDK only encodes"
}
`)
	require.NoError(t, err)

	r, ok := set.Gaps["elixir"].CaseReason("reading", "nan")
	assert.True(t, ok)
	assert.Equal(t, "BEAM floats have no NaN", r)
	_, ok = set.Gaps["elixir"].CaseReason("reading", "finite")
	assert.False(t, ok, "a case gap names one case")
	_, ok = set.Gaps["elixir"].SkipReason("reading", "binary", "serialize")
	assert.False(t, ok, "a case gap does not excuse a skipped type")

	_, ok = set.Gaps["python"].SkipReason("reading", "json", "deserialize")
	assert.True(t, ok, "a type gap covers every format and direction")

	_, ok = set.Gaps["php"].SkipReason("reading", "json", "serialize")
	assert.True(t, ok)
	_, ok = set.Gaps["php"].SkipReason("reading", "binary", "serialize")
	assert.False(t, ok, "a format gap names one format")
	_, ok = set.Gaps["php"].SkipReason("reading", "binary", "deserialize")
	assert.True(t, ok, "an operation gap covers its direction in every format")
}

// A kind gap uses the protocol's name for the kind, and settles every type
// that holds it.
func TestGaps_Kind(t *testing.T) {
	set, err := gapsSuite(t, "gaps elixir {\n  kind float64: \"no IEEE floats\"\n}\n")
	require.NoError(t, err)
	r, ok := set.Gaps["elixir"].KindReason([]string{"float64"})
	assert.True(t, ok)
	assert.Equal(t, "float64: no IEEE floats", r)
	_, ok = set.Gaps["elixir"].KindReason([]string{"float64", "string"})
	assert.False(t, ok, "every kind a bind names must be declared")
	assert.NoError(t, CheckReference(&CasesSet{ReferenceLanguage: "go", Gaps: set.Gaps}))
	assert.Error(t, CheckReference(&CasesSet{ReferenceLanguage: "elixir", Gaps: set.Gaps}),
		"the reference cannot declare a kind gap either")
}

func TestGaps_Errors(t *testing.T) {
	tests := []struct{ extra, want string }{
		{"gaps elixir {\n  case Reading.nan: \"\"\n}\n", "a gap needs a reason"},
		{"gaps elixir {\n  type Telemetry: \"x\"\n}\n", "Telemetry is not tested in this suite"},
		{"gaps elixir {\n  case Reading.inf: \"x\"\n}\n", "Reading has no case inf"},
		{"gaps php {\n  format Reading.cbor: \"x\"\n}\n", "Reading is not tested in format cbor"},
		{"gaps php {\n  format Reading: \"x\"\n}\n", `expected ".", got ":"`},
		{"gaps php {\n  encode Reading: \"x\"\n}\n", `unknown gap "encode"`},
		{"gaps php {\n  type Reading: x\n}\n", "expected the reason, as a quoted string"},
		{"gaps elxir {\n  type Reading: \"x\"\n}\n", "gaps elxir: not a language"},
		{"gaps php {\n  kind int: \"x\"\n}\n", "gaps php: no tested type holds kind int (they hold float64, struct)"},
		{"gaps php {\n  kind float64: \"x\"\n  kind float64: \"y\"\n}\n", "this gap is already declared for php"},
		{"gaps php {\n  kind float64: \"\"\n}\n", "a gap needs a reason"},
		{"gaps php {\n  type Reading: \"x\"\n}\ngaps php {\n  type Reading: \"y\"\n}\n", "gaps for php are already declared"},
	}
	for _, tc := range tests {
		_, err := gapsSuite(t, tc.extra)
		if assert.Error(t, err, tc.extra) {
			assert.Contains(t, err.Error(), tc.want, tc.extra)
		}
	}
}

// The reference is checked once --ref has settled it, not at load.
func TestCheckReference(t *testing.T) {
	set, err := gapsSuite(t, "gaps go {\n  case Reading.nan: \"x\"\n}\n")
	require.NoError(t, err)
	err = CheckReference(set)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "go is the reference language and must cover every case")

	set.ReferenceLanguage = "rust"
	assert.NoError(t, CheckReference(set))
}

func TestKnownFailures(t *testing.T) {
	set, err := gapsSuite(t, "known_failures python {\n  Reading.json.nan: \"json has no NaN\"\n}\n")
	require.NoError(t, err)
	assert.Equal(t, map[string]map[string]string{"python": {"reading/json/nan": "json has no NaN"}}, set.KnownFails)

	_, err = gapsSuite(t, "known_failures python {\n  Reading.cbor.nan: \"x\"\n}\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Reading is not tested in format cbor")
}

// A known failure may name a kind of generated case in place of a case, for
// every case of that kind; a case's own number names no test.
func TestKnownFailures_GeneratedKind(t *testing.T) {
	set, err := gapsSuite(t, "known_failures go {\n  Reading.binary.malformed: \"lenient\"\n"+
		"  Reading.json.random: \"loses precision\"\n}\n")
	require.NoError(t, err)
	assert.Equal(t, map[string]map[string]string{"go": {
		"reading/binary/malformed": "lenient",
		"reading/json/random":      "loses precision",
	}}, set.KnownFails)

	_, err = gapsSuite(t, "known_failures go {\n  Reading.cbor.malformed: \"x\"\n}\n")
	assert.ErrorContains(t, err, "Reading is not tested in format cbor")
	_, err = gapsSuite(t, "known_failures go {\n  Reading.binary.malformed_3: \"x\"\n}\n")
	assert.ErrorContains(t, err, "Reading has no case malformed_3")
}

// The names of generated cases, and of their kinds, are not a suite's to use.
func TestReservedCaseNames(t *testing.T) {
	for name, want := range map[string]string{
		"random_1":    "names starting random_ are kept",
		"malformed_x": "names starting malformed_ are kept",
		"random":      "the name is kept for a known failure of every random case",
		"malformed":   "the name is kept for a known failure of every malformed case",
	} {
		_, err := load(t, "type R = { v: bool }\ntest R {\n  formats: binary(bytes)\n  case "+name+" = { v: true }\n}\n")
		assert.ErrorContains(t, err, want, name)
	}
}
