// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// A suite declares its types in .serify files (see internal/idl) and tests
// them from YAML case files that name one with `type:`. lower turns an IDL type
// into the FieldType the wire carries: named types are inlined, a sum whose
// arms carry nothing becomes an enum, and list<T>[n] becomes array<T,n>.
// Refinements ride along on the FieldType so the loader can check case data
// against them; the wire never sees them.

const extSerify = ".serify"

// loadSchema reads every .serify file in dir. All of them share one scope.
func loadSchema(dir string) (*idl.Schema, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*"+extSerify))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("%s: no .serify files; a suite declares its types in .serify files beside its case files", dir)
	}
	return idl.ParseFiles(paths...)
}

func lower(s *idl.Schema, t *idl.Type) FieldType {
	var ft FieldType
	switch t.Kind {
	case idl.Scalar:
		ft = FieldType{Base: t.Scalar}
	case idl.List, idl.Option:
		elem := lower(s, t.Elem)
		base := kind.List
		if t.Kind == idl.Option {
			base = kind.Optional
		}
		ft = FieldType{Base: base, Elem: &elem}
	case idl.Map:
		key, val := lower(s, t.Key), lower(s, t.Elem)
		ft = FieldType{Base: kind.Map, Key: &key, Elem: &val}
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

// sumValueKey is the field a sum under test is carried under on the wire: the
// top level of a bind schema is a field list, and a bare sum is not one. Case
// data writes the sum directly; the worker libraries' model bindings hardcode
// the same name.
const sumValueKey = "value"

// caseFileKeys are the top-level keys a case file may have. YAML decoding drops
// unrecognised keys silently, so a misspelled `cases:` would read as a type
// with nothing to test. Keys starting with "_" are scratch space (YAML anchors).
var caseFileKeys = []string{"cases", "formats", "type"}

// typeSections are the keys a case file used before types moved to .serify
// files. Naming them gets an error that says where the type went.
var typeSections = []string{"fields", "import", "transparent", "variants"}

func checkKeys(path string, raw []byte) error {
	var top map[string]yaml.Node
	if err := yaml.Unmarshal(raw, &top); err != nil {
		return nil // the typed decode reports the real parse error
	}
	var unknown []string
	for k := range top {
		if slices.Contains(typeSections, k) {
			return fmt.Errorf("%s: `%s:` is not a case-file key: declare the type in a .serify file "+
				"in the suite directory and name it here with `type:`", path, k)
		}
		if !strings.HasPrefix(k, "_") && !slices.Contains(caseFileKeys, k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	return fmt.Errorf("%s: unknown key %s (allowed: %s)",
		path, strings.Join(unknown, ", "), strings.Join(caseFileKeys, ", "))
}
