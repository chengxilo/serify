// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMapOf(t *testing.T) {
	inner := MapOf("x", uint32(7))
	list := []*FieldMap{MapOf("k", "v")}
	fm := MapOf(
		"uint8", uint8(1),
		"uint16", uint16(2),
		"uint32", uint32(3),
		"uint64", uint64(4),
		"int8", int8(-1),
		"int16", int16(-2),
		"int32", int32(-3),
		"int64", int64(-4),
		"float32", float32(1.5),
		"float64", 2.5,
		"b", true,
		"s", "hello",
		"bs", []byte{0xAA},
		"ls", []string{"x"},
		"opt", strPtr("opt"),
		"arr", [4]uint32{1, 2, 3, 4},
		"struct", inner,
		"list_struct", list,
	)
	want(t, uint8(1))(fm.GetU8("uint8"))
	want(t, uint32(3))(fm.GetU32("uint32"))
	want(t, int64(-4))(fm.GetI64("int64"))
	want(t, float32(1.5))(fm.GetF32("float32"))
	want(t, true)(fm.GetBool("b"))
	want(t, strPtr("opt"))(fm.GetOptionalString("opt"))
	want(t, []uint32{1, 2, 3, 4})(fm.GetListU32("arr"))
	want(t, inner)(fm.GetStruct("struct"))
	want(t, list)(fm.GetListStruct("list_struct"))
}

func TestMapOf_RejectsMalformedPairs(t *testing.T) {
	assert.PanicsWithValue(t, "serify.MapOf: 3 arguments, want key/value pairs",
		func() { MapOf("a", uint32(1), "orphan") }) //nolint:staticcheck // the odd count is what is under test
	assert.PanicsWithValue(t, "serify.MapOf: key 0 is int, want string",
		func() { MapOf(1, uint32(1)) })
}

func testRecordFM(profile *string) *FieldMap {
	fm := MapOf(
		"user_id", uint64(42),
		"username", "Alice",
		"score", float32(1.5),
		"active", true,
		"metadata", []byte{0xCA, 0xFE},
		"tags", []string{"admin", "user"},
		"counts", []uint32{1, 2, 3, 4},
		"address", MapOf("street", "Main St", "zip", uint32(12345)),
	)
	fm.SetOptionalString("profile", profile)
	fm.SetMap("scores", map[string]any{"math": uint32(95), "english": uint32(87)})
	fm.SetMap("labels", map[string]any{"urgent": MapOf("value", "important", "priority", uint32(1))})
	return fm
}

func TestReflect_FillExtract(t *testing.T) {
	for _, profile := range []*string{strPtr("bio text"), nil} {
		t.Run(fmt.Sprint(profile != nil), func(t *testing.T) {
			fm := testRecordFM(profile)
			var msg testRecord
			require.NoError(t, reflectFill(reflect.ValueOf(&msg).Elem(), fm))
			assert.Equal(t, testRecord{
				UserID:   42,
				Username: "Alice",
				Score:    1.5,
				Active:   true,
				Metadata: []byte{0xCA, 0xFE},
				Tags:     []string{"admin", "user"},
				Profile:  profile,
				Counts:   [4]uint32{1, 2, 3, 4},
				Address:  addrFields{Street: "Main St", Zip: 12345},
				Scores:   map[string]uint32{"math": 95, "english": 87},
				Labels:   map[string]labelFields{"urgent": {Value: "important", Priority: 1}},
			}, msg)

			out := NewFieldMap()
			reflectExtract(reflect.ValueOf(&msg).Elem(), out)
			assert.Equal(t, fm, out)
		})
	}
}

// TestReflect_GenericArray proves arbitrary array<T,N> element types (not just
// [4]uint32) round-trip through the reflection bridge.
func TestReflect_GenericArray(t *testing.T) {
	type box struct {
		Vals  [3]uint64
		Names [2]string
	}
	src := box{Vals: [3]uint64{1, math.MaxUint64, 3}, Names: [2]string{"a", "b"}}
	fm := NewFieldMap()
	reflectExtract(reflect.ValueOf(&src).Elem(), fm)

	var dst box
	require.NoError(t, reflectFill(reflect.ValueOf(&dst).Elem(), fm))
	assert.Equal(t, src, dst)
}

// A field whose Go type cannot hold the case data must be a hard error, not a
// silent zero fill. The real case that motivated this: a uint128 schema field
// bound to a [16]byte model field (an SDK that stores an id as opaque bytes).
// Zero-filling produced wrong bytes with no diagnostic, and a false pass on any
// case whose expected value happened to be zero. Without a Converter that is
// still the outcome.
func TestReflectFill_ShapeMismatchIsAnError(t *testing.T) {
	type msgID [16]byte
	tests := map[string]struct {
		dst   any
		field string
		value any
	}{
		"array field, scalar data":    {&struct{ ID [16]byte }{}, "id", big.NewInt(42)},
		"defined array, no converter": {&struct{ ID msgID }{}, "id", big.NewInt(1)},
		"struct field, scalar data":   {&struct{ Nested struct{ A uint32 } }{}, "nested", "not a struct"},
		"map field, scalar data":      {&struct{ Labels map[string]uint32 }{}, "labels", "not a map"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := reflectFill(reflect.ValueOf(tc.dst).Elem(), MapOf(tc.field, tc.value))
			assert.ErrorContains(t, err, tc.field)
		})
	}
}

