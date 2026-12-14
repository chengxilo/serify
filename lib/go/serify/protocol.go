// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/chengxilo/serify/internal/half"
	"github.com/chengxilo/serify/internal/kind"
)

// halfByteLen is the wire size of a float16 or bfloat16 in bytes.
const halfByteLen = 2

// halfFormat is the layout of a float16 or a bfloat16, which a FieldMap holds
// as the float32 that holds every value of either exactly.
func halfFormat(typ string) half.Format {
	if typ == kind.BFloat16 {
		return half.BFloat16
	}
	return half.Float16
}

// float32ByteLen is the wire size of a float32 in bytes (IEEE 754 single).
const float32ByteLen = 4

// float64ByteLen is the wire size of a float64 in bytes (IEEE 754 double).
const float64ByteLen = 8

// SchemaField describes one field from the bind message, or, without a Name,
// the type under test. Fields carries the nested schema for struct types.
type SchemaField struct {
	Name   string        `json:"name,omitempty"`
	Type   string        `json:"type"`
	Fields []SchemaField `json:"fields,omitempty"` // nested schema for struct / list<struct> / optional<struct> / map<K,struct>
	// Key is the key's own schema, for a map or an omap that travels as a list
	// of [key, value] entries.
	Key      *SchemaField      `json:"key,omitempty"`
	Variants []SchemaVariant   `json:"variants,omitempty"` // for sum<...>
	Tags     map[string]string `json:"tags,omitempty"`
}

// SchemaVariant is one arm of a sum: a tag and its payload schema (Payload is
// nil for a unit variant).
type SchemaVariant struct {
	Name    string       `json:"name"`
	Payload *SchemaField `json:"payload,omitempty"`
}

