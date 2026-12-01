// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package kind defines the canonical wire type-kind names — the strings that
// appear in a schema field's "type". It is the single source of truth shared by
// the runner (internal/*) and the worker library (lib/go/serify), so the spelling never
// drifts. Names are the long form (uint8, int64, float32, …); there are no short
// aliases (u8, i64, f32).
package kind

import "slices"

// Scalar (non-parametric) type kinds.
const (
	Uint8   = "uint8"
	Uint16  = "uint16"
	Uint32  = "uint32"
	Uint64  = "uint64"
	Uint128 = "uint128"
	Int8    = "int8"
	Int16   = "int16"
	Int32   = "int32"
	Int64   = "int64"
	Int128  = "int128"
	Float32 = "float32"
	Float64 = "float64"
	Bool    = "bool"
	String  = "string"
	Bytes   = "bytes"
	// Int is an integer of any size; Bits a sequence of bits of any length.
	Int  = "int"
	Bits = "bits"
	// Float16 is IEEE-754 binary16; BFloat16 a float32 cut to its top 16 bits.
	Float16  = "float16"
	BFloat16 = "bfloat16"
)

// Composite type kinds. Struct is non-parametric; the others appear as
// parameterized type strings (list<T>, optional<T>, array<T,N>, map<K,V>).
const (
	Struct   = "struct"
	List     = "list"
	Optional = "optional"
	Array    = "array"
	Map      = "map"
	Enum     = "enum"
	// Sum is a native sum type (tagged union): sum<name: T, …>. A value is
	// exactly one variant — its tag plus typed payload (see conf.Variant).
	Sum = "sum"
	// Set holds distinct elements and Bag any, both order free; an OMap is a
	// map whose entry order is part of the value.
	Set  = "set"
	Bag  = "bag"
	OMap = "omap"
	// Ref is a recursive type's use inside its own definition, ref<Name>; the
	// bind message's definitions hold the type itself.
	Ref = "ref"
)

// Scalars lists every scalar kind, in declaration order.
var Scalars = []string{
	Uint8, Uint16, Uint32, Uint64, Uint128,
	Int8, Int16, Int32, Int64, Int128,
	Float32, Float64,
	Bool, String, Bytes,
	Int, Bits, Float16, BFloat16,
}

// AllBases lists every base kind a schema field can have (scalars + struct +
// the composite bases).
var AllBases = slices.Concat(Scalars, []string{Struct, Optional, List, Array, Map, Enum, Sum, Set, Bag, OMap, Ref})

// SplitTopLevel splits s on every comma that is not nested inside <> or [],
// leaving each part untrimmed. A parameterized type's arguments may themselves
// be parameterized — map<string, map<uint8,uint8>>, sum<a: map<K,V>, b> — so
// the split has to track depth rather than scan for a plain comma.
func SplitTopLevel(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i, c := range s {
		switch c {
		case '<', '[':
			depth++
		case '>', ']':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}