// A model field the schema does not mention stays untouched -- that is not a
// mismatch, and must keep working.
func TestReflectFill_UnmentionedFieldIsSkipped(t *testing.T) {
	type box struct{ A, B uint32 }
	dst := box{B: 99}
	require.NoError(t, reflectFill(reflect.ValueOf(&dst).Elem(), MapOf("a", uint32(7))))
	assert.Equal(t, box{A: 7, B: 99}, dst)
}

// A Converter lets a model field of an otherwise-unmappable Go type ride a
// serify-native representation, with the worker stating the mapping. This mirrors
// iggy's MessageID: a defined [16]byte the schema declares as uint128, where the
// byte order is the worker's to fix (little-endian here).
func TestConverter_RoundTrip(t *testing.T) {
	type msgID [16]byte
	type header struct {
		ID msgID `serify:"id"`
	}
	codec := reflectCodec{converters: map[reflect.Type]Converter{
		reflect.TypeOf(msgID{}): NewConverter(
			func(v *big.Int) (msgID, error) {
				var id msgID
				v.FillBytes(id[:])
				slices.Reverse(id[:])
				return id, nil
			},
			func(id msgID) *big.Int {
				slices.Reverse(id[:])
				return new(big.Int).SetBytes(id[:])
			},
		),
	}}

	var h header
	require.NoError(t, codec.fill(reflect.ValueOf(&h).Elem(), MapOf("id", big.NewInt(0x0102))))
	assert.Equal(t, msgID{0x02, 0x01}, h.ID)

	out := NewFieldMap()
	codec.extract(reflect.ValueOf(&h).Elem(), out)
	want(t, big.NewInt(0x0102))(out.GetBig("id"))
}

// ident stands in for a whole-type converter over an SDK type behind a
// constructor (the unexported field makes it constructible only here).
type ident struct{ tag string }

// A whole-type converter folds a flattened sum type (kind + payload fields) into
// a single value, the way iggy's identifier maps kind/numeric_value/string_value
// onto one constructor-built Identifier. The same converter serves the type at
// the top level (the model IS the sum type) and nested inside another model.
func TestConverter_WholeType(t *testing.T) {
	codec := reflectCodec{converters: map[reflect.Type]Converter{
		reflect.TypeOf(ident{}): NewConverter(
			func(fm *FieldMap) (ident, error) {
				kind, _ := fm.GetString("kind")
				switch kind {
				case "num":
					n, _ := fm.GetU32("num_value")
					return ident{tag: fmt.Sprintf("num:%d", n)}, nil
				case "str":
					s, _ := fm.GetString("str_value")
					return ident{tag: "str:" + s}, nil
				default:
					return ident{}, fmt.Errorf("bad kind %q", kind)
				}
			},
			func(id ident) *FieldMap {
				return MapOf("kind", "raw", "str_value", id.tag, "num_value", uint32(0))
			},
		),
	}}

	t.Run("top-level model", func(t *testing.T) {
		var id ident
		require.NoError(t, codec.fillRoot(reflect.ValueOf(&id).Elem(), MapOf("kind", "num", "num_value", uint32(7))))
		assert.Equal(t, "num:7", id.tag)

		out, ok := codec.extractRoot(reflect.ValueOf(&id).Elem()).(*FieldMap)
		require.True(t, ok)
		want(t, "num:7")(out.GetString("str_value"))
	})

	t.Run("nested field", func(t *testing.T) {
		var req struct {
			StreamID ident `serify:"stream_id"`
		}
		fm := MapOf("stream_id", MapOf("kind", "str", "str_value", "orders"))
		require.NoError(t, codec.fill(reflect.ValueOf(&req).Elem(), fm))
		assert.Equal(t, "str:orders", req.StreamID.tag)
	})
}

// An anonymous embedded struct is flattened into the parent's level, matching Go
// promotion and encoding/json -- so an SDK type that groups fields in an embedded
// struct (iggy's CreateConsumerGroup embeds TopicPath) maps to a flat schema
// with no shim. A whole-type converter on a field inside the embed still fires.
func TestReflect_EmbeddedFlattening(t *testing.T) {
	type topicPath struct {
		StreamID ident `serify:"stream_id"`
		TopicID  ident `serify:"topic_id"`
	}
	type request struct {
		topicPath
		Name string `serify:"name"`
	}
	codec := reflectCodec{converters: map[reflect.Type]Converter{
		reflect.TypeOf(ident{}): NewConverter(
			func(fm *FieldMap) (ident, error) {
				s, _ := fm.GetString("v")
				return ident{tag: s}, nil
			},
			func(id ident) *FieldMap { return MapOf("v", id.tag) },
		),
	}}
	fm := MapOf("stream_id", MapOf("v", "s1"), "topic_id", MapOf("v", "t1"), "name", "grp")

	var req request
	require.NoError(t, codec.fill(reflect.ValueOf(&req).Elem(), fm))
	assert.Equal(t, request{topicPath{ident{"s1"}, ident{"t1"}}, "grp"}, req)

	out := NewFieldMap()
	codec.extract(reflect.ValueOf(&req).Elem(), out)
	assert.Equal(t, fm, out, "embedded fields extract at the top level, not under topic_path")
}

func TestReflectFill_SnakeCaseMapping(t *testing.T) {
	var msg testRecord
	require.NoError(t, reflectFill(reflect.ValueOf(&msg).Elem(), MapOf("user_id", uint64(99), "username", "Bob")))
	assert.Equal(t, uint64(99), msg.UserID, "via serify tag")
	assert.Equal(t, "Bob", msg.Username, "via snake_case")
}
