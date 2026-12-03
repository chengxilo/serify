// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package gen

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
)

// everyKind declares a type of every kind the generator draws, with the
// refinements it has to respect. Generate loads what it writes, and loading
// checks each value against its type and refinements.
const everyKind = `
suite { reference: go }
format bin

type Pct = uint8[0..100]
type Point = { x: int16, y: int16 }
type Shape = dot | circle(uint32) | poly(list<Point>[3..5])
type Color = red | green | blue
type Tree = { value: int32, children: list<Tree> }

type All = {
  u8: uint8, u16: uint16, u32: uint32, u64: uint64, u128: uint128,
  i8: int8, i16: int16, i32: int32, i64: int64, i128: int128,
  big: int, ranged: int[-5..5, 1000..2^70], pct: Pct[10..20],
  f16: float16, bf16: bfloat16, f32: float32, f64: float64[finite],
  flag: bool, name: string[1..8], blob: bytes[..4], digest: bytes[32],
  flags: bits[..12], fixed_bits: bits[4],
  items: list<uint64>[..3], pair: list<Point>[2],
  maybe: option<string>, nested: option<option<uint8>>,
  dict: map<string, Color>, by_point: map<Point, bool>, ordered: omap<uint16, string>,
  tags: set<uint8>, counts: bag<int8>,
  shape: Shape, color: Color, tree: Tree,
}

test All {
  formats: bin(bytes)
}

test Point {
  formats: bin(bytes)

  case origin = { x: 0, y: 0 }
}
`

func writeSuite(t *testing.T, src string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "suite")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".serify"), []byte(src), 0o644))
	return dir
}

func generate(t *testing.T, o Options) string {
	t.Helper()
	o.Out = filepath.Join(t.TempDir(), "out")
	require.NoError(t, Generate(o))
	b, err := os.ReadFile(filepath.Join(o.Out, ".serify"))
	require.NoError(t, err)
	return string(b)
}

func TestGenerate_EveryKind(t *testing.T) {
	cases := writeSuite(t, everyKind)
	out := filepath.Join(t.TempDir(), "out")
	require.NoError(t, Generate(Options{Cases: cases, Out: out, Count: 200, Seed: 3, MaxLen: 6}))

	set, err := conf.LoadSuite(out)
	require.NoError(t, err)
	counts := map[string]int{}
	for _, ty := range set.Types {
		counts[ty.Name] = len(ty.Cases)
	}
	assert.Equal(t, map[string]int{"all": 200, "point": 201}, counts, "the hand-written case is kept")
}

func TestGenerate_Repeatable(t *testing.T) {
	cases := writeSuite(t, everyKind)
	o := Options{Cases: cases, Count: 5, Seed: 9, MaxLen: 4}
	first := generate(t, o)
	assert.Equal(t, first, generate(t, o), "the same seed writes the same cases")

	o.Seed = 10
	assert.NotEqual(t, first, generate(t, o))

	o.Seed = 9
	o.Types = []string{"Point"}
	points := generate(t, o)
	assert.NotContains(t, points[strings.Index(points, "test All"):strings.Index(points, "test Point")], CasePrefix,
		"a type left out gets no cases")
	pointCases := func(s string) string { return s[strings.Index(s, "test Point"):] }
	assert.Equal(t, pointCases(first), pointCases(points), "choosing types leaves a type's cases unchanged")
}

func TestGenerate_Rejects(t *testing.T) {
	cases := writeSuite(t, everyKind)
	out := func() string { return filepath.Join(t.TempDir(), "out") }

	assert.ErrorContains(t, Generate(Options{Cases: cases, Out: out(), Count: 0}), "count must be at least 1")
	assert.ErrorContains(t, Generate(Options{Cases: cases, Out: cases, Count: 1}), "already exists")
	assert.ErrorContains(t, Generate(Options{Cases: cases, Out: out(), Count: 1, Types: []string{"Shape"}}),
		"the suite has no test for Shape")

	pattern := writeSuite(t, "format bin\ntype Code = { code: string[3] ~ /[A-Z]+/ }\ntest Code {\n  formats: bin(bytes)\n}\n")
	assert.ErrorContains(t, Generate(Options{Cases: pattern, Out: out(), Count: 1}), "cannot generate a string matching")

	taken := writeSuite(t, "format bin\ntype P = { x: uint8 }\ntest P {\n  formats: bin(bytes)\n  case random_2 = { x: 1 }\n}\n")
	assert.ErrorContains(t, Generate(Options{Cases: taken, Out: out(), Count: 3}), "already has a case random_2")
}

// A test block closed on the line of its last case still takes the new cases.
func TestGenerate_BraceAfterCase(t *testing.T) {
	cases := writeSuite(t, "format bin\ntype P = { x: uint8 }\ntest P { formats: bin(bytes)\n  case one = { x: 1 } }\n")
	out := generate(t, Options{Cases: cases, Count: 2, Seed: 1})
	assert.Contains(t, out, "case one = { x: 1 } \n  case random_1 = ")
	assert.Regexp(t, `case random_2 = \{ x: \d+ \}\n}\n$`, out)
}

// Every value lies in each worker's domain: a library without NaN or infinity
// is never handed one, and a narrower integer domain bounds every draw.
func TestGenerate_Domains(t *testing.T) {
	finite, err := idl.ParseDomain("float32", "[finite]")
	require.NoError(t, err)
	safe, err := idl.ParseDomain("uint64", "[..2^53-1]")
	require.NoError(t, err)
	out := generate(t, Options{
		Cases: writeSuite(t, everyKind), Count: 300, Seed: 4, MaxLen: 4,
		Domains: []conf.Domains{{"float32": finite}, {"uint64": safe}},
	})

	assert.NotRegexp(t, `f32: (nan|inf|-inf),`, out)
	u64s := regexp.MustCompile(`u64: (\d+),`).FindAllStringSubmatch(out, -1)
	require.Len(t, u64s, 300)
	for _, m := range u64s {
		n, err := strconv.ParseUint(m[1], 10, 64)
		require.NoError(t, err)
		assert.LessOrEqual(t, n, uint64(1)<<53-1)
	}
	assert.Regexp(t, `f16: (nan|inf|-inf),`, out, "a scalar outside every domain keeps its specials")
}
