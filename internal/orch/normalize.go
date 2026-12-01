// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/kind"
)

// canonical puts a wire value of ft into one form for every equal value, so a
// comparison of two does not depend on what the type leaves free: the order of
// a set's or a bag's elements, and of a map's entries when it travels as a list
// of them. A value not of ft's shape is left as it is, for the diff to show.
func canonical(v any, ft conf.FieldType) any {
	switch ft.Base {
	case kind.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return v
		}
		out := make(map[string]any, len(obj))
		for k, x := range obj {
			out[k] = x
			if i := slices.IndexFunc(ft.Fields, func(f conf.Field) bool { return f.Name == k }); i >= 0 {
				out[k] = canonical(x, ft.Fields[i].Type)
			}
		}
		return out
	case kind.Optional:
		if obj, ok := v.(map[string]any); ok {
			if some, ok := obj["some"]; ok && len(obj) == 1 {
				return map[string]any{"some": canonical(some, *ft.Elem)}
			}
		}
		return v
	case kind.List, kind.Array:
		return eachElem(v, *ft.Elem)
	case kind.Set, kind.Bag:
		return sortedByText(eachElem(v, *ft.Elem))
	case kind.Map, kind.OMap:
		if !conf.PairKeyed(ft) {
			obj, ok := v.(map[string]any)
			if !ok {
				return v
			}
			out := make(map[string]any, len(obj))
			for k, x := range obj {
				out[k] = canonical(x, *ft.Elem)
			}
			return out
		}
		entries := eachElem(v, conf.FieldType{Base: entryBase, Key: ft.Key, Elem: ft.Elem})
		if ft.Base == kind.OMap {
			return entries
		}
		return sortedByText(entries)
	case entryBase:
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return v
		}
		return []any{canonical(pair[0], *ft.Key), canonical(pair[1], *ft.Elem)}
	case kind.Ref:
		return canonical(v, *ft.Def)
	case kind.Sum:
		obj, ok := v.(map[string]any)
		if !ok || len(obj) != 1 {
			return v
		}
		for tag, payload := range obj {
			for _, variant := range ft.Variants {
				if variant.Name == tag && variant.Type != nil {
					return map[string]any{tag: canonical(payload, *variant.Type)}
				}
			}
		}
		return v
	}
	return v
}

// entryBase marks one [key, value] entry of a map or an omap, which has no
// kind of its own.
const entryBase = "entry"

func eachElem(v any, elem conf.FieldType) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(arr))
	for i, x := range arr {
		out[i] = canonical(x, elem)
	}
	return out
}

// sortedByText orders a list's elements by their JSON text, which is the same
// for equal wire values.
func sortedByText(v any) any {
	arr, ok := v.([]any)
	if !ok {
		return v
	}
	text := func(x any) string {
		b, err := json.Marshal(x)
		if err != nil {
			panic(err)
		}
		return string(b)
	}
	out := slices.Clone(arr)
	slices.SortFunc(out, func(a, b any) int { return strings.Compare(text(a), text(b)) })
	return out
}