// unsupportedKinds returns, sorted, every kind in schema this library does not
// implement. A kind is the name a type string starts with; an unknown one's
// parameters are not looked into, since nothing here knows their shape.
func unsupportedKinds(schema SchemaField, defs map[string]SchemaField) []string {
	missing := map[string]bool{}
	var typ func(t string)
	typ = func(t string) {
		base, inner, parameterized := strings.Cut(t, "<")
		if !slices.Contains(kind.AllBases, base) {
			missing[base] = true
			return
		}
		if !parameterized || base == kind.Enum || base == kind.Sum || base == kind.Ref {
			return
		}
		params := kind.SplitTopLevel(strings.TrimSuffix(inner, ">"))
		if base == kind.Array {
			params = params[:1]
		}
		for _, p := range params {
			typ(strings.TrimSpace(p))
		}
	}
	var field func(sf SchemaField)
	field = func(sf SchemaField) {
		typ(sf.Type)
		for _, f := range sf.Fields {
			field(f)
		}
		for _, v := range sf.Variants {
			if v.Payload != nil {
				field(*v.Payload)
			}
		}
		if sf.Key != nil {
			field(*sf.Key)
		}
	}
	field(schema)
	for _, def := range defs {
		field(def)
	}
	kinds := make([]string, 0, len(missing))
	for k := range missing {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return kinds
}

// resolveRefs makes every ref<Name> in root stand for its definition: the
// node's type names the definition's in place of the ref, and the node shares
// the definition's fields and variants. A recursive type's nodes so share
// their own fields, a cyclic graph the decoders walk as deep as the data goes.
// A definition must be a record or a sum.
func resolveRefs(root SchemaField, defs map[string]SchemaField) (SchemaField, error) {
	nodes := make(map[string]*SchemaField, len(defs))
	for name, def := range defs {
		if _, ref := elemRef(def.Type); ref != "" {
			return SchemaField{}, fmt.Errorf("definition %s is %s: a ref can only stand for a record or a sum", name, def.Type)
		}
		nodes[name] = &def
	}
	var resolve func(sf *SchemaField) error
	resolve = func(sf *SchemaField) error {
		replace, ref := elemRef(sf.Type)
		if ref != "" {
			def, ok := nodes[ref]
			if !ok {
				return fmt.Errorf("%s refers to %s, which the definitions do not hold", sf.Name, ref)
			}
			sf.Type = replace(def.Type)
			sf.Fields, sf.Variants = def.Fields, def.Variants
		} else {
			for i := range sf.Fields {
				if err := resolve(&sf.Fields[i]); err != nil {
					return err
				}
			}
		}
		for _, v := range sf.Variants {
			if v.Payload != nil && ref == "" {
				if err := resolve(v.Payload); err != nil {
					return err
				}
			}
		}
		if sf.Key != nil {
			return resolve(sf.Key)
		}
		return nil
	}
	for _, def := range nodes {
		if err := resolve(def); err != nil {
			return SchemaField{}, err
		}
	}
	if err := resolve(&root); err != nil {
		return SchemaField{}, err
	}
	return root, nil
}

// elemRef finds the ref<Name> a type string's elements come to, through
// list, set, bag, option and array elements and map values, and returns its
// Name and a function that puts a type in its place. A sum's and an enum's
// parameters are not elements, and a map's key has a schema node of its own.
func elemRef(typ string) (func(string) string, string) {
	base, inner, ok := strings.Cut(typ, "<")
	if !ok || base == kind.Enum || base == kind.Sum {
		return nil, ""
	}
	inner = strings.TrimSuffix(inner, ">")
	if base == kind.Ref {
		return func(t string) string { return t }, inner
	}
	params := kind.SplitTopLevel(inner)
	at := 0 // which parameter is the element
	if base == kind.Map || base == kind.OMap {
		at = 1
	}
	replace, name := elemRef(strings.TrimSpace(params[at]))
	if name == "" {
		return nil, ""
	}
	return func(t string) string {
		ps := slices.Clone(params)
		ps[at] = replace(t)
		return base + "<" + strings.Join(ps, ",") + ">"
	}, name
}

func findSchemaVariant(vs []SchemaVariant, tag string) *SchemaVariant {
	for i := range vs {
		if vs[i].Name == tag {
			return &vs[i]
		}
	}
	return nil
}

// Tags of an option on the wire, where it travels as the sum none | some(T).
const (
	tagNone = "none"
	tagSome = "some"
)

// decodeValue converts the "data" of a request, a value of the type under test,
// into what a worker's functions take: a *FieldMap for a record, a *Variant for
// a sum, the arm's name for an enum.
func decodeValue(root SchemaField, r json.RawMessage) (any, error) {
	if root.Type == kind.Struct {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(r, &obj); err != nil {
			return nil, err
		}
		return DecodeFieldMap(obj, root.Fields)
	}
	tmp := NewFieldMap()
	if err := decodeField(tmp, root, r); err != nil {
		return nil, err
	}
	return tmp.fields[root.Name], nil
}

// encodeValue is the inverse of decodeValue.
func encodeValue(root SchemaField, v any) (any, error) {
	if root.Type == kind.Struct {
		fm, ok := v.(*FieldMap)
		if !ok {
			return nil, fmt.Errorf("expected *FieldMap for a record, got %T", v)
		}
		return EncodeFieldMap(fm, root.Fields)
	}
	return encodeField(root, v)
}

// singleTag reads the one-key object a sum, an option or an enum travels as.
func singleTag(r json.RawMessage) (string, json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(r, &obj); err != nil {
		return "", nil, err
	}
	if len(obj) != 1 {
		return "", nil, fmt.Errorf("expected exactly one tag, got %d", len(obj))
	}
	for tag, payload := range obj {
		return tag, payload, nil
	}
	panic("unreachable: a one-key map yields one entry")
}

// decodeEnum reads {arm: null}, checking the arm is one of enum<a,b,c>.
func decodeEnum(typ string, r json.RawMessage) (string, error) {
	arm, payload, err := singleTag(r)
	if err != nil {
		return "", err
	}
	if string(payload) != "null" {
		return "", fmt.Errorf("enum arm %q carries %s, not null", arm, payload)
	}
	if !slices.Contains(EnumVariants(typ), arm) {
		return "", fmt.Errorf("%q is not an arm of %s", arm, typ)
	}
	return arm, nil
}

// DecodeFieldMap converts the "data" object from the protocol into a FieldMap.
// A key the schema does not name is an error.
func DecodeFieldMap(raw map[string]json.RawMessage, schema []SchemaField) (*FieldMap, error) {
	for k := range raw {
		if !slices.ContainsFunc(schema, func(sf SchemaField) bool { return sf.Name == k }) {
			return nil, fmt.Errorf("field %s is not in the schema", k)
		}
	}
	fm := NewFieldMap()
	for _, sf := range schema {
		r, ok := raw[sf.Name]
		if !ok {
			return nil, fmt.Errorf("field %q is missing from the data", sf.Name)
		}
		if err := decodeField(fm, sf, r); err != nil {
			return nil, fmt.Errorf("field %s: %w", sf.Name, err)
		}
	}
	return fm, nil
}

func decodeField(fm *FieldMap, sf SchemaField, r json.RawMessage) error {
	typ := sf.Type
	switch {
	case strings.HasPrefix(typ, "list<"):
		return decodeList(fm, sf, typ[5:len(typ)-1], r)
	case strings.HasPrefix(typ, "set<"), strings.HasPrefix(typ, "bag<"):
		// Held as the list it travels as; the order is the runner's to ignore.
		return decodeList(fm, sf, typ[4:len(typ)-1], r)
	case sf.Key != nil:
		return decodeEntries(fm, sf, r)
	case strings.HasPrefix(typ, "optional<"):
		return decodeOptional(fm, sf, typ[9:len(typ)-1], r)
	case strings.HasPrefix(typ, "array<"):
		return decodeArray(fm, sf, r)
	case strings.HasPrefix(typ, "map<"):
		return decodeMap(fm, sf, r)
	case strings.HasPrefix(typ, "enum<"):
		// The type carries the arms (enum<a,b,c>), so a worker derives its
		// ordinal with EnumVariants.
		v, err := decodeEnum(typ, r)
		if err != nil {
			return err
		}
		fm.fields[sf.Name] = v
		return nil
	case strings.HasPrefix(typ, "sum<"):
		return decodeSum(fm, sf, r)
	default:
		v, err := decodeScalar(typ, sf.Fields, r)
		if err != nil {
			return err
		}
		fm.fields[sf.Name] = v
		return nil
	}
}

// decodeSum decodes a sum wire value {tag: payload} (payload null for a
// unit variant) into a *Variant, decoding the payload per the variant's schema.
func decodeSum(fm *FieldMap, sf SchemaField, r json.RawMessage) error {
	tag, payload, err := singleTag(r)
	if err != nil {
		return fmt.Errorf("sum: %w", err)
	}
	sv := findSchemaVariant(sf.Variants, tag)
	if sv == nil {
		return fmt.Errorf("unknown variant %q", tag)
	}
	if sv.Payload == nil {
		if string(payload) != "null" {
			return fmt.Errorf("variant %q carries nothing, got %s", tag, payload)
		}
		fm.fields[sf.Name] = &Variant{Tag: tag}
		return nil
	}
	tmp := NewFieldMap()
	if err := decodeField(tmp, *sv.Payload, payload); err != nil {
		return fmt.Errorf("variant %q: %w", tag, err)
	}
	fm.fields[sf.Name] = &Variant{Tag: tag, Value: tmp.fields[sv.Payload.Name]}
	return nil
}

// decodeScalar decodes a single non-container value (scalars + nested struct)
// into the concrete Go type the FieldMap stores for it. It is the one place wire
// types map to Go types: field, list, optional and map all route through here.
func decodeScalar(typ string, fields []SchemaField, r json.RawMessage) (any, error) {
	switch typ {
	case kind.Uint8:
		return jsonValue[uint8](r)
	case kind.Uint16:
		return jsonValue[uint16](r)
	case kind.Uint32:
		return jsonValue[uint32](r)
	case kind.Int8:
		return jsonValue[int8](r)
	case kind.Int16:
		return jsonValue[int16](r)
	case kind.Int32:
		return jsonValue[int32](r)
	case kind.Uint64:
		return uintFromString(r)
	case kind.Int64:
		return intFromString(r)
	case kind.Uint128:
		return bigFromString(r, false)
	case kind.Int128:
		return bigFromString(r, true)
	case kind.Int:
		return anyIntFromString(r)
	case kind.Bits:
		return bitsFromString(r)
	case kind.Float16, kind.BFloat16:
		b, err := hexBytes(r, halfByteLen)
		if err != nil {
			return nil, err
		}
		return float32(halfFormat(typ).ToFloat64(binary.LittleEndian.Uint16(b))), nil
	case kind.Float32:
		b, err := hexBytes(r, float32ByteLen)
		if err != nil {
			return nil, err
		}
		return math.Float32frombits(binary.LittleEndian.Uint32(b)), nil
	case kind.Float64:
		b, err := hexBytes(r, float64ByteLen)
		if err != nil {
			return nil, err
		}
		return math.Float64frombits(binary.LittleEndian.Uint64(b)), nil
	case kind.Bool:
		return jsonValue[bool](r)
	case kind.String:
		return jsonValue[string](r)
	case kind.Bytes:
		var s string
		if err := json.Unmarshal(r, &s); err != nil {
			return nil, err
		}
		return hex.DecodeString(s)
	case kind.Struct:
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(r, &obj); err != nil {
			return nil, err
		}
		return DecodeFieldMap(obj, fields)
	default:
		return nil, fmt.Errorf("unknown type %q", typ)
	}
}

// decodeList decodes every element through decodeScalar, so a list supports
// exactly the element types a bare field does. The switch below only names the
// Go slice each element type collects into; it holds no decoding logic.
func decodeList(fm *FieldMap, sf SchemaField, elemType string, r json.RawMessage) error {
	var arr []json.RawMessage
	if err := json.Unmarshal(r, &arr); err != nil {
		return err
	}
	var (
		out any
		err error
	)
	switch elemType {
	case kind.Uint8:
		out, err = collectList[uint8](sf, elemType, arr)
	case kind.Uint16:
		out, err = collectList[uint16](sf, elemType, arr)
	case kind.Uint32:
		out, err = collectList[uint32](sf, elemType, arr)
	case kind.Uint64:
		out, err = collectList[uint64](sf, elemType, arr)
	case kind.Int8:
		out, err = collectList[int8](sf, elemType, arr)
	case kind.Int16:
		out, err = collectList[int16](sf, elemType, arr)
	case kind.Int32:
		out, err = collectList[int32](sf, elemType, arr)
	case kind.Int64:
		out, err = collectList[int64](sf, elemType, arr)
	case kind.Uint128, kind.Int128, kind.Int:
		out, err = collectList[*big.Int](sf, elemType, arr)
	case kind.Bits:
		out, err = collectList[[]bool](sf, elemType, arr)
	case kind.Float32, kind.Float16, kind.BFloat16:
		out, err = collectList[float32](sf, elemType, arr)
	case kind.Float64:
		out, err = collectList[float64](sf, elemType, arr)
	case kind.Bool:
		out, err = collectList[bool](sf, elemType, arr)
	case kind.String:
		out, err = collectList[string](sf, elemType, arr)
	case kind.Bytes:
		out, err = collectList[[]byte](sf, elemType, arr)
	case kind.Struct:
		out, err = collectList[*FieldMap](sf, elemType, arr)
	default:
		return fmt.Errorf("unsupported list element type %q", elemType)
	}
	if err != nil {
		return err
	}
	fm.fields[sf.Name] = out
	return nil
}

func decodeOptional(fm *FieldMap, sf SchemaField, elemType string, tagged json.RawMessage) error {
	tag, r, err := singleTag(tagged)
	if err != nil {
		return fmt.Errorf("option: %w", err)
	}
	switch tag {
	case tagNone:
		if string(r) != "null" {
			return fmt.Errorf("option none carries %s, not null", r)
		}
		switch elemType {
		case kind.String:
			fm.SetOptionalString(sf.Name, nil)
		case kind.Struct:
			fm.SetOptionalStruct(sf.Name, nil)
		default:
			fm.fields[sf.Name] = nil
		}
		return nil
	case tagSome:
	default:
		return fmt.Errorf("an option is none or some, not %q", tag)
	}
	if strings.HasPrefix(elemType, "optional<") {
		inner := NewFieldMap()
		if err := decodeField(inner, SchemaField{Name: sf.Name, Type: elemType, Fields: sf.Fields}, r); err != nil {
			return err
		}
		fm.fields[sf.Name] = Some{Value: inner.fields[sf.Name]}
		return nil
	}
	switch elemType {
	case kind.String:
		s, err := jsonValue[string](r)
		if err != nil {
			return err
		}
		fm.SetOptionalString(sf.Name, &s)
	default:
		// struct and scalar optionals share the same decode path; structs are
		// stored as *FieldMap, scalars as their concrete type.
		v, err := decodeScalar(elemType, sf.Fields, r)
		if err != nil {
			return err
		}
		fm.fields[sf.Name] = v
	}
	return nil
}

// arrayElemType extracts the element type from an array type string.
// e.g. "array<uint32,4>" -> "uint32", "array<struct,2>" -> "struct".
func arrayElemType(typ string) string {
	inner := typ[6 : len(typ)-1] // strip "array<" and ">"
	if comma := strings.LastIndex(inner, ","); comma >= 0 {
		return strings.TrimSpace(inner[:comma])
	}
	return strings.TrimSpace(inner)
}

// decodeArray decodes an array<T,N>. An array is a list whose length the schema
// fixes, so it shares decodeList's storage and element decoding; the only thing
// this adds is the length check.
func decodeArray(fm *FieldMap, sf SchemaField, r json.RawMessage) error {
	elemType := arrayElemType(sf.Type)
	if err := decodeList(fm, sf, elemType, r); err != nil {
		return err
	}
	want, ok := arrayLen(sf.Type)
	if !ok {
		return fmt.Errorf("array type %q has no length", sf.Type)
	}
	if got := reflect.ValueOf(fm.fields[sf.Name]).Len(); got != want {
		return fmt.Errorf("array %s: expected %d elements, got %d", sf.Name, want, got)
	}
	return nil
}

// arrayLen returns N from "array<T,N>".
func arrayLen(typ string) (int, bool) {
	inner := typ[6 : len(typ)-1]
	comma := strings.LastIndex(inner, ",")
	if comma < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(inner[comma+1:]))
	if err != nil {
		return 0, false
	}
	return n, true
}

