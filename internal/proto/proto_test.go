// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package proto

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"testing"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/kind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func field(name, base string) conf.Field {
	return conf.Field{Name: name, Type: conf.FieldType{Base: base}}
}

// encodeRecord encodes data as a value of a record with the given fields.
func encodeRecord(data map[string]any, fields []conf.Field) (map[string]any, error) {
	out, err := EncodeData(data, conf.FieldType{Base: kind.Struct, Fields: fields})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

func TestEncodeData_Scalars(t *testing.T) {
	schema := []conf.Field{
		field("name", kind.String),
		field("age", kind.Uint32),
		field("active", kind.Bool),
	}
	data := map[string]any{"name": "alice", "age": 30, "active": true}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)
	assert.Equal(t, "alice", out["name"], "name = %v", out["name"])
	assert.Equal(t, 30, out["age"], "age = %v", out["age"])
	assert.Equal(t, true, out["active"], "active = %v", out["active"])
}

func TestEncodeData_Float32(t *testing.T) {
	schema := []conf.Field{field("val", kind.Float32)}
	data := map[string]any{"val": 1.5}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)

	var expected [4]byte
	binary.LittleEndian.PutUint32(expected[:], math.Float32bits(1.5))
	want := hex.EncodeToString(expected[:])

	assert.Equal(t, want, out["val"], "got %v, want %s", out["val"], want)
}

func TestEncodeData_Float64(t *testing.T) {
	schema := []conf.Field{field("val", kind.Float64)}
	data := map[string]any{"val": 3.14}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)

	var expected [8]byte
	binary.LittleEndian.PutUint64(expected[:], math.Float64bits(3.14))
	want := hex.EncodeToString(expected[:])

	assert.Equal(t, want, out["val"], "got %v, want %s", out["val"], want)
}

func TestEncodeData_BigInts(t *testing.T) {
	for _, base := range []string{kind.Uint64, kind.Int64, kind.Uint128, kind.Int128} {
		t.Run(base, func(t *testing.T) {
			schema := []conf.Field{field("n", base)}
			data := map[string]any{"n": 12345}

			out, err := encodeRecord(data, schema)
			require.NoError(t, err)
			assert.Equal(t, "12345", out["n"], "got %v, want %q", out["n"], "12345")
		})
	}
}

func TestEncodeData_Bytes(t *testing.T) {
	schema := []conf.Field{field("data", kind.Bytes)}

	t.Run("array", func(t *testing.T) {
		data := map[string]any{"data": []any{0xde, 0xad}}
		out, err := encodeRecord(data, schema)
		require.NoError(t, err)
		assert.Equal(t, "dead", out["data"], "got %v, want %q", out["data"], "dead")
	})

	t.Run("hex_string", func(t *testing.T) {
		data := map[string]any{"data": "beef"}
		out, err := encodeRecord(data, schema)
		require.NoError(t, err)
		assert.Equal(t, "beef", out["data"], "got %v, want %q", out["data"], "beef")
	})
}

func TestEncodeData_Optional(t *testing.T) {
	schema := []conf.Field{{
		Name: "opt",
		Type: conf.FieldType{Base: kind.Optional, Elem: &conf.FieldType{Base: kind.String}},
	}}

	t.Run("nil", func(t *testing.T) {
		out, err := encodeRecord(map[string]any{"opt": nil}, schema)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"none": nil}, out["opt"])
	})

	t.Run("present", func(t *testing.T) {
		out, err := encodeRecord(map[string]any{"opt": "hello"}, schema)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"some": "hello"}, out["opt"])
	})
}

func TestEncodeData_List(t *testing.T) {
	schema := []conf.Field{{
		Name: "nums",
		Type: conf.FieldType{Base: kind.List, Elem: &conf.FieldType{Base: kind.Uint64}},
	}}
	data := map[string]any{"nums": []any{1, 2, 3}}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)
	arr := out["nums"].([]any)
	assert.Equal(t, []any{"1", "2", "3"}, arr, "got %v", arr)
}

func TestEncodeData_Array(t *testing.T) {
	schema := []conf.Field{{
		Name: "pair",
		Type: conf.FieldType{Base: kind.Array, Elem: &conf.FieldType{Base: kind.String}, ArrayN: 2},
	}}
	data := map[string]any{"pair": []any{"a", "b"}}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)
	arr := out["pair"].([]any)
	assert.Equal(t, []any{"a", "b"}, arr, "got %v", arr)
}

func TestEncodeData_ArrayLengthMismatch(t *testing.T) {
	schema := []conf.Field{{
		Name: "pair",
		Type: conf.FieldType{Base: kind.Array, Elem: &conf.FieldType{Base: kind.String}, ArrayN: 2},
	}}
	data := map[string]any{"pair": []any{"a"}}

	_, err := encodeRecord(data, schema)
	require.Error(t, err, "expected error for array length mismatch")
}

func TestEncodeData_Map(t *testing.T) {
	schema := []conf.Field{{
		Name: "kv",
		Type: conf.FieldType{
			Base: kind.Map,
			Key:  &conf.FieldType{Base: kind.String},
			Elem: &conf.FieldType{Base: kind.Uint64},
		},
	}}
	data := map[string]any{"kv": map[string]any{"x": 42}}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)
	m := out["kv"].(map[string]any)
	assert.Equal(t, "42", m["x"], "got %v", m["x"])
}

