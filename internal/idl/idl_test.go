// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"math/big"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFile(path, content string) error { return os.WriteFile(path, []byte(content), 0o644) }

func parse(t *testing.T, src string) *Schema {
	t.Helper()
	s, err := Parse("t.serify", []byte(src))
	require.NoError(t, err)
	return s
}

func TestParse_Declarations(t *testing.T) {
	s := parse(t, `
// a comment
type Money = { currency: string[3] ~ /[A-Z]+/, amount_minor: int64 }

type LineItem = {
  sku:          string,
  unit_price:   Money,
  discount_pct: uint8[0..100],   // trailing comma below is allowed
  tags:         list<string>[..8],
}

type Status   = pending | paid | shipped
type Channel  =
  | silent
  | sms(string)
  | invoice(Money)
type Json     = nil | bool(bool) | num(float64[finite])
type Pin      = list<uint8>[4]
type Char     = uint32[0..0xD7FF, 0xE000..0x10FFFF]
type Balance  = int128[-2^127..2^127-1]
type Labels   = map<Status, option<string>>
`)
	money := s.Lookup("Money")
	require.NotNil(t, money)
	require.Len(t, money.Fields, 2)
	cur := money.Fields[0].Type
	assert.Equal(t, "string", cur.Scalar)
	require.NotNil(t, cur.Refine)
	assert.Equal(t, "[3] ~ /[A-Z]+/", cur.Refine.Src)
	assert.True(t, cur.Refine.Matches("USD"))
	assert.False(t, cur.Refine.Matches("xUSD"), "a pattern must match the whole string")
	assert.True(t, cur.Refine.ContainsLen(3))
	assert.False(t, cur.Refine.ContainsLen(2))

	item := s.Lookup("LineItem")
	require.Len(t, item.Fields, 4)
	assert.Equal(t, Named, item.Fields[1].Type.Kind)
	assert.Equal(t, "Money", item.Fields[1].Type.Name)
	pct := item.Fields[2].Type.Refine
	assert.True(t, pct.ContainsInt(big.NewInt(100)))
	assert.False(t, pct.ContainsInt(big.NewInt(101)))
	assert.True(t, item.Fields[3].Type.Refine.ContainsLen(0), "[..8] is open below")

	assert.True(t, s.Lookup("Status").Unit())
	ch := s.Lookup("Channel")
	require.Len(t, ch.Arms, 3, "a leading | is allowed")
	assert.False(t, ch.Unit())
	assert.Nil(t, ch.Arms[0].Payload)
	assert.Equal(t, "string", ch.Arms[1].Payload.Scalar)

	json := s.Lookup("Json")
	require.Len(t, json.Arms, 3, "an arm may be named like a type when its ( or | follows")
	assert.Equal(t, "bool", json.Arms[1].Name)
	assert.True(t, json.Arms[2].Payload.Refine.Finite)

	n, ok := s.Lookup("Pin").Alias.Refine.ExactLen()
	assert.True(t, ok)
	assert.Equal(t, 4, n)

	char := s.Lookup("Char").Alias.Refine
	assert.True(t, char.ContainsInt(big.NewInt(0xD7FF)))
	assert.False(t, char.ContainsInt(big.NewInt(0xD800)), "a surrogate is outside both ranges")
	assert.True(t, char.ContainsInt(big.NewInt(0x10FFFF)))

	bal := s.Lookup("Balance").Alias.Refine.Ranges[0]
	assert.Equal(t, "-170141183460469231731687303715884105728", bal.Lo.String(), "-2^127 binds the sign to the power")
	assert.Equal(t, "170141183460469231731687303715884105727", bal.Hi.String())

	labels := s.Lookup("Labels").Alias
	assert.Equal(t, Map, labels.Kind)
	assert.Equal(t, Option, labels.Elem.Kind)
}

// The prelude's lowercase names are hints in type position, not keywords: an
// arm or a field may still be called `time` or `any`.
func TestParse_PreludeWordsAreNotKeywords(t *testing.T) {
	s := parse(t, "type Kind = time | date | any\ntype Slot = time\ntype T = { time: Kind, any: Slot }")
	assert.Len(t, s.Lookup("Kind").Arms, 3)
	assert.Len(t, s.Lookup("Slot").Arms, 1, "a lone lowercase word is a one-arm sum")
}