// decodeEntries decodes a map or an omap that travels as [key, value] entries
// into an []Entry, in their order: an omap's order is part of its value, and a
// map with keys no JSON object can carry has no Go map to hold them.
func decodeEntries(fm *FieldMap, sf SchemaField, r json.RawMessage) error {
	var pairs [][2]json.RawMessage
	if err := json.Unmarshal(r, &pairs); err != nil {
		return fmt.Errorf("%s: expected a list of [key, value] entries: %w", sf.Type, err)
	}
	keySf := *sf.Key
	keySf.Name = "k"
	valType := mapValueType(sf.Type)
	out := make([]Entry, len(pairs))
	for i, p := range pairs {
		tmp := NewFieldMap()
		if err := decodeField(tmp, keySf, p[0]); err != nil {
			return fmt.Errorf("[%d] key: %w", i, err)
		}
		v, err := decodeScalar(valType, sf.Fields, p[1])
		if err != nil {
			return fmt.Errorf("[%d] value: %w", i, err)
		}
		out[i] = Entry{Key: tmp.fields["k"], Value: v}
	}
	fm.fields[sf.Name] = out
	return nil
}

// encodeEntries is the inverse of decodeEntries.
func encodeEntries(sf SchemaField, v any) (any, error) {
	entries, ok := v.([]Entry)
	if !ok {
		return nil, fmt.Errorf("expected []serify.Entry for %s, got %T", sf.Type, v)
	}
	keySf := *sf.Key
	valType := mapValueType(sf.Type)
	out := make([]any, len(entries))
	for i, e := range entries {
		k, err := encodeField(keySf, e.Key)
		if err != nil {
			return nil, fmt.Errorf("[%d] key: %w", i, err)
		}
		val, err := encodeScalar(valType, sf.Fields, e.Value)
		if err != nil {
			return nil, fmt.Errorf("[%d] value: %w", i, err)
		}
		out[i] = []any{k, val}
	}
	return out, nil
}

