// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

// suiteHeader is the start of every test suite's .serify: a reference and the
// formats the tests below use.
const suiteHeader = "suite { reference: go }\nformat binary\nformat json\n"

// suite writes .serify (suiteHeader followed by body) and any other files
// (name → text) into a fresh directory.
func suite(t *testing.T, body string, others map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, idl.SuiteFile), suiteHeader+body)
	for name, text := range others {
		mustWrite(t, filepath.Join(dir, name), text)
	}
	return dir
}

func load(t *testing.T, body string) (*CasesSet, error) {
	t.Helper()
	return LoadSuite(suite(t, body, nil))
}

func TestLoadSuite_FilesShareOneScope(t *testing.T) {
	dir := suite(t, `
type Address = { street: string, zip: uint32 }
type Buyer   = { id: uint64, home: Address }
`, map[string]string{
		"order.serify": `
type Order = { who: Buyer, note: option<string> }

test Order {
  formats: binary(bytes), json(semantic)
  /// a buyer at home
  case placed = { who: { id: 7, home: { street: "Main", zip: 1 } }, note: null }
}
`,
	})
	set, err := LoadSuite(dir)
	require.NoError(t, err)
	assert.Equal(t, "go", set.ReferenceLanguage)
	assert.Equal(t, []string{"binary", "json"}, set.Formats)
	require.Len(t, set.Types, 1)
	order := set.Types[0]
	assert.Equal(t, "order", order.Name)
	assert.Equal(t, "Order", order.TypeName)
	assert.Equal(t, filepath.Join(dir, "order.serify"), order.Path)
	assert.Equal(t, []string{"binary", "json"}, order.Formats)
	assert.Equal(t, OracleSemantic, order.Oracles["json"])
	require.Len(t, order.Cases, 1)
	assert.Equal(t, "a buyer at home", order.Cases[0].Description)
	who := order.Root.Fields[0].Type
	require.Equal(t, kind.Struct, who.Base)
	assert.Equal(t, kind.Struct, who.Fields[1].Type.Base, "a record nested two deep is inlined")
	assert.Nil(t, order.Cases[0].Data.(map[string]any)["note"])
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

// A sum under test is the root itself, with no field around it, on the wire
// as in its cases.
func TestTypeUnderTest_Sum(t *testing.T) {
	set, err := load(t, `
type Channel = silent | sms(string)
test Channel {
  formats: binary(bytes)
  case quiet = silent
  case text = sms("hi")
}
`)
	require.NoError(t, err)
	ch := set.Types[0]
	assert.Equal(t, kind.Sum, ch.Root.Base)
	assert.Equal(t, map[string]any{"silent": nil}, ch.Cases[0].Data)
	assert.Equal(t, map[string]any{"sms": "hi"}, ch.Cases[1].Data)
}

func TestTypeUnderTest_MustBeRecordOrSum(t *testing.T) {
	_, err := load(t, "type Id = uint64\ntest Id {\n  formats: binary(bytes)\n  case one = 1\n}\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a tested type must be a record or a sum")
}

func TestWireNameIsSnakeCase(t *testing.T) {
	set, err := load(t, "type LineItem = { sku: string }\ntest LineItem {\n  formats: binary(bytes)\n  case a = { sku: \"x\" }\n}\n")
	require.NoError(t, err)
	assert.Equal(t, "line_item", set.Types[0].Name)
}

func TestLoadSuite_NeedsTheSuiteFile(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "types.serify"), "type T = { x: bool }\n")
	_, err := LoadSuite(dir)
	require.ErrorIs(t, err, ErrNoSuite)
	assert.Contains(t, err.Error(), "a file named .serify")
}

