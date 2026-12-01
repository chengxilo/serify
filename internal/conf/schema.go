// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// A suite is a directory of .serify files (see internal/idl): .serify itself,
// which makes the directory a suite, and any others beside it, all in one
// scope. lower turns an IDL type into the FieldType the wire carries: named
// types are inlined, a sum whose arms carry nothing becomes an enum, and
// list<T>[n] becomes array<T,n>. Refinements ride along on the FieldType so the
// loader can check case values against them; the wire never sees them.

const extSerify = ".serify"

// loadSchema reads every .serify file in dir. All of them share one scope.
func loadSchema(dir string) (*idl.Schema, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: a suite is a directory holding .serify files", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	suite := false
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), extSerify) {
			paths = append(paths, filepath.Join(dir, e.Name()))
			suite = suite || e.Name() == idl.SuiteFile
		}
	}
	if !suite {
		return nil, fmt.Errorf("%s: %w: a suite directory holds a file named %s, with the suite block, "+
			"and any number of other .serify files", dir, ErrNoSuite, idl.SuiteFile)
	}
	return idl.ParseFiles(paths...)
}

var oneParamBase = map[idl.TypeKind]string{
	idl.List: kind.List, idl.Option: kind.Optional, idl.Set: kind.Set, idl.Bag: kind.Bag,
}

func (l *lowering) lower(t *idl.Type) FieldType {
	var ft FieldType
	switch t.Kind {
	case idl.Scalar:
		ft = FieldType{Base: t.Scalar}
	case idl.List, idl.Option, idl.Set, idl.Bag:
		elem := l.lower(t.Elem)
		ft = FieldType{Base: oneParamBase[t.Kind], Elem: &elem}
	case idl.Map, idl.OMap:
		key, val := l.lower(t.Key), l.lower(t.Elem)
		base := kind.Map
		if t.Kind == idl.OMap {
			base = kind.OMap
		}
		ft = FieldType{Base: base, Key: &key, Elem: &val}
	case idl.Named:
		ft = l.decl(l.s.Lookup(t.Name))
	}
	if t.Refine == nil {
		return ft
	}
	if n, ok := t.Refine.ExactLen(); ok && ft.Base == kind.List {
		ft.Base, ft.ArrayN = kind.Array, n
		return ft
	}
	ft.Refine = append(slices.Clip(ft.Refine), t.Refine)
	return ft
}

// lowering lowers the types of one schema. active holds, for each declaration
// being lowered, where its result will be: a use of one inside itself lowers
// to a ref to it, or a recursive type would inline forever.
type lowering struct {
	s      *idl.Schema
	active map[string]*FieldType
}

// lowerDecl lowers the declaration d in schema s.
func lowerDecl(s *idl.Schema, d *idl.Decl) FieldType {
	return (&lowering{s: s, active: map[string]*FieldType{}}).decl(d)
}

func (l *lowering) decl(d *idl.Decl) FieldType {
	if def, ok := l.active[d.Name]; ok {
		return FieldType{Base: kind.Ref, Name: d.Name, Def: def}
	}
	def := new(FieldType)
	l.active[d.Name] = def
	*def = l.declBody(d)
	delete(l.active, d.Name)
	return *def
}

func (l *lowering) declBody(d *idl.Decl) FieldType {
	switch {
	case d.Fields != nil:
		fields := make([]Field, len(d.Fields))
		for i, f := range d.Fields {
			fields[i] = Field{Name: f.Name, Type: l.lower(f.Type)}
		}
		return FieldType{Base: kind.Struct, Name: d.Name, Fields: fields}
	case d.Unit():
		values := make([]string, len(d.Arms))
		for i, a := range d.Arms {
			values[i] = a.Name
		}
		return FieldType{Base: kind.Enum, Name: d.Name, Values: values}
	case d.Arms != nil:
		variants := make([]Variant, len(d.Arms))
		for i, a := range d.Arms {
			variants[i] = Variant{Name: a.Name}
			if a.Payload != nil {
				pt := l.lower(a.Payload)
				variants[i].Type = &pt
			}
		}
		return FieldType{Base: kind.Sum, Name: d.Name, Variants: variants}
	}
	return l.lower(d.Alias)
}