func TestParse_KeywordsAreFieldNames(t *testing.T) {
	s := parse(t, "type T = { uint8: uint8, list: list<string>, map: map<string,uint32>, type: bool }")
	names := []string{}
	for _, f := range s.Lookup("T").Fields {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"uint8", "list", "map", "type"}, names)
}

func TestParse_FilesShareOneScope(t *testing.T) {
	dir := t.TempDir()
	a, b := dir+"/a.serify", dir+"/b.serify"
	require.NoError(t, writeFile(a, "type Order = { total: Money }\n"))
	require.NoError(t, writeFile(b, "type Money = { amount: int64 }\n"))
	s, err := ParseFiles(a, b)
	require.NoError(t, err)
	assert.Equal(t, "Money", s.Lookup("Order").Fields[0].Type.Name)

	require.NoError(t, writeFile(b, "type Order = { x: bool }\n"))
	_, err = ParseFiles(a, b)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already declared at "+a+":1:6")
}

func TestUnderlying_FollowsAliases(t *testing.T) {
	s := parse(t, "type A = B\ntype B = C\ntype C = { x: bool }\ntype D = A\ntype E = list<uint8>[2]\ntype F = E")
	u, d := s.Underlying(&Type{Kind: Named, Name: "D"})
	assert.Nil(t, u)
	assert.Equal(t, "C", d.Name)
	u, d = s.Underlying(&Type{Kind: Named, Name: "F"})
	assert.Nil(t, d)
	assert.Equal(t, List, u.Kind)
}

func TestParse_Errors(t *testing.T) {
	tests := []struct{ src, want string }{
		{"type T = { x: Nope }", "t.serify:1:15: unknown type Nope"},
		{"type t = { x: bool }", "type name starting with an uppercase letter"},
		{"type T = { X: bool }", "field name starting with a lowercase letter"},
		{"type T = { x: bool y: bool }", `expected "," or "}" after field x`},
		{"type T = {}", "an empty record is not supported yet"},
		{"type T = { x: bool, x: bool }", "field x appears twice in T"},
		{"type T = a | b | a", "arm a appears twice in T"},
		{"type T = { x: bool }\ntype T = a", "type T is already declared at t.serify:1:6"},
		{"type T = { next: T }", "type T has no finite value"},
		{"type A = { b: B }\ntype B = { a: A }", "type A has no finite value"},
		{"type A = B\ntype B = A\ntype T = { a: A }", "type A has no finite value"},
		{"type T = { xs: list<T>[1..] }", "type T has no finite value"},
		{"type T = { x: uint8[0..300] }", "bound 300 is outside uint8 (0..255)"},
		{"type T = { x: int8[-129..0] }", "bound -129 is outside int8"},
		{"type T = { x: uint8[9..1] }", "range 9..1 is empty"},
		{"type T = { x: string[-1..3] }", "outside string length"},
		{"type T = { x: list<uint8>[..2^64] }", "bound 18446744073709551616 is outside list length (0..18446744073709551615)"},
		{"type T = { x: float64[0..1] }", "a float can only be refined with `finite`"},
		{"type T = { x: uint8[finite] }", "`finite` constrains a float, not uint8"},
		{"type T = { x: bytes ~ /ab/ }", "a pattern constrains a string, not bytes"},
		{"type T = { x: bool[1] }", "bool cannot be refined"},
		{"type T = { x: option<uint8>[1] }", "an option cannot be refined"},
		{"type P = { x: bool }\ntype T = { p: P[1] }", "P is a record and cannot be refined"},
		{"type T = { x: string[] }", "an empty refinement [] constrains nothing"},
		{"type T = { x: string ~ /[a-/ }", "bad pattern"},
		{"type T = { x: string ~ /abc }", "unterminated pattern"},
		{"type T = { x: never }", "`never` is not supported yet: it is reserved for a later stage"},
		{"type T = { x: optional<string> }", "`optional<T>` is spelled `option<T>`"},
		{"type T = { x: array<uint8,4> }", "`array<T,N>` is spelled `list<T>[N]`"},
		{"type T = { x: enum<a,b> }", "an enum is a declared sum"},
		{"type T = { x: float }", "did you mean float32?"},
		{"type T = { x: foo }", `unknown type "foo" (a declared type's name starts with an uppercase letter)`},
		{"type T = { x: (bool, bool) }", "tuples are reserved"},
		{"type T<X> = { x: X }", "generic types are reserved"},
		{"type T = open { x: bool }", "open records and sums are reserved"},
		{"type T = { x: bool = true }", "field defaults are reserved"},
		{"type T = { x: string[nfc] }", "the `nfc` refinement is reserved"},
		{"import \"other.serify\"", "`import` is not supported"},
		{"type T = { x: uint8[0x] }", `malformed number "0x"`},
		{"type T = { x: uint8[12ab] }", `malformed number "12ab"`},
		{"type T = { x: uint8[2^5000] }", "exponent 5000 is larger than 1024"},
		{"typo T = { x: bool }", "expected a declaration (type, test, format, suite, gaps, known_failures)"},
		{"type T = Paid | Shipped", "a sum's arms are named in lowercase; Paid is a type"},
		{"type T = { at: Instant }", "unknown type Instant: it is a prelude type, which is not available yet"},
		{"type Decimal = { x: bool }", "Decimal is the name of a prelude type"},
		{"type T = { x: decimal }", `unknown type "decimal": the prelude declares Decimal and ScaledDecimal`},
		{"type T = { x: any }", "a self-describing value is the prelude's Dyn"},
		{"type T = { x: ref<T> }", "a shared reference is an index into a node list"},
	}
	for _, tc := range tests {
		_, err := Parse("t.serify", []byte(tc.src))
		if assert.Error(t, err, "%q should not parse", tc.src) {
			assert.Contains(t, err.Error(), tc.want, "%q", tc.src)
		}
	}
}

