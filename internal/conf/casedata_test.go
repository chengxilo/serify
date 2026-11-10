// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"math"
	"math/big"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loadOneCase declares `type T = { <fields> }` (plus any extra declarations)
// and returns the data of a single case of T.
func loadOneCase(t *testing.T, fields, data string, extra ...string) (map[string]any, error) {
	t.Helper()
	dir := t.TempDir()
	decls := "type T = { " + fields + " }\n"
	for _, e := range extra {
		decls += e + "\n"
	}
	mustWrite(t, filepath.Join(dir, "t.serify"), decls)
	mustWrite(t, filepath.Join(dir, "t.yaml"),
		"type: T\nformats:\n  - name: binary\n    oracle: bytes\ncases:\n  - name: c\n    data:\n"+data)
	cf, err := LoadCases(filepath.Join(dir, "t.yaml"))
	if err != nil {
		return nil, err
	}
	return cf.Cases[0].Data, nil
}

func TestCaseData_BareBigIntsDecodeExactly(t *testing.T) {
	// yaml.v3's type guessing degrades an unquoted 128-bit literal to float64;
	// schema-directed decoding must keep them exact.
	data, err := loadOneCase(t,
		"amount: uint128, debit: int128, count: uint64, ts: int64",
		"      amount: 340282366920938463463374607431768211455\n"+
			"      debit: -170141183460469231731687303715884105728\n"+
			"      count: 18446744073709551615\n"+
			"      ts: -9223372036854775808\n")
	require.NoError(t, err)

	assert.Equal(t, "340282366920938463463374607431768211455", data["amount"].(*big.Int).String())
	assert.Equal(t, "-170141183460469231731687303715884105728", data["debit"].(*big.Int).String())
	assert.Equal(t, uint64(18446744073709551615), data["count"].(uint64))
	assert.Equal(t, int64(-9223372036854775808), data["ts"].(int64))
}

func TestCaseData_QuotedStringsStillAccepted(t *testing.T) {
	data, err := loadOneCase(t, "amount: uint128, count: uint64",
		"      amount: \"1180591620717411303424\"\n      count: \"42\"\n")
	require.NoError(t, err)
	assert.Equal(t, "1180591620717411303424", data["amount"].(*big.Int).String())
	assert.Equal(t, uint64(42), data["count"].(uint64))
}

func TestCaseData_FloatFormsRejectedForIntFields(t *testing.T) {
	for _, bad := range []string{"1e3", "1.5"} {
		_, err := loadOneCase(t, "count: uint64", "      count: "+bad+"\n")
		if assert.Error(t, err, "%s into uint64 should be rejected", bad) {
			assert.Contains(t, err.Error(), "expected an integer", bad)
		}
	}
}

func TestCaseData_OutOfRangeRejected(t *testing.T) {
	// 2^64 into uint64: yaml.v3's own decode silently produces a wrapped
	// float-derived value here — the schema-directed path must error.
	tests := []struct{ fields, value string }{
		{"count: uint64", "      count: 18446744073709551616\n"},
		{"ts: int64", "      ts: 9223372036854775808\n"},
		{"amount: uint128", "      amount: -1\n"},
		{"amount: uint128", "      amount: 340282366920938463463374607431768211456\n"},
		{"debit: int128", "      debit: 170141183460469231731687303715884105728\n"},
	}
	for _, tc := range tests {
		_, err := loadOneCase(t, tc.fields, tc.value)
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), "out of range", "%s = %s", tc.fields, tc.value)
		}
	}
}

func TestCaseData_ContainersRecurse(t *testing.T) {
	data, err := loadOneCase(t,
		"ids: list<uint128>, balances: map<string, int128>, memo: option<uint64>",
		"      ids: [1180591620717411303424, \"7\"]\n"+
			"      balances: { a: -1180591620717411303424 }\n"+
			"      memo: 18446744073709551615\n")
	require.NoError(t, err)

	ids := data["ids"].([]any)
	assert.Equal(t, "1180591620717411303424", ids[0].(*big.Int).String())
	assert.Equal(t, "7", ids[1].(*big.Int).String())
	assert.Equal(t, "-1180591620717411303424", data["balances"].(map[string]any)["a"].(*big.Int).String())
	assert.Equal(t, uint64(18446744073709551615), data["memo"].(uint64))
}

