// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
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

// SuiteFile is the name of the file that makes a directory a suite: it holds
// the `suite` block, and may hold everything else too.
const SuiteFile = ".serify"

func build(files []srcFile) (*Schema, error) {
	s := &Schema{decls: map[string]*Decl{}}
	for _, f := range files {
		pf, err := parseFile(f.name, f.src)
		if err != nil {
			return nil, err
		}
		for _, d := range pf.decls {
			if prev := s.decls[d.Name]; prev != nil {
				return nil, errorf(d.Pos, "type %s is already declared at %s", d.Name, prev.Pos)
			}
			s.decls[d.Name] = d
			s.order = append(s.order, d)
		}
		for _, su := range pf.suites {
			if filepath.Base(f.name) != SuiteFile {
				return nil, errorf(su.Pos, "a suite block belongs in the suite's %s file", SuiteFile)
			}
			if s.Suite != nil {
				return nil, errorf(su.Pos, "the suite block is already written at %s", s.Suite.Pos)
			}
			s.Suite = su
		}
		s.Formats = append(s.Formats, pf.formats...)
		s.Tests = append(s.Tests, pf.tests...)
		s.Gaps = append(s.Gaps, pf.gaps...)
		s.KnownFailures = append(s.KnownFailures, pf.knownFailures...)
	}
	// Names first, then cycles, then everything that follows aliases: the
	// later checks walk alias chains, which only end once both hold.
	for _, check := range []func() error{
		s.checkNames, s.checkFinite, s.checkShapes,
		s.checkFormats, s.checkTests, s.checkGaps, s.checkKnownFailures,
	} {
		if err := check(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Schema) checkFormats() error {
	seen := map[string]Pos{}
	for _, f := range s.Formats {
		if prev, ok := seen[f.Name]; ok {
			return errorf(f.Pos, "format %s is already declared at %s", f.Name, prev)
		}
		seen[f.Name] = f.Pos
	}
	return nil
}

func (s *Schema) declaredFormat(name string) bool {
	return slices.ContainsFunc(s.Formats, func(f *FormatDecl) bool { return f.Name == name })
}

func (s *Schema) checkTests() error {
	tested := map[string]Pos{}
	for _, t := range s.Tests {
		if s.decls[t.Type] == nil {
			if slices.Contains(preludeTypes, t.Type) {
				return errorf(t.Pos, "test %s: it is a prelude type, which is not available yet (stage 3)", t.Type)
			}
			return errorf(t.Pos, "test %s: no type %s is declared in this suite", t.Type, t.Type)
		}
		if prev, ok := tested[t.Type]; ok {
			return errorf(t.Pos, "type %s is already tested at %s", t.Type, prev)
		}
		tested[t.Type] = t.Pos
		used := map[string]bool{}
		for _, f := range t.Formats {
			if !s.declaredFormat(f.Name) {
				return errorf(f.Pos, "format %s is not declared: add `format %s` to %s", f.Name, f.Name, SuiteFile)
			}
			if used[f.Name] {
				return errorf(f.Pos, "format %s appears twice in test %s", f.Name, t.Type)
			}
			used[f.Name] = true
			if f.Oracle != "bytes" && f.Oracle != "semantic" {
				return errorf(f.Pos, "format %s has unknown oracle %q (oracles: bytes, semantic)", f.Name, f.Oracle)
			}
			if f.OneWay && f.Oracle != "bytes" {
				return errorf(f.Pos, "format %s is one_way, so its output cannot be decoded to compare by value: "+
					"write %s(bytes, one_way)", f.Name, f.Name)
			}
		}
		if len(t.Cases) > 0 && len(t.Formats) == 0 {
			return errorf(t.Pos, "test %s has cases but no formats: add a line such as `formats: binary(bytes)`", t.Type)
		}
		names := map[string]Pos{}
		for _, c := range t.Cases {
			if prev, ok := names[c.Name]; ok {
				return errorf(c.Pos, "case %s is already defined at %s, and a test id must name one case", c.Name, prev)
			}
			names[c.Name] = c.Pos
			for _, e := range c.Expects {
				if !t.testedIn(e.Format) {
					return errorf(e.Pos, "case %s expects bytes in format %s, which test %s is not tested in", c.Name, e.Format, t.Type)
				}
			}
			for _, r := range c.Rejects {
				if !t.testedIn(r.Format) {
					return errorf(r.Pos, "case %s rejects bytes in format %s, which test %s is not tested in", c.Name, r.Format, t.Type)
				}
				if t.oneWay(r.Format) {
					return errorf(r.Pos, "case %s rejects bytes in format %s, which is one_way: nothing decodes it", c.Name, r.Format)
				}
			}
		}
	}
	return nil
}

func (t *Test) testedIn(format string) bool {
	return slices.ContainsFunc(t.Formats, func(f *FormatUse) bool { return f.Name == format })
}

func (t *Test) oneWay(format string) bool {
	return slices.ContainsFunc(t.Formats, func(f *FormatUse) bool { return f.Name == format && f.OneWay })
}

// member finds the test of typeName and checks that it has the format or case
// a gaps or known_failures line names.
func (s *Schema) member(pos Pos, typeName, format, caseName string) error {
	t := s.TestOf(typeName)
	if t == nil {
		return errorf(pos, "%s is not tested in this suite", typeName)
	}
	if format != "" && !t.testedIn(format) {
		return errorf(pos, "%s is not tested in format %s", typeName, format)
	}
	if caseName == "" {
		return nil
	}
	i := slices.IndexFunc(t.Cases, func(c *Case) bool { return c.Name == caseName })
	if i < 0 {
		return errorf(pos, "%s has no case %s", typeName, caseName)
	}
	if c := t.Cases[i]; format != "" && c.Value == nil && c.RejectFor(format) == nil {
		return errorf(pos, "case %s rejects no bytes in format %s, so %s.%s.%s is no test", caseName, format, typeName, format, caseName)
	}
	return nil
}

func (s *Schema) checkGaps() error {
	langs := map[string]Pos{}
	for _, g := range s.Gaps {
		if prev, ok := langs[g.Lang]; ok {
			return errorf(g.Pos, "gaps for %s are already declared at %s", g.Lang, prev)
		}
		langs[g.Lang] = g.Pos
		seen := map[string]bool{}
		for _, e := range g.Entries {
			key := e.Kind + " " + e.Type + "." + e.Member
			if seen[key] {
				return errorf(e.Pos, "this gap is already declared for %s", g.Lang)
			}
			seen[key] = true
			var err error
			switch e.Kind {
			case "format":
				err = s.member(e.Pos, e.Type, e.Member, "")
			case "case":
				err = s.member(e.Pos, e.Type, "", e.Member)
			case "kind":
				// Kinds are the protocol's names, which conf checks once it has
				// lowered the types to them.
			default:
				err = s.member(e.Pos, e.Type, "", "")
			}
			if err != nil {
				return err
			}
			if strings.TrimSpace(e.Reason) == "" {
				return errorf(e.Pos, "a gap needs a reason")
			}
		}
	}
	return nil
}

func (s *Schema) checkKnownFailures() error {
	langs := map[string]Pos{}
	for _, k := range s.KnownFailures {
		if prev, ok := langs[k.Lang]; ok {
			return errorf(k.Pos, "known failures for %s are already declared at %s", k.Lang, prev)
		}
		langs[k.Lang] = k.Pos
		seen := map[string]Pos{}
		for _, e := range k.Entries {
			id := e.Type + "." + e.Format + "." + e.Case
			if prev, ok := seen[id]; ok {
				return errorf(e.Pos, "known failure %s is already declared at %s", id, prev)
			}
			seen[id] = e.Pos
			caseName := e.Case
			if GeneratedKind(caseName) {
				caseName = ""
			}
			if err := s.member(e.Pos, e.Type, e.Format, caseName); err != nil {
				return err
			}
		}
	}
	return nil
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

// checkFinite rejects a type with no finite value, every value of which holds
// another of itself, as `type Node = { next: Node }` does. A type may refer to
// itself so long as some path through it ends: an option may be none, a
// collection empty, a sum another arm.
func (s *Schema) checkFinite() error {
	finite := map[string]bool{}
	var typeFinite func(t *Type) bool
	typeFinite = func(t *Type) bool {
		switch t.Kind {
		case Named:
			return finite[t.Name]
		case Scalar, Option:
			return true
		}
		// A collection is finite when it may be empty, or when what it holds is.
		if t.Refine == nil || t.Refine.ContainsLen(0) {
			return true
		}
		return typeFinite(t.Elem) && (t.Key == nil || typeFinite(t.Key))
	}
	declFinite := func(d *Decl) bool {
		switch {
		case d.Alias != nil:
			return typeFinite(d.Alias)
		case d.Arms != nil:
			return slices.ContainsFunc(d.Arms, func(a *Arm) bool { return a.Payload == nil || typeFinite(a.Payload) })
		}
		return !slices.ContainsFunc(d.Fields, func(f *Field) bool { return !typeFinite(f.Type) })
	}
	for changed := true; changed; {
		changed = false
		for _, d := range s.order {
			if !finite[d.Name] && declFinite(d) {
				finite[d.Name], changed = true, true
			}
		}
	}
	for _, d := range s.order {
		if !finite[d.Name] {
			return errorf(d.Pos, "type %s has no finite value: each one holds another %s; "+
				"put an option, a collection or another arm in the way", d.Name, d.Name)
		}
	}
	return nil
}

func (s *Schema) checkShapes() error {
	for _, d := range s.order {
		err := d.types(func(t *Type) error {
			if t.Refine != nil {
				return s.checkRefinement(t)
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
	case Set:
		what = "set"
	case Bag:
		what = "bag"
	case OMap:
		what = "omap"
	}
	if r.Pattern != nil && what != kind.String {
		return errorf(r.Pos, "a pattern constrains a string, not %s", what)
	}
	isFloat := what == kind.Float32 || what == kind.Float64 || what == kind.Float16 || what == kind.BFloat16
	if r.Finite && !isFloat {
		return errorf(r.Pos, "`finite` constrains a float, not %s", what)
	}
	switch {
	case what == kind.Bool:
		return errorf(r.Pos, "bool cannot be refined")
	case isFloat:
		if len(r.Ranges) > 0 {
			return errorf(r.Pos, "a float can only be refined with `finite`")
		}
	case what == kind.Int:
		return checkRanges(r, what, nil, nil)
	case intBounds[what][1] != nil:
		return checkRanges(r, what, intBounds[what][0], intBounds[what][1])
	default:
		// The length of a string, bytes, bits, list, set, bag, map or omap.
		return checkRanges(r, what+" length", big.NewInt(0), new(big.Int).SetUint64(math.MaxUint64))
	}
	return nil
}

// checkRanges checks r's ranges against what's own range lo..hi; both are nil
// for `int`, which has none.
func checkRanges(r *Refinement, what string, lo, hi *big.Int) error {
	for _, rg := range r.Ranges {
		for _, b := range []*big.Int{rg.Lo, rg.Hi} {
			if b != nil && lo != nil && (b.Cmp(lo) < 0 || b.Cmp(hi) > 0) {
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
