// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"math"
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loadOneCase loads a suite testing `type T = { fields }` with one case whose
// value is `{ value }`, plus any extra declarations.
func loadOneCase(t *testing.T, fields, value string, extra ...string) (map[string]any, error) {
	t.Helper()
	body := "type T = { " + fields + " }\n"
	for _, e := range extra {
		body += e + "\n"
	}
	body += "test T {\n  formats: binary(bytes)\n  case c1 = { " + value + " }\n}\n"
	set, err := load(t, body)
	if err != nil {
		return nil, err
	}
	return set.Types[0].Cases[0].Data.(map[string]any), nil
}

// An integer is read exactly through big.Int, never through a float64.
func TestCaseData_IntegersDecodeExactly(t *testing.T) {
	data, err := loadOneCase(t,
		"a: uint64, b: int64, c: uint128, d: int128, e: uint8, f: uint64",
		"a: 18446744073709551615, b: -2^63, c: 2^128-1, d: -170141183460469231731687303715884105728, e: 0xff, f: 2^53+1")
	require.NoError(t, err)
	assert.Equal(t, uint64(math.MaxUint64), data["a"])
	assert.Equal(t, int64(math.MinInt64), data["b"])
	maxU128, _ := new(big.Int).SetString("340282366920938463463374607431768211455", 10)
	assert.Equal(t, maxU128, data["c"])
	assert.Equal(t, "-170141183460469231731687303715884105728", data["d"].(*big.Int).String())
	assert.Equal(t, 255, data["e"])
	assert.Equal(t, uint64(1<<53+1), data["f"], "2^53+1 survives: no float64 on the way")
}

func TestCaseData_ValueForms(t *testing.T) {
	data, err := loadOneCase(t,
		"f: float64, g: float32, h: float64, i: float64, j: float64, ok: bool, s: string, "+
			"raw: bytes, list: bytes, empty: bytes, o: option<uint8>, p: option<uint8>, q: option<uint8>, "+
			"st: Status, ch: Channel, m: map<string, uint8>, n: map<uint8, bool>, e: map<Status, bool>, xs: list<uint8>[2]",
		`f: 1.5e3, g: -0.0, h: nan, i: -inf, j: 7, ok: true, s: "a\"b\u{1F600}", `+
			`raw: 0x00ff, list: [0xde, 173], empty: [], o: null, p: 3, q: some(4), `+
			`st: busy, ch: sms("hi"), m: { "web": 1 }, n: { 1: true }, e: { idle: false }, xs: [1, 2]`,
		"type Status = idle | busy", "type Channel = silent | sms(string)")
	require.NoError(t, err)
	assert.Equal(t, 1500.0, data["f"])
	assert.True(t, math.Signbit(data["g"].(float64)), "-0.0 keeps its sign")
	assert.True(t, math.IsNaN(data["h"].(float64)))
	assert.True(t, math.IsInf(data["i"].(float64), -1))
	assert.Equal(t, 7.0, data["j"], "an integer literal is a valid float")
	assert.Equal(t, true, data["ok"])
	assert.Equal(t, "a\"b😀", data["s"])
	assert.Equal(t, "00ff", data["raw"], "a hex literal keeps its leading zeros")
	assert.Equal(t, []any{0xde, 173}, data["list"])
	assert.Equal(t, []any{}, data["empty"])
	assert.Nil(t, data["o"])
	assert.Equal(t, 3, data["p"])
	assert.Equal(t, 4, data["q"])
	assert.Equal(t, "busy", data["st"])
	assert.Equal(t, map[string]any{"sms": "hi"}, data["ch"])
	assert.Equal(t, map[string]any{"web": 1}, data["m"])
	assert.Equal(t, map[string]any{"1": true}, data["n"], "a map key travels as text")
	assert.Equal(t, map[string]any{"idle": false}, data["e"])
	assert.Equal(t, []any{1, 2}, data["xs"])
}

