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

func lower(s *idl.Schema, t *idl.Type) FieldType {
	var ft FieldType
	switch t.Kind {
	case idl.Scalar:
		ft = FieldType{Base: t.Scalar}
	case idl.List, idl.Option, idl.Set, idl.Bag:
		elem := lower(s, t.Elem)
		ft = FieldType{Base: oneParamBase[t.Kind], Elem: &elem}
	case idl.Map, idl.OMap:
		key, val := lower(s, t.Key), lower(s, t.Elem)
		base := kind.Map
		if t.Kind == idl.OMap {
			base = kind.OMap
		}
		ft = FieldType{Base: base, Key: &key, Elem: &val}
	case idl.Named:
		ft = lowerDecl(s, s.Lookup(t.Name))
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

func lowerDecl(s *idl.Schema, d *idl.Decl) FieldType {
	switch {
	case d.Fields != nil:
		fields := make([]Field, len(d.Fields))
		for i, f := range d.Fields {
			fields[i] = Field{Name: f.Name, Type: lower(s, f.Type)}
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
				pt := lower(s, a.Payload)
				variants[i].Type = &pt
			}
		}
		return FieldType{Base: kind.Sum, Name: d.Name, Variants: variants}
	}
	return lower(s, d.Alias)
}
