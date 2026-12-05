// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chengxilo/serify/internal/half"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// A value is read without its type (idl.Value) and decoded here against the
// type it is checked against: whether `paid` is an arm or `{ k: v }` a record
// or a map is the type's decision, and an integer is read exactly through
// big.Int, then range-checked.

var (
	maxUint128 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))
	maxInt128  = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 127), big.NewInt(1))
	minInt128  = new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127))
)

// DecodeLiteral decodes src, a value literal as a case writes it after `=`, as
// a value of ft. name is where the text came from, for the positions in errors.
func DecodeLiteral(ft FieldType, name, src string) (any, error) {
	v, err := idl.ParseValue(name, src)
	if err != nil {
		return nil, err
	}
	return decodeValue(ft, v)
}

// decodeValue decodes v as a value of ft and checks it against ft's
// refinements.
func decodeValue(ft FieldType, v *idl.Value) (any, error) {
	d, err := decodeShape(ft, v)
	if err != nil {
		return nil, err
	}
	if d != nil {
		if err := checkRefinements(ft, d); err != nil {
			return nil, valueErr(v, "%v", err)
		}
	}
	return d, nil
}

func valueErr(v *idl.Value, format string, args ...any) error {
	return &idl.Error{Pos: v.Pos, Msg: fmt.Sprintf(format, args...)}
}

func isWord(v *idl.Value, w string) bool { return v.Kind == idl.VWord && !v.Neg && v.Text == w }