func TestCaseData_Rejected(t *testing.T) {
	tests := []struct{ fields, value, want string }{
		{"a: uint8", "a: 256", "value 256 out of range for uint8"},
		{"a: uint64", "a: -1", "out of range for uint64"},
		{"a: uint64", "a: 1.5", "expected an integer for uint64, got the number 1.5"},
		{"a: uint32", `a: "7"`, "expected an integer for uint32, got a string"},
		{"a: float32", "a: 1e39", "out of range for float32"},
		{"a: float64", "a: ieee(0x7ff8000000000001)", "exact float bit patterns are not supported yet"},
		{"a: string", "a: hello", "expected a quoted string, got hello"},
		{"a: bool", "a: 1", "expected true or false"},
		{"a: bytes", "a: 0xabc", "odd number of hex digits"},
		{"a: bytes", "a: 12", "bytes are written 0x<hex>"},
		{"a: bytes", "a: [256]", "value 256 out of range for uint8"},
		{"a: uint8", "a: null", "null is only allowed for an option"},
		{"a: list<uint8>[2]", "a: [1]", "needs exactly 2 elements, got 1"},
		{"a: Status", "a: paused", "paused is not an arm of Status (arms: idle, busy)"},
		{"a: Channel", "a: sms", "arm sms carries a payload: write sms(...)"},
		{"a: Channel", `a: silent("x")`, "arm silent carries nothing"},
		{"a: map<string, uint8>", `a: { "k": 1, "k": 2 }`, "key k appears twice"},
		{"a: map<string, uint8>", "a: { k: 1 }", "expected a quoted string, got k"},
		{"a: P", "a: { x: 1, y: 2 }", "field y is not in P (fields: x)"},
		{"a: P", "a: { x: 1, x: 2 }", "field x appears twice"},
		{"a: uint8", "a: 1, a: 2", "field a appears twice"},
		{"a: int", `a: "7"`, "expected an integer for int, got a string"},
		{"a: bits", "a: 101", "bits are written as a string of 0 and 1"},
		{"a: bits", `a: "102"`, "bits are written as a string of 0 and 1"},
	}
	for _, tc := range tests {
		_, err := loadOneCase(t, tc.fields, tc.value,
			"type Status = idle | busy", "type Channel = silent | sms(string)", "type P = { x: uint8 }")
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), tc.want, "%s = %s", tc.fields, tc.value)
		}
	}
}

// Errors point at the value, not at the case.
func TestCaseData_ErrorsHavePositions(t *testing.T) {
	_, err := loadOneCase(t, "a: uint8, b: uint8", "a: 1, b: 300")
	require.Error(t, err)
	assert.Contains(t, err.Error(), ".serify:7:24: value 300 out of range for uint8")
}

func TestCaseData_RefinementsHold(t *testing.T) {
	data, err := loadOneCase(t,
		"pct: uint8[0..100], code: string[3] ~ /[A-Z]+/, id: bytes[2], tags: list<string>[..2], "+
			"m: map<string[1..2], uint8>, ratio: float64[finite], big: uint128[1..2^100], char: uint32[0..0xD7FF, 0xE000..0x10FFFF]",
		`pct: 100, code: "USD", id: [1, 2], tags: ["a"], m: { "ab": 1 }, ratio: -0.5, big: 2^100, char: 0xE000`)
	require.NoError(t, err)
	assert.Equal(t, 100, data["pct"])
}

// A nested option keeps some(none) apart from none: null is the outer none,
// some(null) the outer some of an inner none, and a bare value both somes.
func TestCaseData_NestedOption(t *testing.T) {
	data, err := loadOneCase(t,
		"none: option<option<uint8>>, some_none: option<option<uint8>>, both: option<option<uint8>>, alias: option<O>",
		"none: null, some_none: some(null), both: 5, alias: some(some(6))",
		"type O = option<uint8>")
	require.NoError(t, err)
	assert.Nil(t, data["none"])
	assert.Equal(t, Some{Value: nil}, data["some_none"])
	assert.Equal(t, Some{Value: 5}, data["both"])
	assert.Equal(t, Some{Value: 6}, data["alias"])
}

