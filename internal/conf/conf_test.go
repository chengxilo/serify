// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// suite writes a .serify file and any number of case files (name → body) into
// a fresh directory.
func suite(t *testing.T, types string, caseFiles map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "types.serify"), types)
	for name, body := range caseFiles {
		mustWrite(t, filepath.Join(dir, name), body)
	}
	return dir
}

const oneCase = "formats:\n  - name: binary\n    oracle: bytes\ncases:\n  - name: c1\n    data:\n"

func TestLoadSuite_TypesAreSharedAcrossTheSuite(t *testing.T) {
	dir := suite(t, `
type Address = { street: string, zip: uint32 }
type Label   = { value: string, priority: uint32 }
type Buyer   = { id: uint64, home: Address }
type Order   = { tag: Label, who: Buyer }
`, map[string]string{
		"order.yaml": "type: Order\n" + oneCase +
			"      tag: { value: x, priority: 1 }\n      who: { id: 7, home: { street: s, zip: 1 } }\n",
	})
	set, err := LoadSuite(dir)
	require.NoError(t, err)
	require.Len(t, set.Types, 1)
	order := set.Types[0]
	assert.Equal(t, "order", order.Name)
	assert.Equal(t, "Order", order.TypeName)

	who := order.Schema[1].Type
	require.Equal(t, kind.Struct, who.Base)
	assert.Equal(t, "Buyer", who.Name)
	home := who.Fields[1].Type
	assert.Equal(t, kind.Struct, home.Base, "a record nested two deep is inlined")
	assert.Equal(t, "Address", home.Name)
}

func TestLower(t *testing.T) {
	s, err := idl.Parse("t.serify", []byte(`
type Point  = { x: int32, y: int32 }
type Status = idle | busy
type Shape  = dot | circle(float64) | at(Point)
type Pct    = uint8[0..100]
type Bytes4 = list<uint8>
type T = {
  a: uint64,
  b: list<string>,
  c: option<Point>,
  d: map<Status, uint32>,
  e: Status,
  f: Shape,
  g: list<uint32>[4],
  h: Pct,
  i: Pct[0..50],
  j: Bytes4[4],
  k: list<uint8>[1..4],
}
`))
	require.NoError(t, err)
	tt := lowerDecl(s, s.Lookup("T"))
	want := map[string]string{
		"a": "uint64",
		"b": "list<string>",
		"c": "optional<struct>",
		"d": "map<enum<idle,busy>,uint32>",
		"e": "enum<idle,busy>",
		"f": "sum<dot, circle: float64, at: struct>",
		"g": "array<uint32,4>",
		"h": "uint8",
		"i": "uint8",
		"j": "array<uint8,4>",
		"k": "list<uint8>",
	}
	byName := map[string]FieldType{}
	for _, f := range tt.Fields {
		byName[f.Name] = f.Type
		assert.Equal(t, want[f.Name], f.Type.String(), "field %s: the wire spelling is unchanged by the IDL", f.Name)
	}

	assert.Nil(t, byName["f"].Variants[0].Type, "an arm without a payload stays a unit variant")
	assert.Equal(t, "Point", byName["f"].Variants[2].Type.Name)
	assert.Empty(t, byName["g"].Refine, "an exact length is the array itself, not a refinement on it")
	require.Len(t, byName["h"].Refine, 1, "an alias's refinement follows it to the use site")
	assert.Equal(t, "[0..100]", byName["h"].Refine[0].Src)
	require.Len(t, byName["i"].Refine, 2, "a use site refines an alias further; both apply")
	require.Len(t, byName["k"].Refine, 1, "a length range keeps the list a list")
}

// The wire carries a sum under test as {value: <arm>}; case data writes it
// directly.
func TestTypeUnderTest_Sum(t *testing.T) {
	dir := suite(t, "type Channel = silent | sms(string)\n", map[string]string{
		"channel.yaml": "type: Channel\nformats:\n  - name: binary\n    oracle: bytes\ncases:\n" +
			"  - name: quiet\n    data: silent\n  - name: text\n    data: { sms: hi }\n",
	})
	set, err := LoadSuite(dir)
	require.NoError(t, err)
	ch := set.Types[0]
	require.Len(t, ch.Schema, 1)
	assert.Equal(t, "value", ch.Schema[0].Name)
	assert.Equal(t, kind.Sum, ch.Schema[0].Type.Base)
	assert.Equal(t, kind.Sum, ch.Root.Base)
	assert.Equal(t, map[string]any{"value": map[string]any{"silent": nil}}, ch.Cases[0].Data)
	assert.Equal(t, map[string]any{"value": map[string]any{"sms": "hi"}}, ch.Cases[1].Data)
}

