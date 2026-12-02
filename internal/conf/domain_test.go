// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/idl"
)

func finiteFloats(t *testing.T) Domains {
	t.Helper()
	r, err := idl.ParseDomain("float64", "[finite]")
	require.NoError(t, err)
	return Domains{"float64": r}
}

// Every place a scalar can sit is reached: a record field, an option, a list
// element, a map value and key, an entry, a sum's payload and a recursive use.
func TestOutsideDomain_FindsTheScalar(t *testing.T) {
	const fields = "a: float64, o: option<float64>, l: list<float64>, m: map<string, float64>, " +
		"k: map<float64, bool>, e: map<P, float64>, s: S, r: R"
	const extra = "type P = { x: uint8 }\ntype S = | none | some(float64)\ntype R = { v: float64, next: option<R> }"
	for _, tc := range []struct{ value, where string }{
		{"a: nan", ".a"},
		{"o: inf", ".o"},
		{"l: [1.0, -inf]", ".l[1]"},
		{`m: { "x": 1.0, "y": nan }`, `.m["y"]`},
		{"k: { nan: true }", `.k["NaN"] (the key)`},
		{"e: { { x: 1 }: inf }", ".e[0].value"},
		{"s: some(nan)", ".s.some"},
		{"r: { v: 1.0, next: { v: nan, next: null } }", ".r.next.v"},
	} {
		t.Run(tc.where, func(t *testing.T) {
			data, err := loadOneCase(t, fields, tc.value, extra)
			require.NoError(t, err)
			set, err := load(t, "type T = { "+fields+" }\n"+extra+"\ntest T {\n  formats: binary(bytes)\n  case c1 = { a: 0.0 }\n}\n")
			require.NoError(t, err)
			where, why := OutsideDomain(set.Types[0].Root, data, finiteFloats(t))
			require.Error(t, why)
			assert.Equal(t, tc.where, where)
			assert.Contains(t, why.Error(), "float64[finite]")
		})
	}
}

func TestOutsideDomain_Covered(t *testing.T) {
	data, err := loadOneCase(t, "a: float64, b: float32, l: list<float64>", "a: 1.5, b: nan, l: [0.0, -2.5]")
	require.NoError(t, err)
	set, err := load(t, "type T = { a: float64, b: float32, l: list<float64> }\ntest T {\n  formats: binary(bytes)\n  case c1 = { a: 0.0, b: 0.0, l: [] }\n}\n")
	require.NoError(t, err)
	_, why := OutsideDomain(set.Types[0].Root, data, finiteFloats(t))
	assert.NoError(t, why, "float32 is not restricted, so its NaN is covered")
	_, why = OutsideDomain(set.Types[0].Root, data, nil)
	assert.NoError(t, why)
}