func TestEncodeData_Struct(t *testing.T) {
	schema := []conf.Field{{
		Name: "addr",
		Type: conf.FieldType{
			Base: kind.Struct,
			Fields: []conf.Field{
				field("city", kind.String),
				field("zip", kind.Uint32),
			},
		},
	}}
	data := map[string]any{"addr": map[string]any{"city": "NYC", "zip": 10001}}

	out, err := encodeRecord(data, schema)
	require.NoError(t, err)
	addr := out["addr"].(map[string]any)
	assert.Equal(t, "NYC", addr["city"], "got %v", addr)
	assert.Equal(t, 10001, addr["zip"], "got %v", addr)
}

func TestEncodeData_UnknownField(t *testing.T) {
	schema := []conf.Field{field("name", kind.String)}
	data := map[string]any{"unknown": "val"}

	_, err := encodeRecord(data, schema)
	require.Error(t, err, "expected error for unknown field")
}

// A nested option travels as nested tags, so some(none) differs from none.
func TestEncodeData_NestedOption(t *testing.T) {
	inner := conf.FieldType{Base: kind.Optional, Elem: &conf.FieldType{Base: kind.Uint64}}
	schema := []conf.Field{{Name: "o", Type: conf.FieldType{Base: kind.Optional, Elem: &inner}}}
	for _, tc := range []struct {
		v    any
		want any
	}{
		{nil, map[string]any{"none": nil}},
		{conf.Some{Value: nil}, map[string]any{"some": map[string]any{"none": nil}}},
		{conf.Some{Value: uint64(5)}, map[string]any{"some": map[string]any{"some": "5"}}},
	} {
		out, err := encodeRecord(map[string]any{"o": tc.v}, schema)
		require.NoError(t, err)
		assert.Equal(t, tc.want, out["o"])
	}
}

// An enum is a sum whose arms carry nothing, and travels as one.
func TestEncodeData_Enum(t *testing.T) {
	schema := []conf.Field{{Name: "status", Type: conf.FieldType{Base: kind.Enum, Values: []string{"idle", "busy"}}}}
	out, err := encodeRecord(map[string]any{"status": "busy"}, schema)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"busy": nil}, out["status"])
}

// A sum under test travels bare, as a value of the root type.
func TestEncodeData_SumRoot(t *testing.T) {
	root := conf.FieldType{Base: kind.Sum, Variants: []conf.Variant{
		{Name: "silent"},
		{Name: "push", Type: &conf.FieldType{Base: kind.Uint64}},
	}}
	out, err := EncodeData(map[string]any{"push": uint64(1) << 60}, root)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"push": "1152921504606846976"}, out)
}

// The wire must carry type names literally. Writer.Write deliberately disables
// HTML escaping, so a hand-rolled worker parser never sees
// "optional\u003cstring\u003e" — the mangled form escaping would produce.
func TestWriter_NoHTMLEscaping(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	str := conf.FieldType{Base: kind.String}
	require.NoError(t, w.Write(NewBindRequest(
		conf.FieldType{Base: kind.Struct, Fields: []conf.Field{
			{Name: "profile", Type: conf.FieldType{Base: kind.Optional, Elem: &str}},
		}},
		"customer", "binary", false)))
	line := buf.String()
	assert.Contains(t, line, `"optional<string>"`)
	assert.NotContains(t, line, `\u003c`)
	assert.Contains(t, line, `"op":"bind"`)
	assert.Contains(t, line, `"schema":{"type":"struct","fields":`, "the root node has no name")
}

func TestNewRequests_StampOp(t *testing.T) {
	assert.Equal(t, OpPing, NewPingRequest().Op)
	assert.Equal(t, OpBind, NewBindRequest(conf.FieldType{Base: kind.Struct}, "", "", false).Op)
	assert.Equal(t, OpSerialize, NewSerializeRequest("", nil).Op)
	assert.Equal(t, OpDeserialize, NewDeserializeRequest("", "").Op)
	assert.Equal(t, OpExit, NewExitRequest().Op)
}

// A recursive type is a ref inside its own definition, and the bind message
// carries the definition once.
func TestNewBindRequest_Definitions(t *testing.T) {
	tree := &conf.FieldType{Base: kind.Struct, Name: "Tree"}
	ref := conf.FieldType{Base: kind.Ref, Name: "Tree", Def: tree}
	tree.Fields = []conf.Field{
		{Name: "v", Type: conf.FieldType{Base: kind.Uint8}},
		{Name: "kids", Type: conf.FieldType{Base: kind.List, Elem: &ref}},
	}
	req := NewBindRequest(*tree, "tree", "binary", false)
	assert.Equal(t, "list<ref<Tree>>", req.Schema.Fields[1].Type)
	assert.Equal(t, map[string]SchemaField{"Tree": {Type: kind.Struct, Fields: []SchemaField{
		{Name: "v", Type: kind.Uint8}, {Name: "kids", Type: "list<ref<Tree>>"},
	}}}, req.Definitions)

	out, err := EncodeData(map[string]any{"v": 1, "kids": []any{map[string]any{"v": 2, "kids": []any{}}}}, *tree)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"v": 1, "kids": []any{map[string]any{"v": 2, "kids": []any{}}}}, out)
}

func TestSchemaFields_ArrayOfStructCarriesFields(t *testing.T) {
	point := conf.FieldType{Base: kind.Struct, Fields: []conf.Field{field("x", kind.Int32)}}
	sf := SchemaFields([]conf.Field{{Name: "pts", Type: conf.FieldType{Base: kind.Array, Elem: &point, ArrayN: 2}}})
	require.Len(t, sf, 1)
	assert.Equal(t, []SchemaField{{Name: "x", Type: kind.Int32}}, sf[0].Fields)
}
