// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package idl reads the serify language: the .serify files in which a suite
// declares its configuration, its types, the cases that test them and the gaps
// its workers declare. docs/spec/idl.md defines the whole language. This
// package implements the part the current wire protocol can carry and rejects
// every other construct by name, so a suite never silently means less than it
// says.
package idl

import (
	"fmt"
	"math/big"
	"regexp"
)

// Pos is a position in a .serify file.
type Pos struct {
	File      string
	Line, Col int
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

// Error is a problem at a position in a .serify file.
type Error struct {
	Pos Pos
	Msg string
}

func (e *Error) Error() string { return e.Pos.String() + ": " + e.Msg }

func errorf(pos Pos, format string, args ...any) *Error {
	return &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)}
}

// Decl is one `type Name = …` declaration. Exactly one of Fields, Arms and
// Alias is set: a record, a sum, or another name for a type expression.
type Decl struct {
	Pos    Pos
	Name   string
	Fields []*Field
	Arms   []*Arm
	Alias  *Type
}

// Unit reports whether d is a sum none of whose arms carries a payload — the
// shape the wire calls an enum.
func (d *Decl) Unit() bool {
	if d.Arms == nil {
		return false
	}
	for _, a := range d.Arms {
		if a.Payload != nil {
			return false
		}
	}
	return true
}

// Field is one field of a record.
type Field struct {
	Pos  Pos
	Name string
	Type *Type
}

// Arm is one arm of a sum. Payload is nil for an arm that carries nothing.
type Arm struct {
	Pos     Pos
	Name    string
	Payload *Type
}

// TypeKind says which form a type expression has.
type TypeKind int

const (
	Scalar TypeKind = iota + 1
	List
	Option
	Map
	Named
	Set  // lists of distinct elements, order free
	Bag  // lists, order free
	OMap // maps whose entry order is part of the value
)

// Type is a type expression.
type Type struct {
	Pos    Pos
	Kind   TypeKind
	Scalar string      // Scalar: one of kind.Scalars
	Name   string      // Named: the declaration referred to
	Elem   *Type       // List, Option, Set and Bag: the element; Map and OMap: the value
	Key    *Type       // Map and OMap: the key
	Refine *Refinement // nil when the expression is not refined
}

// Refinement narrows a type to the values that satisfy it. Which property its
// ranges bound depends on the type refined: the value of an integer, the length
// of a string (in Unicode scalar values) or of bytes (in bytes), the element
// count of a list or map.
type Refinement struct {
	Pos     Pos
	Src     string  // as written, e.g. "[0..100]" or "[2] ~ /[A-Z]+/"
	Ranges  []Range // a union; empty means no bound
	Finite  bool    // floats: no NaN, no infinity
	Pattern *regexp.Regexp
}

// Range is a closed interval. A nil bound is open on that side.
type Range struct{ Lo, Hi *big.Int }

func (r Range) contains(n *big.Int) bool {
	return (r.Lo == nil || n.Cmp(r.Lo) >= 0) && (r.Hi == nil || n.Cmp(r.Hi) <= 0)
}

// ContainsInt reports whether n lies in one of the ranges.
func (r *Refinement) ContainsInt(n *big.Int) bool {
	if len(r.Ranges) == 0 {
		return true
	}
	for _, rg := range r.Ranges {
		if rg.contains(n) {
			return true
		}
	}
	return false
}

// ContainsLen reports whether a length of n lies in one of the ranges.
func (r *Refinement) ContainsLen(n int) bool { return r.ContainsInt(big.NewInt(int64(n))) }

// Matches reports whether s matches the whole pattern, if there is one.
func (r *Refinement) Matches(s string) bool { return r.Pattern == nil || r.Pattern.MatchString(s) }

// ExactLen reports whether the refinement admits exactly one length and
// nothing else, which on a list makes it a fixed-size array.
func (r *Refinement) ExactLen() (int, bool) {
	if len(r.Ranges) != 1 || r.Finite || r.Pattern != nil {
		return 0, false
	}
	rg := r.Ranges[0]
	if rg.Lo == nil || rg.Hi == nil || rg.Lo.Cmp(rg.Hi) != 0 || !rg.Lo.IsInt64() {
		return 0, false
	}
	return int(rg.Lo.Int64()), true
}

