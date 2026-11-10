// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gapsSuite is a two-case suite tested in two formats, with go as the
// reference, plus one gaps file per entry of files (language → body).
func gapsSuite(t *testing.T, files map[string]string) (string, *CasesSet) {
	t.Helper()
	dir := suite(t, "type Reading = { v: float64 }\n", map[string]string{
		"reading.yaml": "type: Reading\nformats:\n  - name: binary\n    oracle: bytes\n" +
			"  - name: json\n    oracle: semantic\ncases:\n" +
			"  - name: finite\n    data: { v: 1.5 }\n  - name: nan\n    data: { v: .nan }\n",
	})
	mustWrite(t, filepath.Join(dir, "_config.yaml"), "reference_language: go\nformats: [binary, json]\n")
	if len(files) > 0 {
		require.NoError(t, os.Mkdir(filepath.Join(dir, GapsDir), 0o755))
	}
	for l, body := range files {
		mustWrite(t, filepath.Join(dir, GapsDir, l+".yaml"), body)
	}
	set, err := LoadSuite(dir)
	require.NoError(t, err)
	return dir, set
}

func TestLoadGaps_NoDirectoryDeclaresNothing(t *testing.T) {
	dir, set := gapsSuite(t, nil)
	gaps, err := LoadGaps(dir, set)
	require.NoError(t, err)
	assert.Empty(t, gaps, "without gaps/ every worker must cover everything")
}

func TestLoadGaps_EveryGranularity(t *testing.T) {
	dir, set := gapsSuite(t, map[string]string{
		"elixir": `
cases:
  reading/nan: "BEAM floats have no NaN"
`,
		"python": `
types:
  reading: "no decoder for it yet"
`,
		"php": `
formats:
  reading/json: "ext-json rewrites floats"
operations:
  deserialize:
    reading: "the SDK only encodes"
`,
	})
	gaps, err := LoadGaps(dir, set)
	require.NoError(t, err)

	r, ok := gaps["elixir"].CaseReason("reading", "nan")
	assert.True(t, ok)
	assert.Equal(t, "BEAM floats have no NaN", r)
	_, ok = gaps["elixir"].CaseReason("reading", "finite")
	assert.False(t, ok, "a case gap names one case")
	_, ok = gaps["elixir"].SkipReason("reading", "binary", "serialize")
	assert.False(t, ok, "a case gap does not excuse a skipped type")

	_, ok = gaps["python"].SkipReason("reading", "json", "deserialize")
	assert.True(t, ok, "a type gap covers every format and direction")

	_, ok = gaps["php"].SkipReason("reading", "json", "serialize")
	assert.True(t, ok)
	_, ok = gaps["php"].SkipReason("reading", "binary", "serialize")
	assert.False(t, ok, "a format gap names one format")
	_, ok = gaps["php"].SkipReason("reading", "binary", "deserialize")
	assert.True(t, ok, "an operation gap covers its direction in every format")
}

func TestLoadGaps_Errors(t *testing.T) {
	tests := []struct {
		name, lang, body, want string
	}{
		{"no reason", "elixir", "cases:\n  reading/nan: \"\"\n", "cases: reading/nan needs a reason"},
		{"unknown type", "elixir", "types:\n  telemetry: x\n", `"telemetry" is not a tested type`},
		{"unknown case", "elixir", "cases:\n  reading/inf: x\n", `reading has no case "inf"`},
		{"unknown format", "php", "formats:\n  reading/cbor: x\n", `reading is not tested in "cbor"`},
		{"bad key", "php", "formats:\n  reading: x\n", `"reading" must be written type/format`},
		{"bad operation", "php", "operations:\n  encode:\n    reading: x\n", `"encode" is not an operation`},
		{"typo'd section", "php", "case:\n  reading/nan: x\n", "field case not found"},
		{"a list, not reasons", "php", "types:\n  - reading\n", "cannot unmarshal"},
		{"not a language", "elxir", "types:\n  reading: x\n", `"elxir" is not a language`},
		{"the reference", "go", "cases:\n  reading/nan: x\n", "go is the reference language and must cover every case"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir, set := gapsSuite(t, map[string]string{tc.lang: tc.body})
			_, err := LoadGaps(dir, set)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestLoadGaps_EmptyFileDeclaresNothing(t *testing.T) {
	dir, set := gapsSuite(t, map[string]string{"go": ""})
	gaps, err := LoadGaps(dir, set)
	require.NoError(t, err, "an empty file is allowed, even for the reference")
	_, ok := gaps["go"].SkipReason("reading", "binary", "serialize")
	assert.False(t, ok)
}