// mapValueType extracts the value type from a map type string.
// e.g. "map<string,uint32>" -> "uint32", "map<string,struct>" -> "struct".
func mapValueType(typ string) string {
	_, rest, _ := strings.Cut(typ, "<") // "map<" or "omap<"
	inner := rest[:len(rest)-1]
	kv := kind.SplitTopLevel(inner)
	if len(kv) != 2 {
		return ""
	}
	return strings.TrimSpace(kv[1])
}

func decodeMap(fm *FieldMap, sf SchemaField, r json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(r, &obj); err != nil {
		return err
	}
	valType := mapValueType(sf.Type)
	out := make(map[string]any, len(obj))
	for k, raw := range obj {
		v, err := decodeScalar(valType, sf.Fields, raw)
		if err != nil {
			return fmt.Errorf("map[%q]: %w", k, err)
		}
		out[k] = v
	}
	fm.SetMap(sf.Name, out)
	return nil
}

// EncodeFieldMap converts a FieldMap back to the protocol JSON representation.
func EncodeFieldMap(fm *FieldMap, schema []SchemaField) (map[string]any, error) {
	out := make(map[string]any, len(schema))
	for _, sf := range schema {
		v, ok := fm.fields[sf.Name]
		if !ok {
			return nil, fmt.Errorf("field %q is not set", sf.Name)
		}
		enc, err := encodeField(sf, v)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", sf.Name, err)
		}
		out[sf.Name] = enc
	}
	return out, nil
}