func TestTypeUnderTest_MustBeRecordOrSum(t *testing.T) {
	dir := suite(t, "type Port = uint16[1..65535]\n", map[string]string{"port.yaml": "type: Port\n" + oneCase + "      x: 1\n"})
	_, err := LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a tested type must be a record or a sum")
}

// The name on the wire and in test ids is the declared name in snake_case,
// whatever the case file is called.
func TestWireNameIsSnakeCase(t *testing.T) {
	dir := suite(t, "type LineItem = { sku: string }\n", map[string]string{"items.yaml": "type: LineItem\n" + oneCase + "      sku: a\n"})
	set, err := LoadSuite(dir)
	require.NoError(t, err)
	assert.Equal(t, "line_item", set.Types[0].Name)
	assert.Equal(t, []string{"line_item/binary/c1"}, set.TestIDs())
}

func TestTwoCaseFilesForOneType(t *testing.T) {
	body := "type: User\n" + oneCase + "      id: 1\n"
	dir := suite(t, "type User = { id: uint32 }\n", map[string]string{"a.yaml": body, "b.yaml": body})
	_, err := LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "both test User")
}

func TestCaseFile_Type(t *testing.T) {
	for body, want := range map[string]string{
		oneCase + "      id: 1\n":                  "missing `type:`",
		"type: Nope\n" + oneCase + "      id: 1\n": "type Nope is not declared in any .serify file",
	} {
		dir := suite(t, "type User = { id: uint32 }\n", map[string]string{"u.yaml": body})
		_, err := LoadSuite(dir)
		if assert.Error(t, err) {
			assert.Contains(t, err.Error(), want)
		}
	}
}

func TestLoadSuite_NeedsSerifyFiles(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "u.yaml"), "type: User\n"+oneCase+"      id: 1\n")
	_, err := LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no .serify files")
}

func TestLoadSuite_ReportsIDLErrorsWithPositions(t *testing.T) {
	dir := suite(t, "type User = { id: Nope }\n", map[string]string{"u.yaml": "type: User\n" + oneCase + "      id: 1\n"})
	_, err := LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "types.serify:1:19: unknown type Nope")
}

// A case file with no cases yet is a type someone is about to write cases for:
// `serify schema` still serves it, a run has nothing to do with it.
func TestCaseFileWithoutCases(t *testing.T) {
	dir := suite(t, "type User = { id: uint32 }\ntype Pet = { name: string }\n", map[string]string{
		"user.yaml": "type: User\n" + oneCase + "      id: 1\n",
		"pet.yaml":  "type: Pet\nformats:\n  - name: binary\n    oracle: bytes\n",
	})
	files, err := LoadCaseFiles(dir)
	require.NoError(t, err)
	assert.Len(t, files, 2)
	set, err := LoadSuite(dir)
	require.NoError(t, err)
	require.Len(t, set.Types, 1)
	assert.Equal(t, "user", set.Types[0].Name)
}

func TestDuplicateCaseName(t *testing.T) {
	dir := suite(t, "type User = { id: uint32 }\n", map[string]string{
		"u.yaml": "type: User\nformats:\n  - name: binary\n    oracle: bytes\ncases:\n" +
			"  - name: a\n    data: { id: 1 }\n  - name: a\n    data: { id: 2 }\n",
	})
	_, err := LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `case "a" appears twice`)
}

// An unknown top-level key is an error: YAML drops what it does not recognise,
// so a misspelled section would silently read as nothing to test.
func TestCheckKeys(t *testing.T) {
	assert.NoError(t, checkKeys("t.yaml", []byte("type: T\nformats: []\ncases: []\n")))
	assert.NoError(t, checkKeys("t.yaml", []byte("_anchors: x\ntype: T\n")), "underscore keys are scratch space")

	err := checkKeys("t.yaml", []byte("type: T\nfeilds: x\n"))
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "unknown key feilds")
	}
	// The type sections a case file used to carry point at where types live now.
	for _, k := range []string{"fields", "variants", "import", "transparent"} {
		err := checkKeys("t.yaml", []byte(k+": x\n"))
		if assert.Error(t, err, k) {
			assert.Contains(t, err.Error(), "declare the type in a .serify file", k)
		}
	}
}

