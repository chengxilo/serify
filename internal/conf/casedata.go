// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// Case data is decoded schema-directed, not type-guessed: letting yaml.v3 pick
// Go types degrades an integer literal that overflows uint64 to float64. The
// raw yaml.Nodes are kept instead and each field is decoded into the type its
// schema entry demands, 64/128-bit integers through big.Int with a range check.

// rawTestCase mirrors TestCase but keeps the data as a yaml.Node so it can be
// decoded schema-directed once the type under test is known.
type rawTestCase struct {
	Name        string    `yaml:"name"`
	Description string    `yaml:"description"`
	Data        yaml.Node `yaml:"data"`
}

// 128-bit integer bounds.
var (
	maxUint128 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))
	maxInt128  = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 127), big.NewInt(1))
	minInt128  = new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127))
)

// decodeRoot decodes one case's data against the type under test. A record's
// data is its field list; a sum's is written directly and carried under
// `value`, where the wire's bind schema puts it.
func decodeRoot(root FieldType, n *yaml.Node) (map[string]any, error) {
	if n.Kind == 0 {
		return nil, fmt.Errorf("missing data")
	}
	v, err := decodeDataValue(root, n)
	if err != nil {
		return nil, err
	}
	if root.Base == kind.Struct {
		return v.(map[string]any), nil
	}
	return map[string]any{sumValueKey: v}, nil
}

// decodeDataValue decodes n as a value of ft and checks it against ft's
// refinements.
func decodeDataValue(ft FieldType, n *yaml.Node) (any, error) {
	v, err := decodeShape(ft, n)
	if err != nil {
		return nil, err
	}
	if v != nil {
		if err := checkRefinements(ft, v); err != nil {
			return nil, err
		}
	}
	return v, nil
}