func decodeShape(ft FieldType, v *idl.Value) (any, error) {
	if isWord(v, "null") {
		if ft.Base != kind.Optional {
			return nil, valueErr(v, "null is only allowed for an option, not %s", ft.label())
		}
		return nil, nil
	}

	switch ft.Base {
	case kind.Uint8, kind.Uint16, kind.Uint32, kind.Int8, kind.Int16, kind.Int32,
		kind.Uint64, kind.Int64, kind.Uint128, kind.Int128:
		if v.Kind != idl.VInt {
			return nil, valueErr(v, "expected an integer for %s, got %s", ft.label(), describe(v))
		}
		if err := checkIntRange(ft.Base, v.Int); err != nil {
			return nil, valueErr(v, "%v", err)
		}
		switch ft.Base {
		case kind.Uint64:
			return v.Int.Uint64(), nil
		case kind.Int64:
			return v.Int.Int64(), nil
		case kind.Uint128, kind.Int128:
			return new(big.Int).Set(v.Int), nil
		}
		return int(v.Int.Int64()), nil

	case kind.Int:
		if v.Kind != idl.VInt {
			return nil, valueErr(v, "expected an integer for %s, got %s", ft.label(), describe(v))
		}
		return new(big.Int).Set(v.Int), nil

	case kind.Bits:
		if v.Kind != idl.VString || strings.Trim(v.Str, "01") != "" {
			return nil, valueErr(v, "bits are written as a string of 0 and 1, got %s", describe(v))
		}
		return v.Str, nil

	case kind.Float32, kind.Float64, kind.Float16, kind.BFloat16:
		return decodeFloat(ft.Base, v)

	case kind.Ref:
		return decodeValue(*ft.Def, v)

	case kind.Bool:
		if isWord(v, "true") {
			return true, nil
		}
		if isWord(v, "false") {
			return false, nil
		}
		return nil, valueErr(v, "expected true or false, got %s", describe(v))

	case kind.String:
		if v.Kind != idl.VString {
			return nil, valueErr(v, "expected a quoted string, got %s", describe(v))
		}
		return v.Str, nil

	case kind.Enum:
		if v.Kind != idl.VWord || v.Neg {
			return nil, valueErr(v, "expected an arm of %s (%s), got %s", ft.label(), strings.Join(ft.Values, ", "), describe(v))
		}
		if !slices.Contains(ft.Values, v.Text) {
			return nil, valueErr(v, "%s is not an arm of %s (arms: %s)", v.Text, ft.label(), strings.Join(ft.Values, ", "))
		}
		return v.Text, nil

	case kind.Bytes:
		return decodeBytes(v)

	case kind.Optional:
		inner := v
		if v.Kind == idl.VCall && v.Text == "some" {
			inner = v.Arg
		}
		d, err := decodeValue(*ft.Elem, inner)
		if err != nil || ft.Elem.Base != kind.Optional {
			return d, err
		}
		return Some{Value: d}, nil

	case kind.List, kind.Array:
		if v.Kind != idl.VList {
			return nil, valueErr(v, "expected a list [...] for %s, got %s", ft.label(), describe(v))
		}
		if ft.Base == kind.Array && len(v.Items) != ft.ArrayN {
			return nil, valueErr(v, "%s needs exactly %d elements, got %d", ft, ft.ArrayN, len(v.Items))
		}
		out := make([]any, len(v.Items))
		for i, item := range v.Items {
			d, err := decodeValue(*ft.Elem, item)
			if err != nil {
				return nil, err
			}
			out[i] = d
		}
		return out, nil

	case kind.Set, kind.Bag:
		if v.Kind != idl.VList {
			return nil, valueErr(v, "expected a list [...] for %s, got %s", ft.label(), describe(v))
		}
		out := make([]any, len(v.Items))
		seen := map[string]bool{}
		for i, item := range v.Items {
			d, err := decodeValue(*ft.Elem, item)
			if err != nil {
				return nil, err
			}
			if id := identity(d); ft.Base == kind.Set {
				if seen[id] {
					return nil, valueErr(item, "a set holds each element once; this one appears twice")
				}
				seen[id] = true
			}
			out[i] = d
		}
		return out, nil

	case kind.Map, kind.OMap:
		if v.Kind != idl.VMap {
			return nil, valueErr(v, "expected { key: value, ... } for %s, got %s", ft.label(), describe(v))
		}
		if PairKeyed(ft) {
			return decodeEntries(ft, v)
		}
		out := make(map[string]any, len(v.Entries))
		for _, e := range v.Entries {
			k, err := mapKey(*ft.Key, e.Key)
			if err != nil {
				return nil, err
			}
			if _, dup := out[k]; dup {
				return nil, valueErr(e.Key, "key %s appears twice", k)
			}
			d, err := decodeValue(*ft.Elem, e.Val)
			if err != nil {
				return nil, err
			}
			out[k] = d
		}
		return out, nil

	case kind.Struct:
		if v.Kind != idl.VMap {
			return nil, valueErr(v, "expected { field: value, ... } for %s, got %s", ft.label(), describe(v))
		}
		out := make(map[string]any, len(v.Entries))
		for _, e := range v.Entries {
			if e.Key.Kind != idl.VWord || e.Key.Neg {
				return nil, valueErr(e.Key, "expected a field name of %s, got %s", ft.label(), describe(e.Key))
			}
			name := e.Key.Text
			i := slices.IndexFunc(ft.Fields, func(f Field) bool { return f.Name == name })
			if i < 0 {
				names := make([]string, len(ft.Fields))
				for j, f := range ft.Fields {
					names[j] = f.Name
				}
				return nil, valueErr(e.Key, "field %s is not in %s (fields: %s)", name, ft.label(), strings.Join(names, ", "))
			}
			if _, dup := out[name]; dup {
				return nil, valueErr(e.Key, "field %s appears twice", name)
			}
			d, err := decodeValue(ft.Fields[i].Type, e.Val)
			if err != nil {
				return nil, err
			}
			out[name] = d
		}
		return out, nil

	case kind.Sum:
		// The in-memory form is always {tag: payload}, payload nil for an arm
		// that carries nothing, so it travels uniformly.
		if v.Kind != idl.VWord && v.Kind != idl.VCall || v.Neg {
			return nil, valueErr(v, "expected an arm of %s, got %s", ft.label(), describe(v))
		}
		arm := findVariant(ft.Variants, v.Text)
		if arm == nil {
			return nil, unknownArm(v, ft, v.Text)
		}
		switch {
		case v.Kind == idl.VWord && arm.Type != nil:
			return nil, valueErr(v, "arm %s carries a payload: write %s(...)", v.Text, v.Text)
		case v.Kind == idl.VCall && arm.Type == nil:
			return nil, valueErr(v, "arm %s carries nothing: write %s alone", v.Text, v.Text)
		case arm.Type == nil:
			return map[string]any{v.Text: nil}, nil
		}
		payload, err := decodeValue(*arm.Type, v.Arg)
		if err != nil {
			return nil, err
		}
		return map[string]any{v.Text: payload}, nil
	}
	return nil, valueErr(v, "cannot write a value of %s yet", ft.label())
}

var halfFormats = map[string]half.Format{kind.Float16: half.Float16, kind.BFloat16: half.BFloat16}