func TestCaseData_StructFieldsRecurse(t *testing.T) {
	data, err := loadOneCase(t, "w: Wallet", "      w: { balance: 1180591620717411303424 }\n",
		"type Wallet = { balance: int128 }")
	require.NoError(t, err)
	w := data["w"].(map[string]any)
	assert.Equal(t, "1180591620717411303424", w["balance"].(*big.Int).String())
}

func TestCaseData_NullAndOtherKindsUnchanged(t *testing.T) {
	data, err := loadOneCase(t,
		"memo: option<uint64>, score: float64, raw: bytes, name: string, pin: list<uint8>[2]",
		"      memo: null\n      score: .nan\n      raw: [0xde, 0xad]\n      name: \"x\"\n      pin: [1, 2]\n")
	require.NoError(t, err)
	v, present := data["memo"]
	assert.True(t, present)
	assert.Nil(t, v)
	f, ok := data["score"].(float64)
	assert.True(t, ok && math.IsNaN(f), "float64 .nan lost: %v", data["score"])
	_, ok = data["raw"].([]any)
	assert.True(t, ok, "bytes array form changed type: %T", data["raw"])
	assert.Equal(t, "x", data["name"])
}

func TestCaseData_WrongShapesRejected(t *testing.T) {
	// Each of these used to load cleanly and only fail at run time, inside
	// the workers, where it reads as a conformance failure.
	ab := "type AB = a | b"
	tests := []struct{ fields, value, want string }{
		{"id: uint32", "      id: [5]\n", "expected an integer"},
		{"id: uint32", "      id: null\n", "null is only allowed for optional"},
		{"name: string", "      name: null\n", "null is only allowed for optional"},
		{"xs: list<uint8>", "      xs: [1, null]\n", "null is only allowed for optional"},
		{"id: uint8", "      id: 256\n", "out of range for uint8"},
		{"id: int16", "      id: -32769\n", "out of range for int16"},
		{"name: string", "      name: 123\n", "expected a string"},
		{"ok: bool", "      ok: \"yes\"\n", "expected true or false"},
		{"x: float64", "      x: [1.5]\n", "expected a number"},
		{"x: float64", "      x: abc\n", "expected a number"},
		{"x: float32", "      x: 1e39\n", "out of range for float32"},
		{"raw: bytes", "      raw: xyz\n", "must be hex"},
		{"raw: bytes", "      raw: [256]\n", "out of range for uint8"},
		{"xs: list<uint8>", "      xs: 1\n", "expected a list"},
		{"pin: list<uint8>[2]", "      pin: [1, 2, 3]\n", "needs exactly 2 elements"},
		{"m: map<string, uint8>", "      m: [1]\n", "expected a mapping"},
		{"m: map<uint32, string>", "      m: {0x10: a}\n", "expected a decimal integer"},
		{"m: map<uint8, string>", "      m: {300: a}\n", "out of range for uint8"},
		{"m: map<bool, string>", "      m: {maybe: a}\n", "expected true or false"},
		{"m: map<AB, string>", "      m: {c: x}\n", "not one of AB [a, b]"},
		{"x: uint8", "      x: 1\n      y: 2\n", `field "y" is not in T (fields: x)`},
	}
	for _, tc := range tests {
		_, err := loadOneCase(t, tc.fields, tc.value, ab)
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), tc.want, "%s = %s", tc.fields, tc.value)
		}
	}
}

func TestCaseData_ValidFormsStillAccepted(t *testing.T) {
	data, err := loadOneCase(t,
		"id: uint32, small: int8, x: float32, y: float64, raw: bytes, m: map<uint64, string>, flags: map<bool, uint8>",
		"      id: \"4294967295\"\n      small: -128\n      x: 1\n      y: \"-0.0\"\n      raw: deadbeef\n"+
			"      m: {18446744073709551615: max}\n      flags: {true: 1}\n")
	require.NoError(t, err)
	assert.Equal(t, 4294967295, data["id"])
	assert.Equal(t, -128, data["small"])
	assert.Equal(t, 1.0, data["x"])
	assert.True(t, math.Signbit(data["y"].(float64)), "-0.0 lost its sign: %v", data["y"])
	assert.Equal(t, "deadbeef", data["raw"])
}

func TestCaseData_UnknownNestedFieldRejected(t *testing.T) {
	// The encoder walks the schema's fields, so a misspelled nested key was
	// dropped without a word.
	_, err := loadOneCase(t, "w: Wallet", "      w: { balanse: 1 }\n", "type Wallet = { balance: int128 }")
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), `field "balanse" is not in Wallet (fields: balance)`)
	}
}