func decodeShape(ft FieldType, n *yaml.Node) (any, error) {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	if n.Tag == "!!null" {
		if ft.Base != kind.Optional {
			return nil, fmt.Errorf("null is only allowed for optional<T>, not %s", ft.label())
		}
		return nil, nil
	}

	switch ft.Base {
	case kind.Uint8, kind.Uint16, kind.Uint32, kind.Int8, kind.Int16, kind.Int32:
		b, err := decodeExactInt(n)
		if err != nil {
			return nil, err
		}
		if err := checkIntRange(ft.Base, b); err != nil {
			return nil, err
		}
		return int(b.Int64()), nil

	case kind.Float32, kind.Float64:
		return decodeFloat(ft.Base, n)

	case kind.Bool:
		if n.Tag != "!!bool" {
			return nil, fmt.Errorf("expected true or false, got %s", describe(n))
		}

	case kind.String, kind.Enum:
		if n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
			return nil, fmt.Errorf("expected a string, got %s (quote it if it is meant as text)", describe(n))
		}
		if ft.Base == kind.Enum && !slices.Contains(ft.Values, n.Value) {
			return nil, fmt.Errorf("%q is not one of %s [%s]", n.Value, ft.label(), strings.Join(ft.Values, ", "))
		}

	case kind.Bytes:
		return decodeBytes(n)

	case kind.Uint64:
		b, err := decodeExactInt(n)
		if err != nil {
			return nil, err
		}
		if !b.IsUint64() {
			return nil, fmt.Errorf("value %s out of range for uint64", b)
		}
		return b.Uint64(), nil

	case kind.Int64:
		b, err := decodeExactInt(n)
		if err != nil {
			return nil, err
		}
		if !b.IsInt64() {
			return nil, fmt.Errorf("value %s out of range for int64", b)
		}
		return b.Int64(), nil

	case kind.Uint128:
		b, err := decodeExactInt(n)
		if err != nil {
			return nil, err
		}
		if b.Sign() < 0 || b.Cmp(maxUint128) > 0 {
			return nil, fmt.Errorf("value %s out of range for uint128", b)
		}
		return b, nil

	case kind.Int128:
		b, err := decodeExactInt(n)
		if err != nil {
			return nil, err
		}
		if b.Cmp(minInt128) < 0 || b.Cmp(maxInt128) > 0 {
			return nil, fmt.Errorf("value %s out of range for int128", b)
		}
		return b, nil

	case kind.Optional:
		if ft.Elem == nil {
			break
		}
		return decodeDataValue(*ft.Elem, n) // null was handled above

	case kind.List, kind.Array:
		if ft.Elem == nil {
			break
		}
		if n.Kind != yaml.SequenceNode {
			return nil, fmt.Errorf("expected a list, got %s", describe(n))
		}
		var items []yaml.Node
		if err := n.Decode(&items); err != nil {
			return nil, err
		}
		if ft.Base == kind.Array && len(items) != ft.ArrayN {
			return nil, fmt.Errorf("%s needs exactly %d elements, got %d", ft, ft.ArrayN, len(items))
		}
		out := make([]any, len(items))
		for i := range items {
			v, err := decodeDataValue(*ft.Elem, &items[i])
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out[i] = v
		}
		return out, nil

	case kind.Map:
		if ft.Elem == nil {
			break
		}
		if n.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("expected a mapping, got %s", describe(n))
		}
		var m map[string]yaml.Node
		if err := n.Decode(&m); err != nil {
			return nil, err
		}
		out := make(map[string]any, len(m))
		for k := range m {
			if err := checkMapKey(*ft.Key, k); err != nil {
				return nil, fmt.Errorf("key %q: %w", k, err)
			}
			item := m[k]
			v, err := decodeDataValue(*ft.Elem, &item)
			if err != nil {
				return nil, fmt.Errorf("[%q]: %w", k, err)
			}
			out[k] = v
		}
		return out, nil

	case kind.Struct:
		if n.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("expected a mapping, got %s", describe(n))
		}
		var m map[string]yaml.Node
		if err := n.Decode(&m); err != nil {
			return nil, err
		}
		out := make(map[string]any, len(m))
		for k := range m {
			i := slices.IndexFunc(ft.Fields, func(f Field) bool { return f.Name == k })
			if i < 0 {
				names := make([]string, len(ft.Fields))
				for j, f := range ft.Fields {
					names[j] = f.Name
				}
				return nil, fmt.Errorf("field %q is not in %s (fields: %s)", k, ft.label(), strings.Join(names, ", "))
			}
			item := m[k]
			v, err := decodeDataValue(ft.Fields[i].Type, &item)
			if err != nil {
				return nil, fmt.Errorf("field %q: %w", k, err)
			}
			out[k] = v
		}
		return out, nil

	case kind.Sum:
		// A variant is either a bare tag (unit variant) or a single-key map
		// {tag: payload}. Canonical in-memory form is always {tag: payload}
		// (payload nil for unit), so it travels uniformly.
		if n.Kind == yaml.ScalarNode {
			var tag string
			if err := n.Decode(&tag); err != nil {
				return nil, err
			}
			v := findVariant(ft.Variants, tag)
			if v == nil {
				return nil, unknownArm(ft, tag)
			}
			if v.Type != nil {
				return nil, fmt.Errorf("arm %q needs a payload {%s: ...}", tag, tag)
			}
			return map[string]any{tag: nil}, nil
		}
		var m map[string]yaml.Node
		if err := n.Decode(&m); err != nil {
			return nil, err
		}
		if len(m) != 1 {
			return nil, fmt.Errorf("a %s value names exactly one arm, got %d keys", ft.label(), len(m))
		}
		for tag := range m {
			v := findVariant(ft.Variants, tag)
			if v == nil {
				return nil, unknownArm(ft, tag)
			}
			if v.Type == nil {
				return map[string]any{tag: nil}, nil // unit written as {tag: null}
			}
			node := m[tag]
			payload, err := decodeDataValue(*v.Type, &node)
			if err != nil {
				return nil, fmt.Errorf("arm %q: %w", tag, err)
			}
			return map[string]any{tag: payload}, nil
		}
	}

	// bool, string and enum have been shape-checked above; their generic
	// decoding is already the right Go type.
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

var smallIntRange = map[string][2]int64{
	kind.Uint8:  {0, math.MaxUint8},
	kind.Uint16: {0, math.MaxUint16},
	kind.Uint32: {0, math.MaxUint32},
	kind.Int8:   {math.MinInt8, math.MaxInt8},
	kind.Int16:  {math.MinInt16, math.MaxInt16},
	kind.Int32:  {math.MinInt32, math.MaxInt32},
}

// decodeFloat accepts a YAML number (.nan/.inf included) or a string
// strconv.ParseFloat reads. A finite float32 value too large for float32 is
// rejected rather than left to become infinity on the way to the wire.
func decodeFloat(base string, n *yaml.Node) (float64, error) {
	var f float64
	switch {
	case n.Kind == yaml.ScalarNode && (n.Tag == "!!int" || n.Tag == "!!float"):
		if err := n.Decode(&f); err != nil {
			return 0, err
		}
	case n.Kind == yaml.ScalarNode && n.Tag == "!!str":
		var err error
		if f, err = strconv.ParseFloat(n.Value, 64); err != nil {
			return 0, fmt.Errorf("expected a number, got %s", describe(n))
		}
	default:
		return 0, fmt.Errorf("expected a number, got %s", describe(n))
	}
	if base == kind.Float32 && !math.IsInf(f, 0) && math.IsInf(float64(float32(f)), 0) {
		return 0, fmt.Errorf("value %v out of range for float32", f)
	}
	return f, nil
}