// A set rejects a repeated element and a bag does not; an omap keeps its
// entries' order; a map with a record key holds its entries as a list.
func TestCaseData_SetBagOMap(t *testing.T) {
	data, err := loadOneCase(t,
		"s: set<uint8>, b: bag<uint8>, o: omap<string, uint8>, m: map<P, bool>, sized: set<string>[..2]",
		`s: [3, 1], b: [1, 1], o: { "z": 1, "a": 2 }, m: { { x: 1 }: true }, sized: ["a"]`,
		"type P = { x: uint8 }")
	require.NoError(t, err)
	assert.Equal(t, []any{3, 1}, data["s"])
	assert.Equal(t, []any{1, 1}, data["b"])
	assert.Equal(t, []Entry{{"z", 1}, {"a", 2}}, data["o"])
	assert.Equal(t, []Entry{{map[string]any{"x": 1}, true}}, data["m"])

	for _, tc := range []struct{ fields, value, want string }{
		{"s: set<uint8>", "s: [1, 1]", "a set holds each element once"},
		{"o: omap<string, uint8>", `o: { "a": 1, "a": 2 }`, "this key appears twice"},
		{"m: map<P, bool>", "m: { { x: 1 }: true, { x: 1 }: false }", "this key appears twice"},
		{"s: set<string>[..1]", `s: ["a", "b"]`, "2 elements, outside set<string>[..1]"},
		{"o: omap<string, uint8>[1..]", "o: {}", "0 entries, outside omap<string,uint8>[1..]"},
	} {
		_, err := loadOneCase(t, tc.fields, tc.value, "type P = { x: uint8 }")
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), tc.want, "%s = %s", tc.fields, tc.value)
		}
	}
}

// int has no range of its own, and bits are a string of 0 and 1, refined by
// their count.
func TestCaseData_IntAndBits(t *testing.T) {
	data, err := loadOneCase(t,
		"u256: int[0..2^256-1], neg: int, flags: bits[12], list: bits[..2048], none: bits",
		`u256: 2^256-1, neg: -2^300, flags: "101100000001", list: "1", none: ""`)
	require.NoError(t, err)
	want, _ := new(big.Int).SetString("115792089237316195423570985008687907853269984665640564039457584007913129639935", 10)
	assert.Equal(t, want, data["u256"])
	assert.Equal(t, new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 300)), data["neg"])
	assert.Equal(t, "101100000001", data["flags"])
	assert.Equal(t, "", data["none"])

	for _, tc := range []struct{ fields, value, want string }{
		{"u256: int[0..2^256-1]", "u256: 2^256", "outside int[0..2^256-1]"},
		{"u256: int[0..2^256-1]", "u256: -1", "value -1 is outside int[0..2^256-1]"},
		{"flags: bits[12]", `flags: "1"`, "1 bits, outside bits[12]"},
	} {
		_, err := loadOneCase(t, tc.fields, tc.value)
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), tc.want, "%s = %s", tc.fields, tc.value)
		}
	}
}

func TestCaseData_RefinementsRejected(t *testing.T) {
	tests := []struct{ fields, value, want string }{
		{"pct: uint8[0..100]", "pct: 101", "value 101 is outside uint8[0..100]"},
		{"char: uint32[0..0xD7FF, 0xE000..0x10FFFF]", "char: 0xD800", "value 55296 is outside uint32[0..0xD7FF, 0xE000..0x10FFFF]"},
		{"big: uint128[..2^64]", "big: 2^64+1", "value 18446744073709551617 is outside uint128[..2^64]"},
		{"code: string[3]", `code: "周树"`, `"周树" has length 2, outside string[3]`},
		{"code: string ~ /[A-Z]+/", `code: "usd"`, `"usd" does not match string ~ /[A-Z]+/`},
		{"id: bytes[2]", "id: 0xaabbcc", "3 bytes, outside bytes[2]"},
		{"id: bytes[2]", "id: [1]", "1 bytes, outside bytes[2]"},
		{"tags: list<string>[..2]", `tags: ["a", "b", "c"]`, "3 elements, outside list<string>[..2]"},
		{"m: map<string, uint8>[1..]", "m: {}", "0 entries, outside map<string,uint8>[1..]"},
		{"m: map<string[1..2], uint8>", `m: { "abc": 1 }`, `"abc" has length 3, outside string[1..2]`},
		{"m: map<uint8[1..9], bool>", "m: { 10: true }", "value 10 is outside uint8[1..9]"},
		{"ratio: float64[finite]", "ratio: inf", "value +Inf is not finite"},
		{"xs: list<uint8[0..9]>", "xs: [1, 10]", "value 10 is outside uint8[0..9]"},
		{"o: option<uint8[1..9]>", "o: 0", "value 0 is outside uint8[1..9]"},
		{"p: Pct[0..50]", "p: 60", "value 60 is outside uint8[0..50]"},
		{"p: Pct", "p: 101", "value 101 is outside uint8[0..100]"},
	}
	for _, tc := range tests {
		_, err := loadOneCase(t, tc.fields, tc.value, "type Pct = uint8[0..100]")
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), tc.want, "%s = %s", tc.fields, tc.value)
		}
	}
}