func encodeField(sf SchemaField, v any) (any, error) {
	typ := sf.Type
	switch {
	case strings.HasPrefix(typ, "list<"):
		return encodeList(sf, typ[5:len(typ)-1], v)
	case strings.HasPrefix(typ, "set<"), strings.HasPrefix(typ, "bag<"):
		return encodeList(sf, typ[4:len(typ)-1], v)
	case sf.Key != nil:
		return encodeEntries(sf, v)
	case strings.HasPrefix(typ, "optional<"):
		return encodeOptional(sf, typ[9:len(typ)-1], v)
	case strings.HasPrefix(typ, "enum<"):
		sv, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected a string enum variant, got %T", v)
		}
		return map[string]any{sv: nil}, nil
	case strings.HasPrefix(typ, "sum<"):
		return encodeSum(sf, v)
	case strings.HasPrefix(typ, "array<"):
		// An array encodes exactly like the list it is.
		return encodeList(sf, arrayElemType(typ), v)
	case strings.HasPrefix(typ, "map<"):
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected map[string]any for map, got %T", v)
		}
		valType := mapValueType(typ)
		out := make(map[string]any, len(m))
		for k, mv := range m {
			enc, err := encodeScalar(valType, sf.Fields, mv)
			if err != nil {
				return nil, fmt.Errorf("map[%q]: %w", k, err)
			}
			out[k] = enc
		}
		return out, nil
	default:
		return encodeScalar(typ, sf.Fields, v)
	}
}

