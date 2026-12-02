// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"fmt"
	"slices"

	"github.com/chengxilo/serify/internal/kind"
)

// ParseDomain parses what a worker library reports as its domain for a scalar
// type: a refinement of that type, written as in a .serify file, holding the
// values its native representation covers ("[finite]" for a float that cannot
// hold NaN or infinity).
func ParseDomain(scalar, src string) (*Refinement, error) {
	if !slices.Contains(kind.Scalars, scalar) {
		return nil, fmt.Errorf("%q is not a scalar type (scalars: %v)", scalar, kind.Scalars)
	}
	name := "domain of " + scalar
	toks, err := lex(name, []byte(src))
	if err != nil {
		return nil, err
	}
	p := &parser{src: []byte(src), toks: toks}
	if t := p.peek(); !t.is("[") && !t.is("~") {
		return nil, errorf(t.pos, "a domain is a refinement such as [finite], got %s", t)
	}
	r, err := p.refinement()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEOF {
		return nil, errorf(t.pos, "unexpected %s after the refinement", t)
	}
	s := &Schema{decls: map[string]*Decl{}}
	if err := s.checkRefinement(&Type{Kind: Scalar, Scalar: scalar, Refine: r}); err != nil {
		return nil, err
	}
	return r, nil
}