var smallIntRange = map[string][2]int64{
	kind.Uint8:  {0, math.MaxUint8},
	kind.Uint16: {0, math.MaxUint16},
	kind.Uint32: {0, math.MaxUint32},
	kind.Int8:   {math.MinInt8, math.MaxInt8},
	kind.Int16:  {math.MinInt16, math.MaxInt16},
	kind.Int32:  {math.MinInt32, math.MaxInt32},
}

// decodeFloat accepts an integer or a decimal float literal, nan, inf and
// -inf. A finite float32 value too large for float32 is rejected rather than
// left to become infinity on the way to the wire.
func decodeFloat(base string, v *idl.Value) (float64, error) {
	var f float64
	switch {
	case v.Kind == idl.VInt:
		f, _ = new(big.Float).SetInt(v.Int).Float64()
		if math.IsInf(f, 0) {
			return 0, valueErr(v, "value %s out of range for %s", v.Int, base)
		}
	case v.Kind == idl.VFloat:
		var err error
		if f, err = strconv.ParseFloat(v.Text, 64); err != nil {
			return 0, valueErr(v, "malformed number %s", v.Text)
		}
	case isWord(v, "nan"):
		f = math.NaN()
	case v.Kind == idl.VWord && v.Text == "inf":
		f = math.Inf(1)
		if v.Neg {
			f = math.Inf(-1)
		}
	case v.Kind == idl.VCall && v.Text == "ieee":
		return 0, valueErr(v, "exact float bit patterns are not supported yet")
	default:
		return 0, valueErr(v, "expected a number, nan or inf, got %s", describe(v))
	}
	if base == kind.Float32 && !math.IsInf(f, 0) && math.IsInf(float64(float32(f)), 0) {
		return 0, valueErr(v, "value %v out of range for float32", f)
	}
	if h, ok := halfFormats[base]; ok {
		rounded := h.ToFloat64(h.FromFloat64(f))
		if !math.IsInf(f, 0) && math.IsInf(rounded, 0) {
			return 0, valueErr(v, "value %v out of range for %s", f, base)
		}
	}
	return f, nil
}

// decodeBytes accepts a hex literal, 0x followed by two digits a byte, or a
// list of integers 0..255.
func decodeBytes(v *idl.Value) (any, error) {
	switch v.Kind {
	case idl.VList:
		out := make([]any, len(v.Items))
		for i, item := range v.Items {
			d, err := decodeValue(FieldType{Base: kind.Uint8}, item)
			if err != nil {
				return nil, err
			}
			out[i] = d
		}
		return out, nil
	case idl.VInt:
		digits, ok := strings.CutPrefix(strings.ToLower(v.Text), "0x")
		if !ok {
			return nil, valueErr(v, "bytes are written 0x<hex> or as a list of 0..255, got %s", describe(v))
		}
		if len(digits)%2 != 0 {
			return nil, valueErr(v, "%s has an odd number of hex digits: two make one byte", v.Text)
		}
		return digits, nil
	}
	return nil, valueErr(v, "bytes are written 0x<hex> or as a list of 0..255, got %s", describe(v))
}

// decodeEntries decodes a map or an omap held as a list of entries, keeping the
// order they are written in.
func decodeEntries(ft FieldType, v *idl.Value) ([]Entry, error) {
	out := make([]Entry, len(v.Entries))
	seen := map[string]bool{}
	for i, e := range v.Entries {
		k, err := decodeValue(*ft.Key, e.Key)
		if err != nil {
			return nil, err
		}
		id := identity(k)
		if seen[id] {
			return nil, valueErr(e.Key, "this key appears twice")
		}
		seen[id] = true
		d, err := decodeValue(*ft.Elem, e.Val)
		if err != nil {
			return nil, err
		}
		out[i] = Entry{Key: k, Value: d}
	}
	return out, nil
}

// identity is a decoded value's text, equal for equal values: what a set's
// elements and a map's keys are told apart by.
func identity(d any) string {
	b, err := json.Marshal(d)
	if err != nil {
		panic(fmt.Sprintf("identity: %v", err))
	}
	return string(b)
}

// mapKey decodes a map key against the key type and returns the text it
// travels as: the wire carries a map as a JSON object.
func mapKey(key FieldType, v *idl.Value) (string, error) {
	d, err := decodeValue(key, v)
	if err != nil {
		return "", err
	}
	switch x := d.(type) {
	case string:
		return x, nil
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), nil
	}
	return asBigInt(d).String(), nil
}

