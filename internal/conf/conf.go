// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/iancoleman/strcase"
	"gopkg.in/yaml.v3"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
	"github.com/chengxilo/serify/internal/lang"
)

// ErrNoTypesFound is returned by Prune when a suite tests nothing.
var ErrNoTypesFound = errors.New("no test has any cases")

// ErrNoSuite is returned when a directory has no .serify file.
var ErrNoSuite = errors.New("not a suite")

// FieldType is a type as the wire carries it: what an IDL type lowers to (see
// lower in schema.go). Name and Refine are for the runner alone and never reach
// a worker.
type FieldType struct {
	Base     string     // uint8/16/32/64, int8/16/32/64, float32, float64, bool, string, bytes, optional, list, array, struct, map, enum, sum
	Elem     *FieldType // for optional<T>, list<T>, array<T,N>, map value type
	Key      *FieldType // for map<K,V> key type
	ArrayN   int        // for array<T,N>
	Fields   []Field    // for struct (and list<struct> / optional<struct> / map<K,struct> via Elem)
	Values   []string   // for enum
	Variants []Variant  // for sum
	Name     string     // the declared name of a struct, enum, sum or ref, for messages
	Def      *FieldType // for ref: the definition it refers to
	// Refine holds every refinement the type picked up on its way here (an
	// alias's and the use site's both apply). Case data must satisfy all.
	Refine []*idl.Refinement
}

// label names the type in a case-data error.
func (ft FieldType) label() string {
	if ft.Name != "" {
		return ft.Name
	}
	return ft.String()
}