func TestLoadSuite_Directory(t *testing.T) {
	set, err := LoadSuite(filepath.Join("..", "..", "examples", "appdata", "cases"))
	require.NoError(t, err, "LoadSuite: %v", err)
	byName := map[string]*CasesFile{}
	for _, ty := range set.Types {
		byName[ty.Name] = ty
	}
	require.Contains(t, byName, "customer")
	require.Contains(t, byName, "order")

	// The shared Address is inlined as a struct in both types that use it.
	for _, ty := range []string{"customer", "order"} {
		found := false
		var walk func(ft FieldType)
		walk = func(ft FieldType) {
			if ft.Name == "Address" && ft.Base == kind.Struct && len(ft.Fields) == 5 {
				found = true
			}
			for _, f := range ft.Fields {
				walk(f.Type)
			}
			if ft.Elem != nil {
				walk(*ft.Elem)
			}
		}
		walk(byName[ty].Root)
		assert.True(t, found, "type %s: shared Address not inlined", ty)
	}
	assert.NotEmpty(t, byName["order"].Cases)
}

// The oracle is per (type, format), not per format. This is the case that
// forced the move: two types share the format name "binary" and want opposite
// verdicts — the one holding a map<K,V> compares by value, while the map-free
// one keeps byte parity, which is the only place cross-language byte agreement
// is actually checked. Resolving per format could not express this.
func TestOracleIsPerTypeNotPerFormat(t *testing.T) {
	dir := suite(t, "type WithMap = { m: map<string, uint32> }\ntype NoMap = { x: uint32 }\n", map[string]string{
		"_config.yaml": "formats:\n  - binary\n",
		"withmap.yaml": "type: WithMap\nformats:\n  - name: binary\n    oracle: semantic\n" +
			"cases:\n  - name: c1\n    data:\n      m: {a: 1}\n",
		"nomap.yaml": "type: NoMap\n" + oneCase + "      x: 1\n",
	})
	set, err := LoadSuite(dir)
	require.NoError(t, err, "LoadSuite: %v", err)

	byName := map[string]*CasesFile{}
	for _, ty := range set.Types {
		byName[ty.Name] = ty
	}
	require.Contains(t, byName, "with_map")
	require.Contains(t, byName, "no_map")
	assert.Equal(t, OracleSemantic, byName["with_map"].OracleFor("binary"),
		"the map-bearing type must resolve binary to semantic")
	assert.Equal(t, OracleBytes, byName["no_map"].OracleFor("binary"),
		"the map-free type must keep binary on bytes, sharing the name changes nothing")
}

// Declaring the oracle is mandatory: a bare name is a load error naming the
// format and showing the fix, rather than a verdict chosen silently.
func TestOracleMustBeDeclared(t *testing.T) {
	dir := suite(t, "type T = { x: uint32 }\n", map[string]string{
		"t.yaml": "type: T\nformats:\n  - binary\ncases:\n  - name: c1\n    data:\n      x: 1\n",
	})
	_, err := LoadSuite(dir)
	require.Error(t, err, "a bare format name must not load")
	assert.Contains(t, err.Error(), "must declare an oracle", "error = %v", err)
	assert.Contains(t, err.Error(), "binary", "the error must name the offending format; got %v", err)
}

func TestOracleUnknownValue(t *testing.T) {
	dir := suite(t, "type T = { x: uint32 }\n", map[string]string{
		"t.yaml": "type: T\nformats:\n  - name: binary\n    oracle: bogus\n" +
			"cases:\n  - name: c1\n    data:\n      x: 1\n",
	})
	_, err := LoadSuite(dir)
	require.Error(t, err, "LoadSuite error = %v, want unknown oracle", err)
	assert.Contains(t, err.Error(), "unknown oracle", "LoadSuite error = %v, want unknown oracle", err)
}

// _config.yaml declares the format-name universe only. An oracle there is an
// author reaching for the old per-format spelling, and is rejected rather than
// silently ignored — ignoring it would leave them believing they had set it.
func TestSuiteConfigRejectsOracle(t *testing.T) {
	dir := suite(t, "type T = { x: uint32 }\n", map[string]string{
		"_config.yaml": "formats:\n  - name: binary\n    oracle: semantic\n",
		"t.yaml":       "type: T\n" + oneCase + "      x: 1\n",
	})
	_, err := LoadSuite(dir)
	require.Error(t, err, "an oracle in the registry must be rejected")
	assert.Contains(t, err.Error(), "oracles belong in each case file", "error = %v", err)
}
