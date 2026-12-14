// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVectors round-trips the vectors every library shares: decoding each
// wire value and encoding it back must give the value it came from, so the two
// directions cannot drift apart.
func TestVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "vectors", "vectors.json"))
	require.NoError(t, err)
	var vectors []struct {
		Name   string
		Schema SchemaField
		Data   json.RawMessage
	}
	require.NoError(t, json.Unmarshal(raw, &vectors))
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			root, err := decodeValue(v.Schema, v.Data)
			require.NoError(t, err)
			enc, err := encodeValue(v.Schema, root)
			require.NoError(t, err)
			got, err := json.Marshal(enc)
			require.NoError(t, err)
			assert.JSONEq(t, string(v.Data), string(got))
		})
	}
}

// TestPartialVectors round-trips the vectors of kinds only some libraries
// implement; this one implements them all.
func TestPartialVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "vectors", "partial", "vectors.json"))
	require.NoError(t, err)
	var vectors []struct {
		Name        string
		Schema      SchemaField
		Definitions map[string]SchemaField
		Data        json.RawMessage
	}
	require.NoError(t, json.Unmarshal(raw, &vectors))
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			require.Empty(t, unsupportedKinds(v.Schema, v.Definitions))
			schema, err := resolveRefs(v.Schema, v.Definitions)
			require.NoError(t, err)
			root, err := decodeValue(schema, v.Data)
			require.NoError(t, err)
			enc, err := encodeValue(schema, root)
			require.NoError(t, err)
			got, err := json.Marshal(enc)
			require.NoError(t, err)
			assert.JSONEq(t, string(v.Data), string(got))
		})
	}
}

// TestUnsupportedKinds holds the library to the kinds every library shares:
// each vector's schema is one it implements, and kinds.json names what it
// must report missing.
func TestUnsupportedKinds(t *testing.T) {
	var vectors, kinds []struct {
		Name        string
		Schema      SchemaField
		Unsupported []string
	}
	for path, into := range map[string]any{"vectors.json": &vectors, "kinds.json": &kinds} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "vectors", path))
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, into))
	}
	for _, v := range vectors {
		assert.Empty(t, unsupportedKinds(v.Schema, nil), v.Name)
	}
	for _, k := range kinds {
		assert.Equal(t, k.Unsupported, unsupportedKinds(k.Schema, nil), k.Name)
	}
}

func TestDecodeFieldMap_MissingField(t *testing.T) {
	sc := []SchemaField{{Name: "a", Type: "uint32"}, {Name: "b", Type: "string"}}
	_, err := DecodeFieldMap(mkRaw(t, "a", 5), sc)
	assert.EqualError(t, err, `field "b" is missing from the data`)
}

func TestEncodeFieldMap_UnsetField(t *testing.T) {
	sc := []SchemaField{{Name: "a", Type: "uint32"}, {Name: "b", Type: "string"}}
	fm := NewFieldMap()
	fm.SetU32("a", 5)
	_, err := EncodeFieldMap(fm, sc)
	assert.EqualError(t, err, `field "b" is not set`)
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
		require.ErrorContains(t, err, `field "x" is not in the schema`)
	})
}
