// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package proto

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/half"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// Literal writes a value in its wire form, as a worker's deserialize answer
// carries it, as the value literal a case would write for it: the inverse of
// EncodeData, through the .serify syntax.
func Literal(data any, root conf.FieldType) (string, error) {
	var b strings.Builder
	if err := writeLiteral(&b, data, root); err != nil {
		return "", err
	}
	return b.String(), nil
}

func writeLiteral(b *strings.Builder, v any, ft conf.FieldType) error {
	switch ft.Base {
	case kind.Ref:
		return writeLiteral(b, v, *ft.Def)

	case kind.Float16, kind.BFloat16, kind.Float32, kind.Float64:
		f, err := wireFloat(v, ft.Base)
		if err != nil {
			return err
		}
		b.WriteString(idl.FloatLiteral(f))

	case kind.Uint64, kind.Int64, kind.Uint128, kind.Int128, kind.Int:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("expected a decimal string for %s, got %T", ft.Base, v)
		}
		b.WriteString(s)

	case kind.Uint8, kind.Uint16, kind.Uint32, kind.Int8, kind.Int16, kind.Int32:
		n, err := wireSmallInt(v)
		if err != nil {
			return err
		}
		b.WriteString(strconv.FormatInt(n, 10))

	case kind.Bool:
		t, ok := v.(bool)
		if !ok {
			return fmt.Errorf("expected a bool, got %T", v)
		}
		b.WriteString(strconv.FormatBool(t))

	case kind.String, kind.Bits:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("expected a string for %s, got %T", ft.Base, v)
		}
		b.WriteString(idl.Quote(s))

	case kind.Bytes:
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("expected hex for bytes, got %T", v)
		}
		if _, err := hex.DecodeString(s); err != nil {
			return fmt.Errorf("bytes: %w", err)
		}
		if s == "" {
			b.WriteString("[]")
		} else {
			b.WriteString("0x" + s)
		}

	case kind.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("expected an object for a record, got %T", v)
		}
		b.WriteString("{ ")
		for i, f := range ft.Fields {
			fv, ok := obj[f.Name]
			if !ok {
				return fmt.Errorf("field %q is missing", f.Name)
			}
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(f.Name + ": ")
			if err := writeLiteral(b, fv, f.Type); err != nil {
				return fmt.Errorf(".%s: %w", f.Name, err)
			}
		}
		b.WriteString(" }")

	case kind.Optional:
		tag, payload, err := single(v)
		if err != nil {
			return err
		}
		switch tag {
		case tagNone:
			b.WriteString("null")
		case tagSome:
			if ft.Elem.Base == kind.Optional {
				b.WriteString("some(")
				defer b.WriteString(")")
			}
			return writeLiteral(b, payload, *ft.Elem)
		default:
			return fmt.Errorf("expected none or some, got %q", tag)
		}

	case kind.List, kind.Array, kind.Set, kind.Bag:
		arr, ok := v.([]any)
		if !ok {
			return fmt.Errorf("expected an array for %s, got %T", ft.Base, v)
		}
		b.WriteString("[")
		for i, e := range arr {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := writeLiteral(b, e, *ft.Elem); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		b.WriteString("]")

	case kind.Map, kind.OMap:
		return writeMap(b, v, ft)

	case kind.Enum:
		tag, _, err := single(v)
		if err != nil {
			return err
		}
		if !slices.Contains(ft.Values, tag) {
			return fmt.Errorf("unknown arm %q", tag)
		}
		b.WriteString(tag)

	case kind.Sum:
		tag, payload, err := single(v)
		if err != nil {
			return err
		}
		variant := findVariant(ft.Variants, tag)
		if variant == nil {
			return fmt.Errorf("unknown arm %q", tag)
		}
		b.WriteString(tag)
		if variant.Type != nil {
			b.WriteString("(")
			if err := writeLiteral(b, payload, *variant.Type); err != nil {
				return fmt.Errorf("arm %q: %w", tag, err)
			}
			b.WriteString(")")
		}

	default:
		return fmt.Errorf("no literal for %s", ft.Base)
	}
	return nil
}

