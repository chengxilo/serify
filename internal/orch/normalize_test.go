// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/kind"
)

// A set's or a bag's element order, and a pair-keyed map's entry order, are
// not part of the value; an omap's entry order and a list's element order are.
func TestCanonical(t *testing.T) {
	u8 := conf.FieldType{Base: kind.Uint8}
	point := conf.FieldType{Base: kind.Struct, Fields: []conf.Field{{Name: "x", Type: u8}}}
	root := conf.FieldType{Base: kind.Struct, Fields: []conf.Field{
		{Name: "set", Type: conf.FieldType{Base: kind.Set, Elem: &u8}},
		{Name: "list", Type: conf.FieldType{Base: kind.List, Elem: &u8}},
		{Name: "pairs", Type: conf.FieldType{Base: kind.Map, Key: &point, Elem: &u8}},
		{Name: "omap", Type: conf.FieldType{Base: kind.OMap, Key: &u8, Elem: &u8}},
		{Name: "nested", Type: conf.FieldType{Base: kind.List, Elem: &conf.FieldType{Base: kind.Bag, Elem: &u8}}},
	}}
	a := map[string]any{
		"set":    []any{2.0, 1.0},
		"list":   []any{2.0, 1.0},
		"pairs":  []any{[]any{map[string]any{"x": 2.0}, 0.0}, []any{map[string]any{"x": 1.0}, 0.0}},
		"omap":   []any{[]any{2.0, 0.0}, []any{1.0, 0.0}},
		"nested": []any{[]any{3.0, 1.0}},
	}
	b := map[string]any{
		"set":    []any{1.0, 2.0},
		"list":   []any{2.0, 1.0},
		"pairs":  []any{[]any{map[string]any{"x": 1.0}, 0.0}, []any{map[string]any{"x": 2.0}, 0.0}},
		"omap":   []any{[]any{2.0, 0.0}, []any{1.0, 0.0}},
		"nested": []any{[]any{1.0, 3.0}},
	}
	assert.Equal(t, canonical(a, root), canonical(b, root))

	b["list"] = []any{1.0, 2.0}
	assert.NotEqual(t, canonical(a, root), canonical(b, root), "a list's order is part of its value")
	b["list"] = []any{2.0, 1.0}
	b["omap"] = []any{[]any{1.0, 0.0}, []any{2.0, 0.0}}
	assert.NotEqual(t, canonical(a, root), canonical(b, root), "an omap's order is part of its value")
}
