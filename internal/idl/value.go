// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import "math/big"

// ValueKind says which form a value literal has. A value is read without its
// type: what a bare word or a `{ … }` means is decided against the type it is
// checked against, so `paid` can be an arm and `{ k: v }` a record or a map.
type ValueKind int

const (
	// VWord is a bare word: an arm, a record key, `null`, `true`, `false`,
	// `nan` or `inf`.
	VWord ValueKind = iota
	// VInt is an integer: decimal, hex, or `2^64-1`. Text keeps a plain hex
	// literal's digits, leading zeros included, for a bytes value.
	VInt
	// VFloat is a number with a fraction or an exponent.
	VFloat
	// VString is a quoted string, escapes decoded.
	VString
	// VCall is `word(value)`: an arm with a payload, `some(x)`, `ieee(0x…)`.
	VCall
	// VMap is `{ key: value, … }`.
	VMap
	// VList is `[value, …]`.
	VList
)

// Value is a value literal in a case.
type Value struct {
	Pos  Pos
	Kind ValueKind
	// Text is the source spelling of a VWord, VInt or VFloat, `-` included.
	Text    string
	Int     *big.Int
	Str     string
	Arg     *Value
	Entries []*Entry
	Items   []*Value
	// Neg marks a VWord written with a leading `-`, as in `-inf`.
	Neg bool
}

// Entry is one `key: value` of a VMap.
type Entry struct {
	Key, Val *Value
}