func writeMap(b *strings.Builder, v any, ft conf.FieldType) error {
	type entry struct {
		key   string
		value any
	}
	var entries []entry
	if conf.PairKeyed(ft) {
		pairs, ok := v.([]any)
		if !ok {
			return fmt.Errorf("expected an array of pairs for %s, got %T", ft.Base, v)
		}
		for i, p := range pairs {
			kv, ok := p.([]any)
			if !ok || len(kv) != 2 {
				return fmt.Errorf("[%d]: expected a [key, value] pair, got %v", i, p)
			}
			var k strings.Builder
			if err := writeLiteral(&k, kv[0], *ft.Key); err != nil {
				return fmt.Errorf("[%d] key: %w", i, err)
			}
			entries = append(entries, entry{k.String(), kv[1]})
		}
	} else {
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("expected an object for %s, got %T", ft.Base, v)
		}
		for text, val := range obj {
			k, err := keyLiteral(text, *ft.Key)
			if err != nil {
				return err
			}
			entries = append(entries, entry{k, val})
		}
		slices.SortFunc(entries, func(x, y entry) int { return strings.Compare(x.key, y.key) })
	}
	if len(entries) == 0 {
		b.WriteString("{}")
		return nil
	}
	b.WriteString("{ ")
	for i, e := range entries {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(e.key + ": ")
		if err := writeLiteral(b, e.value, *ft.Elem); err != nil {
			return fmt.Errorf("[%s]: %w", e.key, err)
		}
	}
	b.WriteString(" }")
	return nil
}

// keyLiteral writes a map key that travels as an object key, as text.
func keyLiteral(text string, key conf.FieldType) (string, error) {
	for key.Base == kind.Ref {
		key = *key.Def
	}
	switch key.Base {
	case kind.String:
		return idl.Quote(text), nil
	case kind.Enum:
		if !slices.Contains(key.Values, text) {
			return "", fmt.Errorf("unknown arm %q as a key", text)
		}
		return text, nil
	case kind.Bool:
		if text != "true" && text != "false" {
			return "", fmt.Errorf("expected true or false as a key, got %q", text)
		}
		return text, nil
	case kind.Float16, kind.BFloat16, kind.Float32, kind.Float64:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return "", fmt.Errorf("float key %q: %w", text, err)
		}
		return idl.FloatLiteral(f), nil
	}
	if _, ok := new(big.Int).SetString(text, 10); !ok {
		return "", fmt.Errorf("expected a decimal key for %s, got %q", key.Base, text)
	}
	return text, nil
}

func single(v any) (string, any, error) {
	obj, ok := v.(map[string]any)
	if !ok || len(obj) != 1 {
		return "", nil, fmt.Errorf("expected a single-key object, got %v", v)
	}
	for tag, payload := range obj {
		return tag, payload, nil
	}
	panic("unreachable: a single-key map yields one entry")
}

func wireSmallInt(v any) (int64, error) {
	switch n := v.(type) {
	case float64:
		if n != math.Trunc(n) {
			return 0, fmt.Errorf("expected an integer, got %v", n)
		}
		return int64(n), nil
	case json.Number:
		return n.Int64()
	case int:
		return int64(n), nil
	}
	return 0, fmt.Errorf("expected an integer, got %T", v)
}

func wireFloat(v any, base string) (float64, error) {
	s, ok := v.(string)
	if !ok {
		return 0, fmt.Errorf("expected IEEE-754 hex for %s, got %T", base, v)
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", base, err)
	}
	want := map[string]int{kind.Float16: 2, kind.BFloat16: 2, kind.Float32: 4, kind.Float64: 8}[base]
	if len(b) != want {
		return 0, fmt.Errorf("expected %d bytes for %s, got %d", want, base, len(b))
	}
	switch base {
	case kind.Float16:
		return half.Float16.ToFloat64(binary.LittleEndian.Uint16(b)), nil
	case kind.BFloat16:
		return half.BFloat16.ToFloat64(binary.LittleEndian.Uint16(b)), nil
	case kind.Float32:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), nil
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(b)), nil
}