func TestLoadSuite_ReportsErrorsWithPositions(t *testing.T) {
	_, err := load(t, "type T = { x: Nope }\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), ".serify:4:15: unknown type Nope")
}

// A test without cases is loaded, for random cases to be added to, and pruned
// when it gets none.
func TestLoadSuite_TestWithoutCasesRunsNothing(t *testing.T) {
	set, err := load(t, "type T = { x: bool }\ntest T {\n  formats: binary(bytes)\n}\n")
	require.NoError(t, err)
	require.NotNil(t, set.Type("T"))
	require.ErrorIs(t, set.Prune(), ErrNoTypesFound)
}

func TestLoadSuite_Errors(t *testing.T) {
	tests := []struct{ body, want string }{
		{"type T = { x: bool }\ntest T {\n  case a = { x: true }\n}\n", "test T has cases but no formats"},
		{"type T = { x: bool }\ntest T {\n  formats: cbor(bytes)\n  case a = { x: true }\n}\n",
			"format cbor is not declared: add `format cbor` to .serify"},
		{"type T = { x: bool }\ntest T {\n  formats: binary(exact)\n  case a = { x: true }\n}\n",
			`format binary has unknown oracle "exact"`},
		{"type T = { x: bool }\ntest T {\n  formats: binary\n  case a = { x: true }\n}\n",
			"format binary needs its oracle"},
		{"type T = { x: bool }\ntest T {\n  formats: binary(bytes)\n  case a = { x: true }\n  case a = { x: false }\n}\n",
			"case a is already defined"},
		{"type T = { x: bool }\ntest T {\n  formats: binary(bytes)\n}\ntest T {\n  formats: binary(bytes)\n}\n",
			"type T is already tested"},
		{"test Nope {\n  formats: binary(bytes)\n}\n", "no type Nope is declared"},
		{"format binary\n", "format binary is already declared"},
	}
	for _, tc := range tests {
		_, err := load(t, tc.body)
		if assert.Error(t, err, tc.body) {
			assert.Contains(t, err.Error(), tc.want, tc.body)
		}
	}
}

func TestLoadSuite_SuiteBlock(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, idl.SuiteFile), "suite { reference: cobol }\nformat binary\n"+
		"type T = { x: bool }\ntest T {\n  formats: binary(bytes)\n  case a = { x: true }\n}\n")
	_, err := LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `reference "cobol" is not a language`)

	dir = suite(t, "type T = { x: bool }\ntest T {\n  formats: binary(bytes)\n  case a = { x: true }\n}\n",
		map[string]string{"other.serify": "suite { reference: rust }\n"})
	_, err = LoadSuite(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a suite block belongs in the suite's .serify file")
}

// A case with no value has a test id only in the formats it rejects bytes in,
// and nothing to decode against the type.
func TestLoadSuite_RejectCase(t *testing.T) {
	set, err := load(t, `
type T = { x: uint8 }
test T {
  formats: binary(bytes), json(semantic)
  case ok = { x: 1 }
    expect binary { 01 }
  case truncated
    reject binary { u32le 1 }
}
`)
	require.NoError(t, err)
	cases := set.Types[0].Cases
	assert.False(t, cases[0].Rejecting())
	assert.Equal(t, []byte{1}, cases[0].Expects["binary"].Bytes)
	assert.True(t, cases[1].Rejecting())
	assert.Nil(t, cases[1].Data)
	assert.Equal(t, []byte{1, 0, 0, 0}, cases[1].Rejects["binary"].Bytes)
	assert.Equal(t, []string{"t/binary/ok", "t/json/ok", "t/binary/truncated"}, set.TestIDs())
}

// One format name can want opposite verdicts in two types, so the oracle is
// declared per test.
func TestOracleIsPerTest(t *testing.T) {
	set, err := load(t, `
type A = { x: bool }
type B = { m: map<string, bool> }
test A {
  formats: binary(bytes)
  case a = { x: true }
}
test B {
  formats: binary(semantic, fault)
  case b = { m: { "k": true } }
}
`)
	require.NoError(t, err)
	assert.Equal(t, OracleBytes, set.Types[0].Oracles["binary"])
	assert.Equal(t, OracleSemantic, set.Types[1].Oracles["binary"])
	assert.True(t, set.Types[1].Faults["binary"])
	assert.False(t, set.Types[0].Faults["binary"])
}

func TestLoadWorkerManifest_RejectsUnknownKey(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "worker.yaml"), []byte("biuld: make\nrun: ./worker\n"), 0o644))
	_, err := LoadWorkerManifest(dir)
	require.ErrorContains(t, err, "biuld")
}

func TestLoadWorkerManifest_Absent(t *testing.T) {
	m, err := LoadWorkerManifest(t.TempDir())
	require.NoError(t, err)
	assert.Nil(t, m)
}