// KindsIn returns, sorted, every kind root holds at any depth, root's own
// included: what a worker's library must implement to bind it.
func KindsIn(root FieldType) []string {
	seen := map[string]bool{}
	var walk func(ft *FieldType)
	walk = func(ft *FieldType) {
		if ft == nil {
			return
		}
		seen[ft.Base] = true
		if ft.Base == kind.Ref {
			// The definition is lowered in full where it is first used.
			return
		}
		walk(ft.Elem)
		walk(ft.Key)
		for _, f := range ft.Fields {
			walk(&f.Type)
		}
		for _, v := range ft.Variants {
			walk(v.Type)
		}
	}
	walk(&root)
	kinds := make([]string, 0, len(seen))
	for k := range seen {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return kinds
}

// Entry is one key and its value, of an omap or of a map whose key is not
// text-like (see PairKeyed). Both travel as a list of entries; an omap's order
// is part of its value, and a map's is not.
type Entry struct{ Key, Value any }

// PairKeyed reports whether ft, a map or an omap, holds a list of entries
// rather than a Go map: an omap keeps its order, and a map whose key is not a
// scalar or an enum has keys no JSON object can carry.
func PairKeyed(ft FieldType) bool {
	return ft.Base == kind.OMap || ft.Base == kind.Map && !slices.Contains(kind.Scalars, ft.Key.Base) && ft.Key.Base != kind.Enum
}

// Some is the present value of an option whose element is itself an option,
// so that some(none) stays apart from none: an option<option<T>> holds nil,
// Some{nil} or Some{x}. Every other option holds its value bare.
type Some struct{ Value any }

// Variant is one arm of a sum<...>: a tag name and its payload type.
// A sum is a sum-of-products — each variant is a product of 0..N fields:
//   - Type == nil            → a unit variant (no payload), e.g. `balanced`
//   - Type is a scalar/etc.  → a single-payload variant, e.g. `numeric: uint32`
//   - Type is a struct       → a multi-field variant (the struct holds the N args)
type Variant struct {
	Name string
	Type *FieldType
}

func (ft FieldType) String() string {
	switch ft.Base {
	case kind.Optional:
		return fmt.Sprintf("%s<%s>", kind.Optional, ft.Elem)
	case kind.List, kind.Set, kind.Bag:
		return fmt.Sprintf("%s<%s>", ft.Base, ft.Elem)
	case kind.Array:
		return fmt.Sprintf("%s<%s,%d>", kind.Array, ft.Elem, ft.ArrayN)
	case kind.Map, kind.OMap:
		return fmt.Sprintf("%s<%s,%s>", ft.Base, ft.Key, ft.Elem)
	case kind.Ref:
		return fmt.Sprintf("%s<%s>", kind.Ref, ft.Name)
	case kind.Enum:
		// Self-describing, like list<T>: the worker gets the variants so it can
		// derive an ordinal. The value itself still travels as the variant name.
		return fmt.Sprintf("%s<%s>", kind.Enum, strings.Join(ft.Values, ","))
	case kind.Sum:
		parts := make([]string, len(ft.Variants))
		for i, v := range ft.Variants {
			if v.Type == nil {
				parts[i] = v.Name
			} else {
				parts[i] = fmt.Sprintf("%s: %s", v.Name, v.Type.String())
			}
		}
		return fmt.Sprintf("%s<%s>", kind.Sum, strings.Join(parts, ", "))
	default:
		return ft.Base
	}
}

// Field is a named, typed schema field with optional metadata tags.
type Field struct {
	Name string
	Type FieldType
	Tags map[string]string // arbitrary metadata forwarded to workers via bind
}

// CasesFile is one case file: the type it tests, the formats it is tested in,
// and its cases.
type CasesFile struct {
	// Name is the type's name on the wire, in the bind message and in test ids:
	// the declared name in snake_case (LineItem → line_item), the convention
	// the worker libraries' model bindings already follow for sum tags.
	Name              string
	TypeName          string   // the type as declared in the suite's .serify files
	Path              string   // the case file it was loaded from
	Formats           []string // the formats its test block names
	ReferenceLanguage string   // set by the caller (--ref, or the suite block)
	// Root is the type under test, a record or a sum: the bind message carries
	// it as the schema, and each case's value travels as a value of it.
	Root  FieldType
	Cases []TestCase
	// Oracles maps each of Formats to its comparison oracle. It is declared per
	// type because map-ness is a property of the type, not of the format: one
	// format name is shared by map-bearing and map-free types, which want
	// opposite verdicts.
	Oracles map[string]string
	// Faults holds the formats that exist only to inject a fault for --audit
	// (`fault: true`). A worker that cannot commit the fault does not register
	// the format, and that skip is harmless, so it does not need declaring.
	Faults map[string]bool
	// OneWay holds the formats whose output cannot be read back (`one_way`), a
	// hash for one: their cases have a serialize round and no deserialize round.
	OneWay map[string]bool
}

// The names of the cases a run adds: random values, and byte strings one change
// away from the reference's encodings.
const (
	RandomPrefix    = idl.RandomCases + "_"
	MalformedPrefix = idl.MalformedCases + "_"
)

// Generated reports whether a case was added by the run rather than loaded,
// and with which prefix.
func Generated(caseName string) (prefix string, ok bool) {
	for _, p := range []string{RandomPrefix, MalformedPrefix} {
		if strings.HasPrefix(caseName, p) {
			return p, true
		}
	}
	return "", false
}

// CasesSet is a collection of types tested together in one run, sharing a
// reference language. Each Type is the type one case file tests.
type CasesSet struct {
	ReferenceLanguage string
	// Types holds a CasesFile for every test block, the ones without cases
	// included until Prune drops them: random cases may still be added to them.
	Types []*CasesFile
	// Schema is the suite's .serify files as parsed.
	Schema *idl.Schema
	// Formats is every format the suite declares.
	Formats []string
	// Gaps is what each language's worker declares it cannot cover.
	Gaps map[string]Gaps
	// KnownFails maps a language to the test ids it is expected to fail, each
	// with its reason.
	KnownFails map[string]map[string]string
}

// TestIDFmt returns the id for a case within a (type, format) ("type/format/case").
func TestIDFmt(typeName, format, caseName string) string {
	return typeName + "/" + format + "/" + caseName
}

// ParseTestID splits a test id ("type/format/case") into its parts.
func ParseTestID(id string) (typeName, format, caseName string) {
	typeName, rest, _ := strings.Cut(id, "/")
	format, caseName, _ = strings.Cut(rest, "/")
	return typeName, format, caseName
}

// TestIDs returns every namespaced test id across all types in the set. Ordered
// type → case → format so each case's formats sit adjacently (this drives the
// report's row grouping); authored case order and declared format order are kept.
func (s *CasesSet) TestIDs() []string {
	var ids []string
	for _, ty := range s.Types {
		for _, tc := range ty.Cases {
			for _, f := range ty.Formats {
				if tc.RunsIn(f) {
					ids = append(ids, TestIDFmt(ty.Name, f, tc.Name))
				}
			}
		}
	}
	return ids
}

// TestCase is one case of a test: its value, decoded against the tested type,
// or, for a case with no value, the bytes its decoders must reject.
type TestCase struct {
	Name        string
	Description string // the `///` comment above the case
	Data        any    // a value of the tested type; nil when the case rejects bytes
	// Expects maps a format to the bytes the case must encode to in it, where
	// the case pins them down.
	Expects map[string]*idl.CaseBytes
	// Rejects maps a format to bytes that every worker's decoder must answer
	// with an error.
	Rejects map[string]*idl.CaseBytes
	// Source is a generated case as a .serify case would write it, which a
	// report shows when it fails so that it can be kept; empty for a case
	// loaded from the suite.
	Source string
}

// Rejecting reports whether the case has no value, only bytes to reject. Such a
// case has a deserialize round and no serialize round, in the formats it has
// bytes for alone.
func (tc TestCase) Rejecting() bool { return tc.Data == nil }

// RunsIn reports whether the case has a test in format.
func (tc TestCase) RunsIn(format string) bool {
	return !tc.Rejecting() || tc.Rejects[format] != nil
}

// WorkerManifest is worker.yaml (optional). If present it may override the
// default build/run commands for the auto-detected language. The language
// itself is always detected from marker files in the worker directory.
//
// Build is a pointer so an explicit `build: ""` (no build step) stays
// distinguishable from an absent key (use the language default).
type WorkerManifest struct {
	Build *string `yaml:"build"`
	Run   string  `yaml:"run"`
}

// LoadSuite loads the suite in dir: its .serify files, checked, every test's
// cases decoded against its type, and the gaps and known failures its
// languages declare. A test with no cases yet contributes nothing to run.
func LoadSuite(dir string) (*CasesSet, error) {
	s, err := loadSchema(dir)
	if err != nil {
		return nil, err
	}
	set := &CasesSet{Schema: s}
	if s.Suite != nil {
		if s.Suite.Reference != "" && !slices.Contains(lang.All, s.Suite.Reference) {
			return nil, fmt.Errorf("%s: reference %q is not a language (languages: %s)",
				s.Suite.Pos, s.Suite.Reference, strings.Join(lang.All, ", "))
		}
		set.ReferenceLanguage = s.Suite.Reference
	}
	for _, f := range s.Formats {
		set.Formats = append(set.Formats, f.Name)
	}
	for _, t := range s.Tests {
		cf, err := loadTest(s, t)
		if err != nil {
			return nil, err
		}
		set.Types = append(set.Types, cf)
	}
	slices.SortFunc(set.Types, func(a, b *CasesFile) int { return cmp.Compare(a.Name, b.Name) })
	if set.Gaps, err = gapsOf(s, set.Types); err != nil {
		return nil, err
	}
	if set.KnownFails, err = knownFailuresOf(s); err != nil {
		return nil, err
	}
	return set, nil
}

// Prune drops the types with no cases, and fails when none is left.
func (s *CasesSet) Prune() error {
	s.Types = slices.DeleteFunc(s.Types, func(ty *CasesFile) bool { return len(ty.Cases) == 0 })
	if len(s.Types) == 0 {
		return ErrNoTypesFound
	}
	return nil
}

// Type returns the CasesFile of the type declared as name, or nil.
func (s *CasesSet) Type(name string) *CasesFile {
	i := slices.IndexFunc(s.Types, func(ty *CasesFile) bool { return ty.TypeName == name })
	if i < 0 {
		return nil
	}
	return s.Types[i]
}

// loadTest builds the CasesFile for one test block: its formats, and its cases
// decoded against the type it tests.
func loadTest(s *idl.Schema, t *idl.Test) (*CasesFile, error) {
	root := lowerDecl(s, s.Lookup(t.Type))
	switch root.Base {
	case kind.Struct, kind.Sum, kind.Enum:
	default:
		return nil, fmt.Errorf("%s: type %s is %s; a tested type must be a record or a sum", t.Pos, t.Type, root)
	}
	cases := make([]TestCase, len(t.Cases))
	for i, c := range t.Cases {
		if prefix, ok := Generated(c.Name); ok {
			return nil, fmt.Errorf("%s: case %s: names starting %s are kept for the cases a run adds", c.Pos, c.Name, prefix)
		}
		if idl.GeneratedKind(c.Name) {
			return nil, fmt.Errorf("%s: case %s: the name is kept for a known failure of every %s case a run adds",
				c.Pos, c.Name, c.Name)
		}
		cases[i] = TestCase{Name: c.Name, Description: c.Doc}
		if c.Value == nil {
			cases[i].Rejects = byFormat(c.Rejects)
			continue
		}
		data, err := decodeValue(root, c.Value)
		if err != nil {
			return nil, err
		}
		cases[i].Data = data
		cases[i].Expects = byFormat(c.Expects)
	}
	cf := &CasesFile{
		Name:     strcase.ToSnake(t.Type),
		TypeName: t.Type,
		Path:     t.Pos.File,
		Oracles:  map[string]string{},
		Faults:   map[string]bool{},
		OneWay:   map[string]bool{},
		Root:     root,
		Cases:    cases,
	}
	for _, f := range t.Formats {
		cf.Formats = append(cf.Formats, f.Name)
		cf.Oracles[f.Name] = f.Oracle
		if f.Fault {
			cf.Faults[f.Name] = true
		}
		if f.OneWay {
			cf.OneWay[f.Name] = true
		}
	}
	return cf, nil
}

func byFormat(blocks []*idl.CaseBytes) map[string]*idl.CaseBytes {
	m := make(map[string]*idl.CaseBytes, len(blocks))
	for _, b := range blocks {
		m[b.Format] = b
	}
	return m
}

// LoadWorkerManifest reads worker.yaml from a directory, or returns nil if
// there is none. A key other than build or run is an error.
func LoadWorkerManifest(dir string) (*WorkerManifest, error) {
	path := filepath.Join(dir, "worker.yaml")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // a worker.yaml is optional
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var m WorkerManifest
	if err := dec.Decode(&m); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &m, nil
}

// Oracle names the comparison strategy applied to a format's serialize output.
const (
	// OracleBytes compares each worker's serialized bytes to the reference's,
	// byte-for-byte: the exact wire layout is part of the contract.
	OracleBytes = "bytes"
	// OracleSemantic compares by value: the reference deserializes each worker's
	// bytes and the decoded value is checked against the expected case data, so
	// wire freedom such as map entry order no longer fails.
	OracleSemantic = "semantic"
)
