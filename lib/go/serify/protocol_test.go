// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"encoding/json"
	"math"
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestProtocol_RoundTrip decodes each wire value into a FieldMap, checks what
// the FieldMap holds where want is set, and re-encodes it: the result must be
// the wire value it came from, so the two directions cannot drift apart.
func TestProtocol_RoundTrip(t *testing.T) {
	addr := []SchemaField{{Name: "street", Type: "string"}, {Name: "zip", Type: "uint32"}}
	n := []SchemaField{{Name: "n", Type: "uint32"}}
	deep := []SchemaField{{Name: "inner", Type: "struct", Fields: []SchemaField{{Name: "value", Type: "uint64"}}}}
	big127, _ := new(big.Int).SetString("170141183460469231731687303715884105727", 10)

	tests := []struct {
		name   string
		typ    string
		fields []SchemaField
		wire   string
		want   any
	}{
		{"uint8", "uint8", nil, `200`, uint8(200)},
		{"uint16", "uint16", nil, `60000`, uint16(60000)},
		{"uint32", "uint32", nil, `4294967295`, uint32(math.MaxUint32)},
		{"uint64 max", "uint64", nil, `"18446744073709551615"`, uint64(math.MaxUint64)},
		{"uint128", "uint128", nil, `"170141183460469231731687303715884105727"`, big127},
		{"int8", "int8", nil, `-128`, int8(-128)},
		{"int16", "int16", nil, `-32768`, int16(-32768)},
		{"int32", "int32", nil, `-2147483648`, int32(math.MinInt32)},
		{"int64 min", "int64", nil, `"-9223372036854775808"`, int64(math.MinInt64)},
		{"float32", "float32", nil, `"` + f32hex(3.14) + `"`, float32(3.14)},
		{"float32 -inf", "float32", nil, `"` + f32hex(float32(math.Inf(-1))) + `"`, float32(math.Inf(-1))},
		{"float64", "float64", nil, `"` + f64hex(math.Pi) + `"`, math.Pi},
		{"float64 +inf", "float64", nil, `"` + f64hex(math.Inf(1)) + `"`, math.Inf(1)},
		{"bool", "bool", nil, `false`, false},
		{"string", "string", nil, `"中文用户😉 ñoño"`, "中文用户😉 ñoño"},
		{"string empty", "string", nil, `""`, ""},
		{"bytes", "bytes", nil, `"deadbeef"`, []byte{0xde, 0xad, 0xbe, 0xef}},
		{"bytes empty", "bytes", nil, `""`, []byte{}},
		{"optional null", "optional<string>", nil, `null`, nil},
		{"optional present", "optional<string>", nil, `"world"`, "world"},
		{"array", "array<uint32,4>", nil, `[4294967295,0,1,2]`, []uint32{math.MaxUint32, 0, 1, 2}},
		{"list empty", "list<string>", nil, `[]`, []string{}},
		{"list uint8", "list<uint8>", nil, `[0,255]`, []uint8{0, 255}},
		{"list uint16", "list<uint16>", nil, `[0,65535]`, []uint16{0, 65535}},
		{"list uint32", "list<uint32>", nil, `[0,4294967295]`, []uint32{0, math.MaxUint32}},
		{"list uint64", "list<uint64>", nil, `["0","18446744073709551615"]`, []uint64{0, math.MaxUint64}},
		{"list int8", "list<int8>", nil, `[-128,127]`, []int8{-128, 127}},
		{"list int16", "list<int16>", nil, `[-32768,32767]`, []int16{-32768, 32767}},
		{"list int32", "list<int32>", nil, `[-2147483648,2147483647]`, []int32{math.MinInt32, math.MaxInt32}},
		{"list int64", "list<int64>", nil, `["-9223372036854775808","0"]`, []int64{math.MinInt64, 0}},
		{"list float32", "list<float32>", nil, `["` + f32hex(1.5) + `","` + f32hex(-2) + `"]`, []float32{1.5, -2}},
		{"list float64", "list<float64>", nil, `["` + f64hex(1.5) + `","` + f64hex(-2) + `"]`, []float64{1.5, -2}},
		{"list bool", "list<bool>", nil, `[true,false]`, []bool{true, false}},
		{"list string", "list<string>", nil, `["alpha","γδε",""]`, []string{"alpha", "γδε", ""}},
		{"list bytes", "list<bytes>", nil, `["dead",""]`, [][]byte{{0xde, 0xad}, {}}},
		{"list uint128", "list<uint128>", nil, `["170141183460469231731687303715884105727","0"]`, []*big.Int{big127, big.NewInt(0)}},
		{"list int128", "list<int128>", nil, `["170141183460469231731687303715884105727","0"]`, []*big.Int{big127, big.NewInt(0)}},
		{"struct", "struct", addr, `{"street":"Main St","zip":4294967295}`, MapOf("street", "Main St", "zip", uint32(math.MaxUint32))},
		{"nested struct", "struct", deep, `{"inner":{"value":"9999999999999999999"}}`, nil},
		{"list struct", "list<struct>", n, `[{"n":1},{"n":2},{"n":3}]`, nil},
		{"optional struct null", "optional<struct>", n, `null`, nil},
		{"optional struct present", "optional<struct>", n, `{"n":42}`, MapOf("n", uint32(42))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sc := []SchemaField{{Name: "v", Type: tc.typ, Fields: tc.fields}}
			fm := mustDecode(t, map[string]json.RawMessage{"v": json.RawMessage(tc.wire)}, sc)
			if tc.want != nil {
				assert.Equal(t, tc.want, fm.fields["v"])
			}
			got, err := json.Marshal(mustEncode(t, fm, sc)["v"])
			require.NoError(t, err)
			assert.JSONEq(t, tc.wire, string(got))
		})
	}
}

func TestProtocol_MissingField_Skipped(t *testing.T) {
	sc := []SchemaField{{Name: "a", Type: "uint32"}, {Name: "b", Type: "string"}}
	fm := mustDecode(t, mkRaw(t, "a", 5), sc)
	want(t, uint32(5))(fm.GetU32("a"))
	_, err := fm.GetString("b")
	assert.Error(t, err)
}

func TestDecodeFieldMap_RejectsWhatTheSchemaCannotHold(t *testing.T) {
	tests := map[string]struct{ typ, raw string }{
		"out of range": {"uint8", `300`},
		"fraction":     {"uint8", `1.5`},
		"negative":     {"uint8", `-1`},
		"unknown type": {"uuid", `"x"`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := DecodeFieldMap(map[string]json.RawMessage{"n": json.RawMessage(tc.raw)}, []SchemaField{{Name: "n", Type: tc.typ}})
			require.Error(t, err)
		})
	}
	t.Run("unknown field", func(t *testing.T) {
		_, err := DecodeFieldMap(map[string]json.RawMessage{"n": json.RawMessage(`1`), "x": json.RawMessage(`1`)}, []SchemaField{{Name: "n", Type: "uint8"}})
		require.ErrorContains(t, err, "field x is not in the schema")
	})
}