// decodeBytes accepts the two authored forms the encoder knows: a list of
// integers 0..255, or a hex string.
func decodeBytes(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, item := range n.Content {
			v, err := decodeDataValue(FieldType{Base: kind.Uint8}, item)
			if err != nil {
				return nil, fmt.Errorf("byte[%d]: %w", i, err)
			}
			out[i] = v
		}
		return out, nil
	case yaml.ScalarNode:
		if n.Tag == "!!str" {
			if _, err := hex.DecodeString(n.Value); err != nil {
				return nil, fmt.Errorf("bytes string must be hex: %w", err)
			}
			return n.Value, nil
		}
	}
	return nil, fmt.Errorf("expected a byte list or a hex string, got %s", describe(n))
}

// checkMapKey checks a map key's text against the key type. Keys travel as
// JSON object keys exactly as written, so an integer key must already be in
// the decimal form a worker parses.
func checkMapKey(key FieldType, k string) error {
	var v any = k
	switch key.Base {
	case kind.Uint8, kind.Uint16, kind.Uint32, kind.Uint64, kind.Uint128,
		kind.Int8, kind.Int16, kind.Int32, kind.Int64, kind.Int128:
		b, ok := new(big.Int).SetString(k, 10)
		if !ok || b.String() != k {
			return fmt.Errorf("expected a decimal integer for %s", key.Base)
		}
		if err := checkIntRange(key.Base, b); err != nil {
			return err
		}
		v = b
	case kind.Float32, kind.Float64:
		f, err := strconv.ParseFloat(k, 64)
		if err != nil {
			return fmt.Errorf("expected a number for %s", key.Base)
		}
		v = f
	case kind.Bool:
		if k != "true" && k != "false" {
			return fmt.Errorf("expected true or false")
		}
	case kind.Enum:
		if !slices.Contains(key.Values, k) {
			return fmt.Errorf("not one of %s [%s]", key.label(), strings.Join(key.Values, ", "))
		}
	}
	return checkRefinements(key, v)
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
		kind.Int8, kind.Int16, kind.Int32, kind.Int64, kind.Int128:
		if b := asBigInt(v); !r.ContainsInt(b) {
			return fmt.Errorf("value %s is outside %s", b, declared)
		}
	case kind.Float32, kind.Float64:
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
	case kind.Bytes:
		var n int
		switch b := v.(type) {
		case string: // hex, two digits per byte
			n = len(b) / 2
		case []any:
			n = len(b)
		}
		if !r.ContainsLen(n) {
			return fmt.Errorf("%d bytes, outside %s", n, declared)
		}
	case kind.List, kind.Array:
		if n := len(v.([]any)); !r.ContainsLen(n) {
			return fmt.Errorf("%d elements, outside %s", n, declared)
		}
	case kind.Map:
		if n := len(v.(map[string]any)); !r.ContainsLen(n) {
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

// describe names what a YAML node holds, for type-mismatch errors.
func describe(n *yaml.Node) string {
	switch n.Kind {
	case yaml.SequenceNode:
		return "a list"
	case yaml.MappingNode:
		return "a mapping"
	}
	return fmt.Sprintf("%q (%s)", n.Value, strings.TrimPrefix(n.Tag, "!!"))
}

func unknownArm(ft FieldType, tag string) error {
	names := make([]string, len(ft.Variants))
	for i, v := range ft.Variants {
		names[i] = v.Name
	}
	return fmt.Errorf("%q is not an arm of %s (arms: %s)", tag, ft.label(), strings.Join(names, ", "))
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

// decodeExactInt parses an integer scalar with full precision via big.Int's
// text unmarshalling. It accepts a bare integer literal of any size or a
// quoted decimal string, and rejects float forms (1e3, 1.5) — an integer
// field must be written as an integer.
func decodeExactInt(n *yaml.Node) (*big.Int, error) {
	var b big.Int
	if err := n.Decode(&b); err != nil {
		return nil, fmt.Errorf("expected an integer (bare or quoted decimal), got %s", describe(n))
	}
	return &b, nil
}
