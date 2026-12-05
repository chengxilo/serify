// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"

	bitfield "github.com/OffchainLabs/go-bitfield"

	"github.com/chengxilo/serify/lib/go/serify"
)

var (
	bitlistType    = reflect.TypeFor[bitfield.Bitlist]()
	bitvector4Type = reflect.TypeFor[bitfield.Bitvector4]()
	bytesType      = reflect.TypeFor[[]byte]()
)

// untaggedRenames are the fields Prysm's protos name apart from the consensus
// specs without a spec-name tag to say so. SSZ is positional, so Prysm's own
// codec never needs the spec's names.
var untaggedRenames = map[string]string{
	"AttestationData.committee_index": "index",
	"ProposerSlashing.header_1":       "signed_header_1",
	"ProposerSlashing.header_2":       "signed_header_2",
	"SignedBeaconBlock.block":         "message",
	"SignedBeaconBlockHeader.header":  "message",
	"SignedVoluntaryExit.exit":        "message",
}

// fieldKey is the field's key in serify's FieldMap: its name in the consensus
// specs.
func fieldKey(container reflect.Type, f reflect.StructField) string {
	name := specName(f)
	if renamed, ok := untaggedRenames[container.Name()+"."+name]; ok {
		return renamed
	}
	return name
}

// specName is a proto field's own name, or its spec-name tag where Prysm
// renamed it (public_key, pubkey); a field of the plain Go structs Prysm writes
// for the states, its name in snake case.
func specName(f reflect.StructField) string {
	if name := f.Tag.Get("spec-name"); name != "" {
		return name
	}
	for part := range strings.SplitSeq(f.Tag.Get("protobuf"), ",") {
		if name, ok := strings.CutPrefix(part, "name="); ok {
			return name
		}
	}
	return snake(f.Name)
}

func snake(name string) string {
	var b strings.Builder
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// sszFields are a proto struct's SSZ fields, its exported ones: the rest are
// protobuf's bookkeeping.
func sszFields(t reflect.Type) []reflect.StructField {
	var fields []reflect.StructField
	for f := range t.Fields() {
		if f.IsExported() {
			fields = append(fields, f)
		}
	}
	return fields
}

// toFieldMap is serify's FieldMap of a Prysm container. Byte fields go over as
// the container's own slices: a copy would hide from --audit a decoder that
// hands back views into its input.
func toFieldMap(c any) *serify.FieldMap {
	v := reflect.ValueOf(c).Elem()
	fm := serify.NewFieldMap()
	for _, f := range sszFields(v.Type()) {
		writeField(fm, fieldKey(v.Type(), f), v.FieldByIndex(f.Index))
	}
	return fm
}

func writeField(fm *serify.FieldMap, key string, v reflect.Value) {
	switch t := v.Type(); {
	case t == bitlistType:
		bits := v.Interface().(bitfield.Bitlist)
		fm.SetListBool(key, readBits(bits.Len(), bits.BitAt))
	case t == bitvector4Type:
		bits := v.Interface().(bitfield.Bitvector4)
		fm.SetListBool(key, readBits(bits.Len(), bits.BitAt))
	case t == bytesType:
		fm.SetBytes(key, v.Bytes())
	case t.Kind() == reflect.Uint64:
		fm.SetU64(key, v.Uint())
	case t.Kind() == reflect.Bool:
		fm.SetBool(key, v.Bool())
	case t.Kind() == reflect.Pointer:
		fm.SetStruct(key, toFieldMap(v.Interface()))
	case t.Kind() == reflect.Slice && t.Elem() == bytesType:
		fm.SetListBytes(key, v.Interface().([][]byte))
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint64:
		list := make([]uint64, v.Len())
		for i := range list {
			list[i] = v.Index(i).Uint()
		}
		fm.SetListU64(key, list)
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Pointer:
		list := make([]*serify.FieldMap, v.Len())
		for i := range list {
			list[i] = toFieldMap(v.Index(i).Interface())
		}
		fm.SetListStruct(key, list)
	default:
		panic(fmt.Sprintf("%s: no FieldMap mapping for %v", key, t))
	}
}

func readBits(n uint64, at func(uint64) bool) []bool {
	bits := make([]bool, n)
	for i := range bits {
		bits[i] = at(uint64(i))
	}
	return bits
}

// fromFieldMap fills the Prysm container c from serify's FieldMap of it.
func fromFieldMap(c any, fm *serify.FieldMap) error {
	v := reflect.ValueOf(c).Elem()
	for _, f := range sszFields(v.Type()) {
		key := fieldKey(v.Type(), f)
		if err := readField(fm, key, v.FieldByIndex(f.Index)); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	return nil
}

func readField(fm *serify.FieldMap, key string, dst reflect.Value) error {
	switch t := dst.Type(); {
	case t == bitlistType:
		bits, err := fm.GetListBool(key)
		if err != nil {
			return err
		}
		list := bitfield.NewBitlist(uint64(len(bits)))
		writeBits(bits, list.SetBitAt)
		dst.Set(reflect.ValueOf(list))
	case t == bitvector4Type:
		bits, err := fm.GetListBool(key)
		if err != nil {
			return err
		}
		vec := bitfield.NewBitvector4()
		if uint64(len(bits)) != vec.Len() {
			return fmt.Errorf("a Bitvector[%d] holds that many bits, got %d", vec.Len(), len(bits))
		}
		writeBits(bits, vec.SetBitAt)
		dst.Set(reflect.ValueOf(vec))
	case t == bytesType:
		b, err := fm.GetBytes(key)
		if err != nil {
			return err
		}
		dst.SetBytes(b)
	case t.Kind() == reflect.Uint64:
		n, err := fm.GetU64(key)
		if err != nil {
			return err
		}
		dst.SetUint(n)
	case t.Kind() == reflect.Bool:
		b, err := fm.GetBool(key)
		if err != nil {
			return err
		}
		dst.SetBool(b)
	case t.Kind() == reflect.Pointer:
		sub, err := fm.GetStruct(key)
		if err != nil {
			return err
		}
		ptr := reflect.New(t.Elem())
		if err := fromFieldMap(ptr.Interface(), sub); err != nil {
			return err
		}
		dst.Set(ptr)
	case t.Kind() == reflect.Slice && t.Elem() == bytesType:
		list, err := fm.GetListBytes(key)
		if err != nil {
			return err
		}
		dst.Set(reflect.ValueOf(list))
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint64:
		list, err := fm.GetListU64(key)
		if err != nil {
			return err
		}
		out := reflect.MakeSlice(t, len(list), len(list))
		for i, n := range list {
			out.Index(i).SetUint(n)
		}
		dst.Set(out)
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Pointer:
		list, err := fm.GetListStruct(key)
		if err != nil {
			return err
		}
		out := reflect.MakeSlice(t, len(list), len(list))
		for i, sub := range list {
			ptr := reflect.New(t.Elem().Elem())
			if err := fromFieldMap(ptr.Interface(), sub); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
			out.Index(i).Set(ptr)
		}
		dst.Set(out)
	default:
		return fmt.Errorf("no FieldMap mapping for %v", t)
	}
	return nil
}

func writeBits(bits []bool, set func(uint64, bool)) {
	for i, bit := range bits {
		set(uint64(i), bit)
	}
}
