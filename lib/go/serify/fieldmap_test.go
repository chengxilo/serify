// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testRecord mirrors the full schema defined in examples/appdata/cases.
type addrFields struct {
	Street string
	Zip    uint32
}

type labelFields struct {
	Value    string
	Priority uint32
}

type testRecord struct {
	UserID   uint64 `serify:"user_id"`
	Username string
	Score    float32
	Active   bool
	Metadata []byte
	Tags     []string
	Profile  *string
	Counts   [4]uint32
	Address  addrFields             `serify:"address"`
	Scores   map[string]uint32      `serify:"scores"`
	Labels   map[string]labelFields `serify:"labels"`
}

func strPtr(s string) *string { return &s }

func f32hex(v float32) string {
	return hex.EncodeToString(binary.LittleEndian.AppendUint32(nil, math.Float32bits(v)))
}

func f64hex(v float64) string {
	return hex.EncodeToString(binary.LittleEndian.AppendUint64(nil, math.Float64bits(v)))
}

func mkRaw(t *testing.T, kv ...any) map[string]json.RawMessage {
	t.Helper()
	m := make(map[string]json.RawMessage)
	for i := 0; i+1 < len(kv); i += 2 {
		b, err := json.Marshal(kv[i+1])
		require.NoError(t, err)
		m[kv[i].(string)] = b
	}
	return m
}

func mustDecode(t *testing.T, raw map[string]json.RawMessage, sc []SchemaField) *FieldMap {
	t.Helper()
	fm, err := DecodeFieldMap(raw, sc)
	require.NoError(t, err)
	return fm
}

func mustEncode(t *testing.T, fm *FieldMap, sc []SchemaField) map[string]any {
	t.Helper()
	out, err := EncodeFieldMap(fm, sc)
	require.NoError(t, err)
	return out
}

// want returns a check for a getter's (value, error) result.
func want[T any](t *testing.T, w T) func(T, error) {
	return func(got T, err error) {
		t.Helper()
		if assert.NoError(t, err) {
			assert.Equal(t, w, got)
		}
	}
}

func TestFieldMap_ScalarRoundTrip(t *testing.T) {
	fm := NewFieldMap()
	fm.SetU8("uint8", 0xFF)
	fm.SetU16("uint16", 0xFFFF)
	fm.SetU32("uint32", 0xFFFFFFFF)
	fm.SetU64("uint64", math.MaxUint64)
	fm.SetI8("int8", -128)
	fm.SetI16("int16", -32768)
	fm.SetI32("int32", math.MinInt32)
	fm.SetI64("int64", math.MinInt64)
	fm.SetF32("float32", 1.5)
	fm.SetF64("float64", math.Pi)
	fm.SetBool("bool", true)
	fm.SetString("str", "hello")
	fm.SetBytes("bytes", []byte{1, 2, 3})

	want(t, uint8(0xFF))(fm.GetU8("uint8"))
	want(t, uint16(0xFFFF))(fm.GetU16("uint16"))
	want(t, uint32(0xFFFFFFFF))(fm.GetU32("uint32"))
	want(t, uint64(math.MaxUint64))(fm.GetU64("uint64"))
	want(t, int8(-128))(fm.GetI8("int8"))
	want(t, int16(-32768))(fm.GetI16("int16"))
	want(t, int32(math.MinInt32))(fm.GetI32("int32"))
	want(t, int64(math.MinInt64))(fm.GetI64("int64"))
	want(t, float32(1.5))(fm.GetF32("float32"))
	want(t, math.Pi)(fm.GetF64("float64"))
	want(t, true)(fm.GetBool("bool"))
	want(t, "hello")(fm.GetString("str"))
	want(t, []byte{1, 2, 3})(fm.GetBytes("bytes"))
}

func TestFieldMap_Missing(t *testing.T) {
	_, err := NewFieldMap().GetU32("missing")
	assert.ErrorContains(t, err, "not found")
}

func TestFieldMap_TypeMismatch(t *testing.T) {
	fm := NewFieldMap()
	fm.SetU32("x", 42)
	_, err := fm.GetU64("x")
	assert.Error(t, err)
}

func TestFieldMap_Optional(t *testing.T) {
	fm := NewFieldMap()
	fm.SetOptionalString("s", strPtr("hello"))
	fm.SetOptionalString("nil", nil)
	want(t, strPtr("hello"))(fm.GetOptionalString("s"))
	want(t, (*string)(nil))(fm.GetOptionalString("nil"))
}

func TestFieldMap_Struct(t *testing.T) {
	inner := MapOf("x", uint32(99))
	fm := NewFieldMap()
	fm.SetStruct("inner", inner)
	fm.SetStruct("nil", nil)
	want(t, inner)(fm.GetStruct("inner"))
	want(t, (*FieldMap)(nil))(fm.GetStruct("nil"))
}

func TestFieldMap_OptionalStruct(t *testing.T) {
	fm := NewFieldMap()
	inner := MapOf("ok", true)
	fm.SetOptionalStruct("s", inner)
	fm.SetOptionalStruct("nil_s", nil)
	want(t, inner)(fm.GetOptionalStruct("s"))

	got, err := fm.GetOptionalStruct("nil_s")
	assert.ErrorIs(t, err, ErrNilField)
	assert.Nil(t, got)
}

func TestFieldMap_Collections(t *testing.T) {
	fm := NewFieldMap()
	fm.SetListString("ls", []string{"a", "b", "c"})
	fm.SetListU32("lu32", []uint32{0, 1, 0xFFFFFFFF})
	fm.SetListU64("lu64", []uint64{0, math.MaxUint64})
	fm.SetListI32("li32", []int32{math.MinInt32, 0, math.MaxInt32})
	fm.SetListI64("li64", []int64{math.MinInt64, math.MaxInt64})
	fm.SetListF32("lf32", []float32{1.5, -2.5})
	fm.SetListBool("lbool", []bool{true, false, true})
	items := []*FieldMap{MapOf("k", "one"), MapOf("k", "two")}
	fm.SetListStruct("items", items)

	want(t, []string{"a", "b", "c"})(fm.GetListString("ls"))
	want(t, []uint32{0, 1, 0xFFFFFFFF})(fm.GetListU32("lu32"))
	want(t, []uint64{0, math.MaxUint64})(fm.GetListU64("lu64"))
	want(t, []int32{math.MinInt32, 0, math.MaxInt32})(fm.GetListI32("li32"))
	want(t, []int64{math.MinInt64, math.MaxInt64})(fm.GetListI64("li64"))
	want(t, []float32{1.5, -2.5})(fm.GetListF32("lf32"))
	want(t, []bool{true, false, true})(fm.GetListBool("lbool"))
	want(t, items)(fm.GetListStruct("items"))
}

// TestFieldMap_OptionalScalar covers what the typed getters cannot express: a
// null optional<int64> has no int64 to hand back, so GetI64 can only fail on it,
// indistinguishably from a type error.
func TestFieldMap_OptionalScalar(t *testing.T) {
	fm := NewFieldMap()
	due := int64(math.MinInt64)
	SetOptional(fm, "due_at", &due)
	SetOptional[int64](fm, "started_at", nil)
	fm.SetString("title", "x")

	want(t, &due)(GetOptional[int64](fm, "due_at"))
	want(t, (*int64)(nil))(GetOptional[int64](fm, "started_at"))
	_, err := GetOptional[int64](fm, "absent")
	assert.ErrorContains(t, err, "not found")
	_, err = GetOptional[int64](fm, "title")
	assert.ErrorContains(t, err, "expected optional")
}