func TestParse_PositionsCountRunes(t *testing.T) {
	_, err := Parse("t.serify", []byte("type T = { s: string ~ /周/, x: Nope }"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "t.serify:1:32: unknown type Nope")
}

func TestParse_Suite(t *testing.T) {
	s, err := Parse(SuiteFile, []byte(`
suite { reference: go }
format binary
format zero-copy
type Status = idle | busy
type T = { n: uint64, s: Status }

test T {
  formats: binary(bytes), zero-copy(semantic, fault)

  /// the first case
  /// on two lines
  case first = { n: 2^64-1, s: idle }
  case second = { n: 0x10, s: busy }
}

gaps elixir {
  case T.first: "a reason"
  format T.zero-copy: "another"
  deserialize T: "a third"
}

known_failures rust {
  T.binary.second: "why"
}
`))
	require.NoError(t, err)
	assert.Equal(t, "go", s.Suite.Reference)
	require.Len(t, s.Formats, 2)
	assert.Equal(t, "zero-copy", s.Formats[1].Name, "a format name may hold a -")

	tb := s.TestOf("T")
	require.NotNil(t, tb)
	require.Len(t, tb.Formats, 2)
	assert.Equal(t, FormatUse{Pos: tb.Formats[1].Pos, Name: "zero-copy", Oracle: "semantic", Fault: true}, *tb.Formats[1])
	require.Len(t, tb.Cases, 2)
	assert.Equal(t, "the first case\non two lines", tb.Cases[0].Doc)
	assert.Empty(t, tb.Cases[1].Doc)

	n := tb.Cases[0].Value.Entries[0].Val
	assert.Equal(t, VInt, n.Kind)
	assert.Equal(t, "18446744073709551615", n.Int.String())
	assert.Equal(t, "0x10", tb.Cases[1].Value.Entries[0].Val.Text, "a plain hex literal keeps its spelling")

	require.Len(t, s.Gaps, 1)
	g := s.Gaps[0].Entries
	assert.Equal(t, []string{"case", "format", "deserialize"}, []string{g[0].Kind, g[1].Kind, g[2].Kind})
	assert.Equal(t, "zero-copy", g[1].Member)

	k := s.KnownFailures[0].Entries[0]
	assert.Equal(t, []string{"T", "binary", "second", "why"}, []string{k.Type, k.Format, k.Case, k.Reason})
}

func TestParse_Values(t *testing.T) {
	s := parseSuite(t, `{ a: 1.5e-3, b: -0.0, c: -inf, d: "q\"\\\n\u{263A}", e: [1, -2^63], f: sms(some(null)), g: { 1: x } }`)
	v := s.Entries
	assert.Equal(t, VFloat, v[0].Val.Kind)
	assert.Equal(t, "1.5e-3", v[0].Val.Text)
	assert.Equal(t, "-0.0", v[1].Val.Text)
	assert.True(t, v[2].Val.Neg)
	assert.Equal(t, "inf", v[2].Val.Text)
	assert.Equal(t, "q\"\\\n☺", v[3].Val.Str)
	assert.Equal(t, "-9223372036854775808", v[4].Val.Items[1].Int.String())
	assert.Equal(t, VCall, v[5].Val.Kind)
	assert.Equal(t, "some", v[5].Val.Arg.Text)
	assert.Equal(t, VInt, v[6].Val.Entries[0].Key.Kind, "a map key may be any value")
}

// parseSuite parses a one-case suite and returns the case's value.
func parseSuite(t *testing.T, value string) *Value {
	t.Helper()
	s, err := Parse(SuiteFile, []byte("format b\ntype T = { x: bool }\ntest T {\n  formats: b(bytes)\n  case c = "+value+"\n}\n"))
	require.NoError(t, err)
	return s.Tests[0].Cases[0].Value
}

func TestParse_SuiteErrors(t *testing.T) {
	tests := []struct{ src, want string }{
		{`format b
type T = { x: bool }
test T {
  case c = { x: "unterminated }
}`, "unterminated string"},
		{`type T = { x: bool }
test T {
  case c = { x: "\q" }
}`, `unknown escape \q`},
		{`type T = { x: bool }
test T {
  case c = { x: "\u{D800}" }
}`, "not a Unicode scalar value"},
		{`type T = { x: bool }
test T {
  case c = { x: 1.5x }
}`, `malformed number "1.5x"`},
		{`type T = { x: bool }
test T {
  formats: b(bytes, slow)
}`, `unknown format flag "slow" (flags: fault, one_way)`},
		{`format b
type T = { x: bool }
test T {
  formats: b(semantic, one_way)
}`, "format b is one_way, so its output cannot be decoded to compare by value: write b(bytes, one_way)"},
		{`format b
type T = { x: bool }
test T {
  formats: b(bytes, one_way)
  case c
    reject b { 00 }
}`, "case c rejects bytes in format b, which is one_way: nothing decodes it"},
		{`type T = { x: bool }
test T {
  formats: b(bytes)
  formats: b(bytes)
}`, "already has a formats: line"},
		{`type T = { x: bool }
test T {
  when c = { x: true }
}`, "expected `formats:` or `case` in test T"},
		{`suite { reference: go, timeout: 3 }`, `unknown suite setting "timeout"`},
		{`suite { reference: go }
suite { reference: go }`, "the suite block is already written"},
		{`test lower {
}`, "expected a type name starting with an uppercase letter"},
		{`type T = { x: bool }
test T {
  case c = { x: }
}`, "expected a value"},
		{`format b
type T = { x: bool }
test T {
  formats: b(bytes)
  case c = { x: true }
}
known_failures go { T.b.c: "one" }
known_failures go { T.b.c: "two" }`, "known failures for go are already declared"},
		{`format b
type T = { x: bool }
test T {
  formats: b(bytes)
  case c = { x: true }
}
known_failures go {
  T.b.c: "one"
  T.b.c: "two"
}`, "known failure T.b.c is already declared"},
	}
	for _, tc := range tests {
		_, err := Parse(SuiteFile, []byte(tc.src))
		if assert.Error(t, err, tc.src) {
			assert.Contains(t, err.Error(), tc.want, tc.src)
		}
	}
}

// A range is not a float, and a doc comment is not a value.
func TestLex_RangeAndFloat(t *testing.T) {
	s := parse(t, "type T = { x: uint8[0..9], y: uint8[1..] }")
	r := s.Lookup("T").Fields[0].Type.Refine
	assert.True(t, r.ContainsInt(big.NewInt(9)))
	assert.False(t, r.ContainsInt(big.NewInt(10)))
}

// A length bound is a property of the type, not of memory: SSZ's validator
// registry is a List limited to 2^40, and the limit decides its Merkle depth.
func TestCheck_LengthBoundBeyondMemory(t *testing.T) {
	s, err := Parse("t.serify", []byte("type T = { validators: list<uint64>[..2^40] }"))
	require.NoError(t, err)
	r := s.Lookup("T").Fields[0].Type.Refine
	assert.True(t, r.ContainsInt(new(big.Int).Lsh(big.NewInt(1), 40)))
}

func TestParse_OneWayFormat(t *testing.T) {
	s, err := Parse("t.serify", []byte(`format b
format root
type T = { x: bool }
test T {
  formats: b(bytes), root(bytes, one_way)
  case c = { x: true }
    expect root { 01 }
}`))
	require.NoError(t, err)
	fs := s.TestOf("T").Formats
	assert.False(t, fs[0].OneWay)
	assert.True(t, fs[1].OneWay)
}
