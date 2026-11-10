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
		{"type T = { next: option<T> }", "type T refers to itself (T → T)"},
		{"type A = { b: B }\ntype B = { a: list<A> }", "(A → B → A)"},
		{"type T = { x: uint8[0..300] }", "bound 300 is outside uint8 (0..255)"},
		{"type T = { x: int8[-129..0] }", "bound -129 is outside int8"},
		{"type T = { x: uint8[9..1] }", "range 9..1 is empty"},
		{"type T = { x: string[-1..3] }", "outside string length"},
		{"type T = { x: float64[0..1] }", "a float can only be refined with `finite`"},
		{"type T = { x: uint8[finite] }", "`finite` constrains a float, not uint8"},
		{"type T = { x: bytes ~ /ab/ }", "a pattern constrains a string, not bytes"},
		{"type T = { x: bool[1] }", "bool cannot be refined"},
		{"type T = { x: option<uint8>[1] }", "an option cannot be refined"},
		{"type P = { x: bool }\ntype T = { p: P[1] }", "P is a record and cannot be refined"},
		{"type T = { x: string[] }", "an empty refinement [] constrains nothing"},
		{"type T = { x: string ~ /[a-/ }", "bad pattern"},
		{"type T = { x: string ~ /abc }", "unterminated pattern"},
		{"type T = { x: option<option<uint8>> }", "option<option<T>> is not supported yet"},
		{"type O = option<uint8>\ntype T = { x: option<O> }", "option<option<T>> is not supported yet"},
		{"type P = { x: bool }\ntype T = { m: map<P, bool> }", "a map key must be a scalar or a sum whose arms carry nothing"},
		{"type S = a(bool) | b\ntype T = { m: map<S, bool> }", "a map key must be a scalar"},
		{"type T = { x: int }", "`int` is not supported yet: unbounded integers arrive in stage 2"},
		{"type T = { x: set<string> }", "`set` is not supported yet"},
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
		{"typo T = { x: bool }", "expected a `type` declaration"},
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