// Suite is the `suite { … }` block of a suite's .serify file.
type Suite struct {
	Pos       Pos
	Reference string // the reference language, or ""
}

// FormatDecl is one `format name` declaration.
type FormatDecl struct {
	Pos  Pos
	Name string
}

// Test is one `test Type { … }` block: the formats the type is tested in and
// its cases.
type Test struct {
	Pos Pos
	// End is the position of the block's closing brace.
	End     Pos
	Type    string
	Formats []*FormatUse
	Cases   []*Case
}

// FormatUse is one entry of a test's `formats:` line, `name(oracle[, flag…])`.
type FormatUse struct {
	Pos    Pos
	Name   string
	Oracle string
	Fault  bool
	// OneWay marks a format whose output cannot be read back, such as a hash:
	// its cases are serialized and never deserialized.
	OneWay bool
}

// Case is one case of a test, with the `///` comment above it. Either it has a
// value, written `case name = value` or `case name = base with { … }` (which
// holds the derived value), and the bytes it must encode to in some of its
// test's formats; or it is written `case name` with no value, and has only
// bytes, in one or more formats, that every decoder must reject.
type Case struct {
	Pos     Pos
	Name    string
	Doc     string
	Value   *Value // nil for a case that rejects bytes
	Expects []*CaseBytes
	Rejects []*CaseBytes
}

// ExpectFor returns the case's expect block for format, or nil.
func (c *Case) ExpectFor(format string) *CaseBytes { return bytesFor(c.Expects, format) }

// RejectFor returns the case's reject block for format, or nil.
func (c *Case) RejectFor(format string) *CaseBytes { return bytesFor(c.Rejects, format) }

func bytesFor(blocks []*CaseBytes, format string) *CaseBytes {
	for _, b := range blocks {
		if b.Format == format {
			return b
		}
	}
	return nil
}

// GapsDecl is one `gaps lang { … }` block: what that language's worker cannot
// cover, and why.
type GapsDecl struct {
	Pos     Pos
	Lang    string
	Entries []*GapEntry
}

// GapEntry is one line of a gaps block. Kind is "type", "format", "case",
// "serialize", "deserialize" or "kind"; Member is the format, case or kind it
// names. A kind entry names no type.
type GapEntry struct {
	Pos    Pos
	Kind   string
	Type   string
	Member string
	Reason string
}

// KnownFailuresDecl is one `known_failures lang { Type.format.case: "…" }`
// block.
type KnownFailuresDecl struct {
	Pos     Pos
	Lang    string
	Entries []*KnownFailure
}

// The kinds of case a run generates, named <kind>_<n>. A known failure that
// names a kind in place of a case covers every case of that kind, since a
// generated case's number picks other bytes under another seed or budget.
const (
	RandomCases    = "random"
	MalformedCases = "malformed"
)

// GeneratedKind reports whether name is a kind of generated case.
func GeneratedKind(name string) bool {
	return name == RandomCases || name == MalformedCases
}

// KnownFailure is one test a language's worker is expected to fail, or, when
// Case is a generated kind, some of that kind's cases.
type KnownFailure struct {
	Pos                Pos
	Type, Format, Case string
	Reason             string
}

// Schema is every declaration of a suite, checked.
type Schema struct {
	decls map[string]*Decl
	order []*Decl

	Suite         *Suite
	Formats       []*FormatDecl
	Tests         []*Test
	Gaps          []*GapsDecl
	KnownFailures []*KnownFailuresDecl
}

// TestOf returns the test block for the type named name, or nil.
func (s *Schema) TestOf(name string) *Test {
	for _, t := range s.Tests {
		if t.Type == name {
			return t
		}
	}
	return nil
}

// Lookup returns the declaration named name, or nil.
func (s *Schema) Lookup(name string) *Decl { return s.decls[name] }

// Decls returns the declarations in the order they were read.
func (s *Schema) Decls() []*Decl { return s.order }

// Underlying follows aliases from t to what gives it its shape: either a type
// expression that is not a name, or a record or sum declaration. Exactly one of
// the results is non-nil. The schema has been checked, so the chain ends.
func (s *Schema) Underlying(t *Type) (*Type, *Decl) {
	for t.Kind == Named {
		d := s.decls[t.Name]
		if d.Alias == nil {
			return nil, d
		}
		t = d.Alias
	}
	return t, nil
}
