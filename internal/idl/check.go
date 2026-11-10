// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"fmt"
	"math"
	"math/big"
	"os"
	"slices"
	"strings"

	"github.com/chengxilo/serify/internal/kind"
)

// ParseFiles reads and checks the .serify files of one suite. Every declaration
// in any of them is in scope in all of them.
func ParseFiles(paths ...string) (*Schema, error) {
	files := make([]srcFile, 0, len(paths))
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		files = append(files, srcFile{p, b})
	}
	return build(files)
}

// Parse reads and checks a single source, named name in error positions.
func Parse(name string, src []byte) (*Schema, error) {
	return build([]srcFile{{name, src}})
}

type srcFile struct {
	name string
	src  []byte
}

func build(files []srcFile) (*Schema, error) {
	s := &Schema{decls: map[string]*Decl{}}
	for _, f := range files {
		decls, err := parseFile(f.name, f.src)
		if err != nil {
			return nil, err
		}
		for _, d := range decls {
			if prev := s.decls[d.Name]; prev != nil {
				return nil, errorf(d.Pos, "type %s is already declared at %s", d.Name, prev.Pos)
			}
			s.decls[d.Name] = d
			s.order = append(s.order, d)
		}
	}
	// Names first, then cycles, then everything that follows aliases: the
	// later checks walk alias chains, which only end once both hold.
	for _, check := range []func() error{s.checkNames, s.checkCycles, s.checkShapes} {
		if err := check(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// types visits every type expression of d, outermost first.
func (d *Decl) types(visit func(*Type) error) error {
	var walk func(t *Type) error
	walk = func(t *Type) error {
		if t == nil {
			return nil
		}
		if err := visit(t); err != nil {
			return err
		}
		if err := walk(t.Key); err != nil {
			return err
		}
		return walk(t.Elem)
	}
	for _, f := range d.Fields {
		if err := walk(f.Type); err != nil {
			return err
		}
	}
	for _, a := range d.Arms {
		if err := walk(a.Payload); err != nil {
			return err
		}
	}
	return walk(d.Alias)
}

func (s *Schema) checkNames() error {
	for _, d := range s.order {
		seen := map[string]bool{}
		for _, f := range d.Fields {
			if seen[f.Name] {
				return errorf(f.Pos, "field %s appears twice in %s", f.Name, d.Name)
			}
			seen[f.Name] = true
		}
		for _, a := range d.Arms {
			if seen[a.Name] {
				return errorf(a.Pos, "arm %s appears twice in %s", a.Name, d.Name)
			}
			seen[a.Name] = true
		}
		err := d.types(func(t *Type) error {
			if t.Kind == Named && s.decls[t.Name] == nil {
				if slices.Contains(preludeTypes, t.Name) {
					return errorf(t.Pos, "unknown type %s: it is a prelude type, which is not available yet (stage 3)", t.Name)
				}
				return errorf(t.Pos, "unknown type %s", t.Name)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// checkCycles rejects recursive types. The language has them; the wire cannot
// carry them until the bind schema names its definitions (protocol v3).
func (s *Schema) checkCycles() error {
	const (
		unvisited = iota
		active
		done
	)
	state := map[string]int{}
	var path []string
	var visit func(d *Decl) error
	visit = func(d *Decl) error {
		state[d.Name] = active
		path = append(path, d.Name)
		err := d.types(func(t *Type) error {
			if t.Kind != Named {
				return nil
			}
			switch state[t.Name] {
			case active:
				cycle := append(slices.Clone(path[slices.Index(path, t.Name):]), t.Name)
				return errorf(t.Pos, "type %s refers to itself (%s); recursive types need protocol v3 and are not supported yet",
					t.Name, strings.Join(cycle, " → "))
			case unvisited:
				return visit(s.decls[t.Name])
			}
			return nil
		})
		path = path[:len(path)-1]
		state[d.Name] = done
		return err
	}
	for _, d := range s.order {
		if state[d.Name] == unvisited {
			if err := visit(d); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Schema) checkShapes() error {
	for _, d := range s.order {
		err := d.types(func(t *Type) error {
			if t.Refine != nil {
				if err := s.checkRefinement(t); err != nil {
					return err
				}
			}
			switch t.Kind {
			case Option:
				if u, _ := s.Underlying(t.Elem); u != nil && u.Kind == Option {
					return errorf(t.Pos, "option<option<T>> is not supported yet: the wire writes none as null, "+
						"so none and some(none) would arrive as the same value")
				}
			case Map:
				u, kd := s.Underlying(t.Key)
				if (u == nil || u.Kind != Scalar) && (kd == nil || !kd.Unit()) {
					return errorf(t.Key.Pos, "a map key must be a scalar or a sum whose arms carry nothing; "+
						"other key types need protocol v3")
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Schema) checkRefinement(t *Type) error {
	r := t.Refine
	u, d := s.Underlying(t)
	if d != nil {
		what := "record"
		if d.Arms != nil {
			what = "sum"
		}
		return errorf(r.Pos, "%s is a %s and cannot be refined", d.Name, what)
	}
	what := u.Scalar
	switch u.Kind {
	case Option:
		return errorf(r.Pos, "an option cannot be refined; refine its element instead, as in option<uint8[1..9]>")
	case List:
		what = "list"
	case Map:
		what = "map"
	}
	if r.Pattern != nil && what != kind.String {
		return errorf(r.Pos, "a pattern constrains a string, not %s", what)
	}
	if r.Finite && what != kind.Float32 && what != kind.Float64 {
		return errorf(r.Pos, "`finite` constrains a float, not %s", what)
	}
	switch {
	case what == kind.Bool:
		return errorf(r.Pos, "bool cannot be refined")
	case what == kind.Float32 || what == kind.Float64:
		if len(r.Ranges) > 0 {
			return errorf(r.Pos, "a float can only be refined with `finite`")
		}
	case intBounds[what][1] != nil:
		return checkRanges(r, what, intBounds[what][0], intBounds[what][1])
	default:
		// The length of a string, bytes, list or map.
		return checkRanges(r, what+" length", big.NewInt(0), big.NewInt(math.MaxInt32))
	}
	return nil
}

func checkRanges(r *Refinement, what string, lo, hi *big.Int) error {
	for _, rg := range r.Ranges {
		for _, b := range []*big.Int{rg.Lo, rg.Hi} {
			if b != nil && (b.Cmp(lo) < 0 || b.Cmp(hi) > 0) {
				return errorf(r.Pos, "bound %s is outside %s (%s..%s)", b, what, lo, hi)
			}
		}
		if rg.Lo != nil && rg.Hi != nil && rg.Lo.Cmp(rg.Hi) > 0 {
			return errorf(r.Pos, "range %s..%s is empty", rg.Lo, rg.Hi)
		}
	}
	return nil
}

// intBounds is each integer scalar's own range, which a refinement of it must
// stay inside.
var intBounds = func() map[string][2]*big.Int {
	m := map[string][2]*big.Int{}
	for _, bits := range []uint{8, 16, 32, 64, 128} {
		one := big.NewInt(1)
		u := new(big.Int).Sub(new(big.Int).Lsh(one, bits), one)
		smax := new(big.Int).Sub(new(big.Int).Lsh(one, bits-1), one)
		smin := new(big.Int).Neg(new(big.Int).Lsh(one, bits-1))
		m[fmt.Sprintf("uint%d", bits)] = [2]*big.Int{big.NewInt(0), u}
		m[fmt.Sprintf("int%d", bits)] = [2]*big.Int{smin, smax}
	}
	return m
}()