// encodeSum is the inverse of decodeSum: a *Variant becomes {tag: payload}.
func encodeSum(sf SchemaField, v any) (any, error) {
	variant, ok := v.(*Variant)
	if !ok {
		return nil, fmt.Errorf("expected *Variant for sum, got %T", v)
	}
	sv := findSchemaVariant(sf.Variants, variant.Tag)
	if sv == nil {
		return nil, fmt.Errorf("unknown variant %q", variant.Tag)
	}
	if sv.Payload == nil {
		return map[string]any{variant.Tag: nil}, nil
	}
	tmp := NewFieldMap()
	tmp.fields[sv.Payload.Name] = variant.Value
	enc, err := EncodeFieldMap(tmp, []SchemaField{*sv.Payload})
	if err != nil {
		return nil, fmt.Errorf("variant %q: %w", variant.Tag, err)
	}
	return map[string]any{variant.Tag: enc[sv.Payload.Name]}, nil
}

// encodeScalar is the inverse of decodeScalar: it turns a stored Go value back
// into its wire JSON representation.
func encodeScalar(typ string, fields []SchemaField, v any) (any, error) {
	switch typ {
	case kind.Uint8,
		kind.Uint16,
		kind.Uint32,
		kind.Int8,
		kind.Int16,
		kind.Int32,
		kind.Bool,
		kind.String:
		return v, nil
	case kind.Uint128, kind.Int128, kind.Int:
		return bigToString(v)
	case kind.Bits:
		b, ok := v.([]bool)
		if !ok {
			return nil, fmt.Errorf("expected []bool for bits, got %T", v)
		}
		return bitsToString(b), nil
	case kind.Uint64:
		n, ok := v.(uint64)
		if !ok {
			return nil, fmt.Errorf("expected uint64, got %T", v)
		}
		return strconv.FormatUint(n, 10), nil
	case kind.Int64:
		n, ok := v.(int64)
		if !ok {
			return nil, fmt.Errorf("expected int64, got %T", v)
		}
		return strconv.FormatInt(n, 10), nil
	case kind.Float16, kind.BFloat16:
		f, ok := v.(float32)
		if !ok {
			return nil, fmt.Errorf("expected float32 for %s, got %T", typ, v)
		}
		return floatHex(uint64(halfFormat(typ).FromFloat64(float64(f))), halfByteLen), nil
	case kind.Float32:
		f, ok := v.(float32)
		if !ok {
			return nil, fmt.Errorf("expected float32, got %T", v)
		}
		return floatHex(uint64(math.Float32bits(f)), float32ByteLen), nil
	case kind.Float64:
		f, ok := v.(float64)
		if !ok {
			return nil, fmt.Errorf("expected float64, got %T", v)
		}
		return floatHex(math.Float64bits(f), float64ByteLen), nil
	case kind.Bytes:
		b, ok := v.([]byte)
		if !ok {
			return nil, fmt.Errorf("expected []byte, got %T", v)
		}
		return hex.EncodeToString(b), nil
	case kind.Struct:
		nested, ok := v.(*FieldMap)
		if !ok {
			return nil, fmt.Errorf("expected *FieldMap for struct, got %T", v)
		}
		return EncodeFieldMap(nested, fields)
	default:
		return nil, fmt.Errorf("unknown type %q", typ)
	}
}