// checkRefinements checks a decoded value against every refinement its type
// carries.
func checkRefinements(ft FieldType, v any) error {
	for _, r := range ft.Refine {
		if err := checkRefinement(ft, r, v); err != nil {
			return err
		}
	}
	return nil
}

func checkRefinement(ft FieldType, r *idl.Refinement, v any) error {
	declared := ft.String() + r.Src
	if strings.HasPrefix(r.Src, "~") {
		declared = ft.String() + " " + r.Src
	}
	switch ft.Base {
	case kind.Uint8, kind.Uint16, kind.Uint32, kind.Uint64, kind.Uint128,
		kind.Int8, kind.Int16, kind.Int32, kind.Int64, kind.Int128, kind.Int:
		if b := asBigInt(v); !r.ContainsInt(b) {
			return fmt.Errorf("value %s is outside %s", b, declared)
		}
	case kind.Float32, kind.Float64, kind.Float16, kind.BFloat16:
		if f := v.(float64); r.Finite && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return fmt.Errorf("value %v is not finite, as %s requires", f, declared)
		}
	case kind.String:
		s := v.(string)
		if n := utf8.RuneCountInString(s); !r.ContainsLen(n) {
			return fmt.Errorf("%q has length %d, outside %s", s, n, declared)
		}
		if !r.Matches(s) {
			return fmt.Errorf("%q does not match %s", s, declared)
		}
	case kind.Bits:
		if n := len(v.(string)); !r.ContainsLen(n) {
			return fmt.Errorf("%d bits, outside %s", n, declared)
		}
	case kind.Bytes:
		var n int
		switch b := v.(type) {
		case string:
			n = len(b) / 2 // hex digits
		case []any:
			n = len(b)
		}
		if !r.ContainsLen(n) {
			return fmt.Errorf("%d bytes, outside %s", n, declared)
		}
	case kind.List, kind.Array, kind.Set, kind.Bag:
		if n := len(v.([]any)); !r.ContainsLen(n) {
			return fmt.Errorf("%d elements, outside %s", n, declared)
		}
	case kind.Map, kind.OMap:
		n := 0
		switch m := v.(type) {
		case map[string]any:
			n = len(m)
		case []Entry:
			n = len(m)
		}
		if !r.ContainsLen(n) {
			return fmt.Errorf("%d entries, outside %s", n, declared)
		}
	}
	return nil
}

func asBigInt(v any) *big.Int {
	switch x := v.(type) {
	case int:
		return big.NewInt(int64(x))
	case int64:
		return big.NewInt(x)
	case uint64:
		return new(big.Int).SetUint64(x)
	case *big.Int:
		return x
	}
	panic(fmt.Sprintf("asBigInt: %T is not a decoded integer", v))
}

func checkIntRange(base string, b *big.Int) error {
	var ok bool
	switch base {
	case kind.Uint64:
		ok = b.IsUint64()
	case kind.Int64:
		ok = b.IsInt64()
	case kind.Uint128:
		ok = b.Sign() >= 0 && b.Cmp(maxUint128) <= 0
	case kind.Int128:
		ok = b.Cmp(minInt128) >= 0 && b.Cmp(maxInt128) <= 0
	default:
		r := smallIntRange[base]
		ok = b.IsInt64() && b.Int64() >= r[0] && b.Int64() <= r[1]
	}
	if !ok {
		return fmt.Errorf("value %s out of range for %s", b, base)
	}
	return nil
}

// describe names what a value literal is, for type-mismatch errors.
func describe(v *idl.Value) string {
	switch v.Kind {
	case idl.VString:
		return "a string"
	case idl.VInt, idl.VFloat:
		return "the number " + v.Text
	case idl.VList:
		return "a list"
	case idl.VMap:
		return "{ ... }"
	case idl.VCall:
		return v.Text + "(...)"
	}
	if v.Neg {
		return "-" + v.Text
	}
	return v.Text
}

func unknownArm(v *idl.Value, ft FieldType, tag string) error {
	names := make([]string, len(ft.Variants))
	for i, a := range ft.Variants {
		names[i] = a.Name
	}
	return valueErr(v, "%s is not an arm of %s (arms: %s)", tag, ft.label(), strings.Join(names, ", "))
}

// findVariant returns the variant with the given tag, or nil.
func findVariant(vs []Variant, tag string) *Variant {
	for i := range vs {
		if vs[i].Name == tag {
			return &vs[i]
		}
	}
	return nil
}