// Enum membership used to be checked for top-level fields only; one nested in
// a record, a list or a sum's payload went to the workers as written.
func TestCaseData_EnumCheckedAtAnyDepth(t *testing.T) {
	extra := []string{"type Status = idle | busy", "type Job = { status: Status }", "type Event = started(Job) | stopped"}
	for _, tc := range []struct{ fields, value string }{
		{"j: Job", "      j: { status: bussy }\n"},
		{"js: list<Status>", "      js: [idle, bussy]\n"},
		{"e: Event", "      e: { started: { status: bussy } }\n"},
	} {
		_, err := loadOneCase(t, tc.fields, tc.value, extra...)
		if assert.Error(t, err, tc.fields) {
			assert.Contains(t, err.Error(), `"bussy" is not one of Status [idle, busy]`, tc.fields)
		}
	}
}

func TestCaseData_UnknownArm(t *testing.T) {
	_, err := loadOneCase(t, "e: Event", "      e: { paused: 1 }\n", "type Event = started(uint8) | stopped")
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), `"paused" is not an arm of Event (arms: started, stopped)`)
	}
}

func TestCaseData_RefinementsHold(t *testing.T) {
	data, err := loadOneCase(t,
		"pct: uint8[0..100], code: string[3] ~ /[A-Z]+/, id: bytes[2], tags: list<string>[..2], "+
			"m: map<string[1..2], uint8>, ratio: float64[finite], big: uint128[1..2^100], char: uint32[0..0xD7FF, 0xE000..0x10FFFF]",
		"      pct: 100\n      code: USD\n      id: [1, 2]\n      tags: [a]\n      m: {ab: 1}\n"+
			"      ratio: -0.5\n      big: 1267650600228229401496703205376\n      char: 0xE000\n")
	require.NoError(t, err)
	assert.Equal(t, 100, data["pct"])
}

func TestCaseData_RefinementsRejected(t *testing.T) {
	tests := []struct{ fields, value, want string }{
		{"pct: uint8[0..100]", "      pct: 101\n", "value 101 is outside uint8[0..100]"},
		{"char: uint32[0..0xD7FF, 0xE000..0x10FFFF]", "      char: 0xD800\n", "value 55296 is outside uint32[0..0xD7FF, 0xE000..0x10FFFF]"},
		{"big: uint128[..2^64]", "      big: 18446744073709551617\n", "value 18446744073709551617 is outside uint128[..2^64]"},
		{"code: string[3]", "      code: \"周树\"\n", `"周树" has length 2, outside string[3]`},
		{"code: string ~ /[A-Z]+/", "      code: usd\n", `"usd" does not match string ~ /[A-Z]+/`},
		{"id: bytes[2]", "      id: \"aabbcc\"\n", "3 bytes, outside bytes[2]"},
		{"id: bytes[2]", "      id: [1]\n", "1 bytes, outside bytes[2]"},
		{"tags: list<string>[..2]", "      tags: [a, b, c]\n", "3 elements, outside list<string>[..2]"},
		{"m: map<string, uint8>[1..]", "      m: {}\n", "0 entries, outside map<string,uint8>[1..]"},
		{"m: map<string[1..2], uint8>", "      m: {abc: 1}\n", `"abc" has length 3, outside string[1..2]`},
		{"m: map<uint8[1..9], bool>", "      m: {10: true}\n", "value 10 is outside uint8[1..9]"},
		{"ratio: float64[finite]", "      ratio: .inf\n", "value +Inf is not finite"},
		{"xs: list<uint8[0..9]>", "      xs: [1, 10]\n", "[1]: value 10 is outside uint8[0..9]"},
		{"o: option<uint8[1..9]>", "      o: 0\n", "value 0 is outside uint8[1..9]"},
		{"p: Pct[0..50]", "      p: 60\n", "value 60 is outside uint8[0..50]"},
		{"p: Pct", "      p: 101\n", "value 101 is outside uint8[0..100]"},
	}
	for _, tc := range tests {
		_, err := loadOneCase(t, tc.fields, tc.value, "type Pct = uint8[0..100]")
		if assert.Error(t, err, "%s = %s", tc.fields, tc.value) {
			assert.Contains(t, err.Error(), tc.want, "%s = %s", tc.fields, tc.value)
		}
	}
}