// encodeList is the inverse of decodeList and mirrors its shape: every element
// goes back out through encodeScalar, and the switch only names the Go slice the
// value is expected to be stored as.
func encodeList(sf SchemaField, elemType string, v any) (any, error) {
	switch elemType {
	case kind.Uint8:
		return encodeEachList[uint8](sf, elemType, v)
	case kind.Uint16:
		return encodeEachList[uint16](sf, elemType, v)
	case kind.Uint32:
		return encodeEachList[uint32](sf, elemType, v)
	case kind.Uint64:
		return encodeEachList[uint64](sf, elemType, v)
	case kind.Int8:
		return encodeEachList[int8](sf, elemType, v)
	case kind.Int16:
		return encodeEachList[int16](sf, elemType, v)
	case kind.Int32:
		return encodeEachList[int32](sf, elemType, v)
	case kind.Int64:
		return encodeEachList[int64](sf, elemType, v)
	case kind.Uint128, kind.Int128, kind.Int:
		return encodeEachList[*big.Int](sf, elemType, v)
	case kind.Bits:
		return encodeEachList[[]bool](sf, elemType, v)
	case kind.Float32, kind.Float16, kind.BFloat16:
		return encodeEachList[float32](sf, elemType, v)
	case kind.Float64:
		return encodeEachList[float64](sf, elemType, v)
	case kind.Bool:
		return encodeEachList[bool](sf, elemType, v)
	case kind.String:
		return encodeEachList[string](sf, elemType, v)
	case kind.Bytes:
		return encodeEachList[[]byte](sf, elemType, v)
	case kind.Struct:
		return encodeEachList[*FieldMap](sf, elemType, v)
	default:
		return nil, fmt.Errorf("unsupported list element type %q", elemType)
	}
}

func encodeOptional(sf SchemaField, elemType string, v any) (any, error) {
	none := map[string]any{tagNone: nil}
	if v == nil {
		return none, nil
	}
	if strings.HasPrefix(elemType, "optional<") {
		some, ok := v.(Some)
		if !ok {
			return nil, fmt.Errorf("expected serify.Some for a nested option, got %T", v)
		}
		enc, err := encodeField(SchemaField{Name: sf.Name, Type: elemType, Fields: sf.Fields}, some.Value)
		if err != nil {
			return nil, err
		}
		return map[string]any{tagSome: enc}, nil
	}
	switch elemType {
	case kind.String:
		switch x := v.(type) {
		case string:
			return map[string]any{tagSome: x}, nil
		case *string:
			if x == nil {
				return none, nil
			}
			return map[string]any{tagSome: *x}, nil
		}
		return nil, fmt.Errorf("optional<string>: unexpected type %T", v)
	default:
		// struct and scalar optionals both round-trip through encodeScalar.
		enc, err := encodeScalar(elemType, sf.Fields, v)
		if err != nil {
			return nil, err
		}
		return map[string]any{tagSome: enc}, nil
	}
}

// jsonValue unmarshals a JSON value directly into T. Unmarshaling into an
// integer type rejects a fraction and an out-of-range value.
func jsonValue[T any](r json.RawMessage) (T, error) {
	var v T
	err := json.Unmarshal(r, &v)
	return v, err
}

// uintFromString decodes a u64/u128 value sent as a decimal string.
func uintFromString(r json.RawMessage) (uint64, error) {
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		return 0, err
	}
	return strconv.ParseUint(s, 10, 64)
}

// intFromString decodes an i64 value sent as a decimal string.
func intFromString(r json.RawMessage) (int64, error) {
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		return 0, err
	}
	return strconv.ParseInt(s, 10, 64)
}

// Bounds for the 128-bit kinds. Go has no native 128-bit integer, so u128/i128
// arrive as decimal strings and are carried as *big.Int: parsing them into
// uint64/int64 silently truncates every value above 2^64.
const (
	// int128Bits is the width of the 128-bit kinds; int128SignBits is the width of
	// their magnitude, i.e. one bit less for the sign.
	int128Bits     = 128
	int128SignBits = 127
	// decimalBase: u128/i128 travel as base-10 strings.
	decimalBase = 10
)

var (
	maxU128 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), int128Bits), big.NewInt(1))
	maxI128 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), int128SignBits), big.NewInt(1))
	minI128 = new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), int128SignBits))
)

