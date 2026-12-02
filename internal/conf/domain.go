// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// Domains maps a scalar type to the refinement of it a worker library's native
// representation covers. A type it does not name is covered whole.
type Domains map[string]*idl.Refinement

// OutsideDomain finds the first scalar in v, a value of ft, that domains does
// not cover. It returns where in v the scalar is (".field[2]", or "" for v
// itself) and why it is outside; why is nil when every scalar is covered.
func OutsideDomain(ft FieldType, v any, domains Domains) (where string, why error) {
	if len(domains) == 0 {
		return "", nil
	}
	return outsideDomain(ft, v, domains)
}

//nolint:gocognit,cyclop // one branch per shape a value can have
func outsideDomain(ft FieldType, v any, domains Domains) (string, error) {
	switch ft.Base {
	case kind.Ref:
		return outsideDomain(*ft.Def, v, domains)

	case kind.Struct:
		obj := v.(map[string]any)
		for _, f := range ft.Fields {
			fv, ok := obj[f.Name]
			if !ok {
				continue
			}
			if where, why := outsideDomain(f.Type, fv, domains); why != nil {
				return "." + f.Name + where, why
			}
		}

	case kind.Optional:
		if v == nil {
			return "", nil
		}
		if some, ok := v.(Some); ok {
			v = some.Value
		}
		return outsideDomain(*ft.Elem, v, domains)

	case kind.List, kind.Array, kind.Set, kind.Bag:
		for i, e := range v.([]any) {
			if where, why := outsideDomain(*ft.Elem, e, domains); why != nil {
				return fmt.Sprintf("[%d]%s", i, where), why
			}
		}

	case kind.Map, kind.OMap:
		if PairKeyed(ft) {
			for i, e := range v.([]Entry) {
				if where, why := outsideDomain(*ft.Key, e.Key, domains); why != nil {
					return fmt.Sprintf("[%d].key%s", i, where), why
				}
				if where, why := outsideDomain(*ft.Elem, e.Value, domains); why != nil {
					return fmt.Sprintf("[%d].value%s", i, where), why
				}
			}
			return "", nil
		}
		obj := v.(map[string]any)
		for _, k := range slices.Sorted(maps.Keys(obj)) {
			if r := domains[ft.Key.Base]; r != nil {
				if err := checkRefinement(*ft.Key, r, keyValue(ft.Key.Base, k)); err != nil {
					return fmt.Sprintf("[%q] (the key)", k), err
				}
			}
			if where, why := outsideDomain(*ft.Elem, obj[k], domains); why != nil {
				return fmt.Sprintf("[%q]%s", k, where), why
			}
		}

	case kind.Sum:
		for tag, payload := range v.(map[string]any) {
			arm := findVariant(ft.Variants, tag)
			if arm.Type == nil {
				return "", nil
			}
			if where, why := outsideDomain(*arm.Type, payload, domains); why != nil {
				return "." + tag + where, why
			}
		}

	default:
		if r := domains[ft.Base]; r != nil {
			return "", checkRefinement(ft, r, v)
		}
	}
	return "", nil
}

// keyValue turns a map key back from the text it travels as into the value
// checkRefinement takes for its type.
func keyValue(base, text string) any {
	switch base {
	case kind.Float32, kind.Float64, kind.Float16, kind.BFloat16:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			panic(fmt.Sprintf("map key %q is not a float", text))
		}
		return f
	case kind.Uint8, kind.Uint16, kind.Uint32, kind.Uint64, kind.Uint128,
		kind.Int8, kind.Int16, kind.Int32, kind.Int64, kind.Int128, kind.Int:
		b, ok := new(big.Int).SetString(text, 10)
		if !ok {
			panic(fmt.Sprintf("map key %q is not an integer", text))
		}
		return b
	}
	return text
}
