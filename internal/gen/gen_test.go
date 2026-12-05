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
	"github.com/chengxilo/serify/internal/proto"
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

func loadSuite(t *testing.T, src string) *conf.CasesSet {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "suite")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".serify"), []byte(src), 0o644))
	set, err := conf.LoadSuite(dir)
	require.NoError(t, err)
	return set
}

// sources returns each type's generated cases as their sources, joined.
func sources(t *testing.T, o Options, src string) map[string]string {
	t.Helper()
	set := loadSuite(t, src)
	_, err := AddRandom(set, o)
	require.NoError(t, err)
	out := map[string]string{}
	for _, ty := range set.Types {
		var b strings.Builder
		for _, c := range ty.Cases {
			if c.Source != "" {
				b.WriteString(c.Source + "\n")
			}
		}
		out[ty.TypeName] = b.String()
	}
	return out
}

func TestAddRandom_EveryKind(t *testing.T) {
	set := loadSuite(t, everyKind)
	_, err := AddRandom(set, Options{Count: 200, Seed: 3, MaxLen: 6})
	require.NoError(t, err)
	counts := map[string]int{}
	for _, ty := range set.Types {
		counts[ty.Name] = len(ty.Cases)
		for _, c := range ty.Cases[len(ty.Cases)-200:] {
			assert.True(t, strings.HasPrefix(c.Source, "case "+c.Name+" = "), c.Source)
			assert.NotNil(t, c.Data)
		}
	}
	assert.Equal(t, map[string]int{"all": 200, "point": 201}, counts, "the hand-written case is kept")
}

// A value's wire form printed back as a literal decodes to the same value:
// what a failure shows is what was tested.
func TestAddRandom_LiteralOfWireForm(t *testing.T) {
	set := loadSuite(t, everyKind)
	_, err := AddRandom(set, Options{Count: 300, Seed: 8, MaxLen: 5})
	require.NoError(t, err)
	all := set.Type("All")
	for _, c := range all.Cases {
		wire, err := proto.EncodeData(c.Data, all.Root)
		require.NoError(t, err)
		lit, err := proto.Literal(wire, all.Root)
		require.NoError(t, err, c.Source)
		back, err := conf.DecodeLiteral(all.Root, c.Name, lit)
		require.NoError(t, err, lit)
		again, err := proto.EncodeData(back, all.Root)
		require.NoError(t, err)
		require.Equal(t, wire, again, "%s\nprinted as %s", c.Source, lit)
	}
}

func TestAddRandom_Repeatable(t *testing.T) {
	o := Options{Count: 5, Seed: 9, MaxLen: 4}
	first := sources(t, o, everyKind)
	assert.Equal(t, first, sources(t, o, everyKind), "the same seed draws the same cases")

	o.Seed = 10
	assert.NotEqual(t, first["All"], sources(t, o, everyKind)["All"])

	o.Seed = 9
	set := loadSuite(t, everyKind)
	set.Types = []*conf.CasesFile{set.Type("Point")}
	_, err := AddRandom(set, o)
	require.NoError(t, err)
	var points strings.Builder
	for _, c := range set.Types[0].Cases[1:] {
		points.WriteString(c.Source + "\n")
	}
	assert.Equal(t, first["Point"], points.String(), "testing fewer types leaves a type's cases unchanged")
}

func TestAddRandom_Rejects(t *testing.T) {
	set := loadSuite(t, everyKind)
	assert.ErrorContains(t, addErr(set, Options{Count: 0}), "count must be at least 1")
	assert.ErrorContains(t, addErr(set, Options{Count: 1, MaxLen: -1}), "max length must not be negative")

	pattern := loadSuite(t, "format bin\ntype Code = { code: string[3] ~ /[A-Z]+/ }\ntest Code {\n  formats: bin(bytes)\n}\n")
	assert.ErrorContains(t, addErr(pattern, Options{Count: 1}), "cannot generate a string matching")
}

// Every value lies in each worker's domain: a library without NaN or infinity
// is never handed one, and a narrower integer domain bounds every draw.
func TestAddRandom_Domains(t *testing.T) {
	finite, err := idl.ParseDomain("float32", "[finite]")
	require.NoError(t, err)
	safe, err := idl.ParseDomain("uint64", "[..2^53-1]")
	require.NoError(t, err)
	out := sources(t, Options{Count: 300, Seed: 4, MaxLen: 4,
		Domains: []conf.Domains{{"float32": finite}, {"uint64": safe}}}, everyKind)["All"]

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

func addErr(set *conf.CasesSet, o Options) error {
	_, err := AddRandom(set, o)
	return err
}