// bigFromString decodes a u128/i128 value sent as a decimal string, rejecting
// anything outside the range of the declared kind rather than wrapping it.
func bigFromString(r json.RawMessage, signed bool) (*big.Int, error) {
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		return nil, err
	}
	n, ok := new(big.Int).SetString(s, decimalBase)
	if !ok {
		return nil, fmt.Errorf("invalid 128-bit integer %q", s)
	}
	if signed {
		if n.Cmp(minI128) < 0 || n.Cmp(maxI128) > 0 {
			return nil, fmt.Errorf("int128 out of range: %s", s)
		}
		return n, nil
	}
	if n.Sign() < 0 || n.Cmp(maxU128) > 0 {
		return nil, fmt.Errorf("uint128 out of range: %s", s)
	}
	return n, nil
}

// anyIntFromString decodes an int, a decimal string of any size, into a *big.Int.
func anyIntFromString(r json.RawMessage) (*big.Int, error) {
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		return nil, err
	}
	n, ok := new(big.Int).SetString(s, decimalBase)
	if !ok {
		return nil, fmt.Errorf("invalid integer %q", s)
	}
	return n, nil
}

// bitsFromString decodes bits, a string of 0 and 1, into a []bool: the form a
// list<bool> takes too, so a model holds either as a []bool field.
func bitsFromString(r json.RawMessage) ([]bool, error) {
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		return nil, err
	}
	out := make([]bool, len(s))
	for i, c := range s {
		switch c {
		case '0':
		case '1':
			out[i] = true
		default:
			return nil, fmt.Errorf("bits are a string of 0 and 1, got %q", s)
		}
	}
	return out, nil
}

func bitsToString(b []bool) string {
	out := make([]byte, len(b))
	for i, bit := range b {
		out[i] = '0'
		if bit {
			out[i] = '1'
		}
	}
	return string(out)
}

// bigToString renders a *big.Int back onto the wire as a decimal string.
func bigToString(v any) (string, error) {
	n, ok := v.(*big.Int)
	if !ok {
		return "", fmt.Errorf("expected *big.Int for a 128-bit or int field, got %T", v)
	}
	if n == nil {
		return "", errors.New("a 128-bit or int field holds a nil *big.Int")
	}
	return n.String(), nil
}

// hexBytes decodes a hex string of exactly n bytes (floats are sent as LE hex).
func hexBytes(r json.RawMessage, n int) ([]byte, error) {
	var s string
	if err := json.Unmarshal(r, &s); err != nil {
		return nil, err
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) != n {
		return nil, fmt.Errorf("expected %d hex bytes, got %d", n, len(b))
	}
	return b, nil
}

// floatHex renders float bits as an n-byte little-endian hex string.
func floatHex(bits uint64, n int) string {
	b := make([]byte, float64ByteLen)
	binary.LittleEndian.PutUint64(b, bits)
	return hex.EncodeToString(b[:n])
}

// collectList decodes every element of arr through decodeScalar and gathers the
// results into []T, the slice type a FieldMap stores for that element type.
func collectList[T any](sf SchemaField, elemType string, arr []json.RawMessage) ([]T, error) {
	out := make([]T, len(arr))
	for i, item := range arr {
		v, err := decodeScalar(elemType, sf.Fields, item)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		t, ok := v.(T)
		if !ok {
			return nil, fmt.Errorf("[%d]: expected %T, got %T", i, *new(T), v)
		}
		out[i] = t
	}
	return out, nil
}

// encodeEachList is the inverse of collectList: it asserts the stored value is
// []T and sends every element back out through encodeScalar.
func encodeEachList[T any](sf SchemaField, elemType string, v any) ([]any, error) {
	arr, ok := v.([]T)
	if !ok {
		return nil, fmt.Errorf("expected []%T, got %T", *new(T), v)
	}
	out := make([]any, len(arr))
	for i, x := range arr {
		enc, err := encodeScalar(elemType, sf.Fields, x)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		out[i] = enc
	}
	return out, nil
}

// EnumVariants returns the variants of an enum type string ("enum<a,b,c>"), in
// declaration order, so a worker can map a variant name onto an ordinal for its
// byte layout. It returns nil for any other type.
func EnumVariants(typ string) []string {
	if !strings.HasPrefix(typ, "enum<") || !strings.HasSuffix(typ, ">") {
		return nil
	}
	inner := typ[len("enum<") : len(typ)-1]
	if inner == "" {
		return nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}
