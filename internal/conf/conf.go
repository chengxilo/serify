// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/iancoleman/strcase"
	"gopkg.in/yaml.v3"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// ErrNoTypesFound is returned by LoadSuite when a directory has no tested types.
var ErrNoTypesFound = errors.New("no case files found")

const (
	extYAML     = ".yaml"
	errWrapFmt  = "%s: %w"
	errParseFmt = "parse %s: %w"
)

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
	Name     string     // the declared name of a struct, enum or sum, for messages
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
	case kind.List:
		return fmt.Sprintf("%s<%s>", kind.List, ft.Elem)
	case kind.Array:
		return fmt.Sprintf("%s<%s,%d>", kind.Array, ft.Elem, ft.ArrayN)
	case kind.Map:
		return fmt.Sprintf("%s<%s,%s>", kind.Map, ft.Key, ft.Elem)
	case kind.Enum:
		// Self-describing, like list<T>: the worker gets the variants so it can
		// derive an ordinal. The value itself still travels as the variant name.
		return fmt.Sprintf("%s<%s>", kind.Enum, strings.Join(ft.Values, ","))
	case kind.Sum:
		parts := make([]string, len(ft.Variants))
		for i, v := range ft.Variants {
			if v.Type == nil {
				parts[i] = v.Name // unit variant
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
	Formats           []string // serialization formats to test this type with (yaml `formats:`)
	ReferenceLanguage string   // set by the caller (--ref, or the suite _config.yaml)
	// Root is the type under test; Schema is the field list the wire's bind
	// message carries for it — Root's own fields for a record, Root under the
	// single field `value` for a sum.
	Root   FieldType
	Schema []Field
	Cases  []TestCase // yaml `cases:`
	// Oracles maps each of Formats to its comparison oracle. It is declared per
	// type because map-ness is a property of the type, not of the format: one
	// format name is shared by map-bearing and map-free types, which want
	// opposite verdicts.
	Oracles map[string]string
}

// OracleFor returns the comparison oracle this type declared for a format.
func (cf *CasesFile) OracleFor(format string) string {
	return cf.Oracles[format]
}

// CasesSet is a collection of types tested together in one run, sharing a
// reference language. Each Type is the type one case file tests.
type CasesSet struct {
	ReferenceLanguage string
	Types             []*CasesFile
}

// TestIDFmt returns the id for a case within a (type, format) ("type/format/case").
func TestIDFmt(typeName, format, caseName string) string {
	return typeName + "/" + format + "/" + caseName
}

// TestIDs returns every namespaced test id across all types in the set. Ordered
// type → case → format so each case's formats sit adjacently (this drives the
// report's row grouping); authored case order and declared format order are kept.
func (s *CasesSet) TestIDs() []string {
	var ids []string
	for _, ty := range s.Types {
		for _, tc := range ty.Cases {
			for _, f := range ty.Formats {
				ids = append(ids, TestIDFmt(ty.Name, f, tc.Name))
			}
		}
	}
	return ids
}

type TestCase struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	Data        map[string]any `yaml:"data"`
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

// KnownFailure is one entry in known_failures/<lang>.yaml.
type KnownFailure struct {
	TestID string `yaml:"test_id"`
	Reason string `yaml:"reason"`
	Issue  string `yaml:"issue"`
}

type KnownFailuresFile struct {
	KnownFailures []KnownFailure `yaml:"known_failures"`
}

// LoadCases loads a single case file, against the .serify files beside it.
func LoadCases(path string) (*CasesFile, error) {
	s, err := loadSchema(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	return loadCaseFile(path, s)
}

// loadCaseFile parses one case file: the `type:` it tests, its `formats:`, and
// its `cases:`, whose data is decoded against that type.
func loadCaseFile(path string, s *idl.Schema) (*CasesFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if err := checkKeys(path, raw); err != nil {
		return nil, err
	}
	var tmp struct {
		Type    string        `yaml:"type"`
		Formats []FormatSpec  `yaml:"formats"`
		Cases   []rawTestCase `yaml:"cases"`
	}
	if err := yaml.Unmarshal(raw, &tmp); err != nil {
		return nil, fmt.Errorf(errParseFmt, path, err)
	}
	if tmp.Type == "" {
		return nil, fmt.Errorf("%s: missing `type:`, the .serify type this file tests", path)
	}
	d := s.Lookup(tmp.Type)
	if d == nil {
		return nil, fmt.Errorf("%s: type %s is not declared in any .serify file of this suite", path, tmp.Type)
	}
	root := lowerDecl(s, d)
	var schema []Field
	switch root.Base {
	case kind.Struct:
		schema = root.Fields
	case kind.Sum, kind.Enum:
		schema = []Field{{Name: sumValueKey, Type: root}}
	default:
		return nil, fmt.Errorf("%s: type %s is %s; a tested type must be a record or a sum", path, tmp.Type, root)
	}

	// Decode each case's data schema-directed (see casedata.go): 64/128-bit
	// integer fields are parsed exactly from their literal text instead of
	// letting yaml.v3 guess a Go type and degrade big values to float64.
	cases := make([]TestCase, len(tmp.Cases))
	for i, rc := range tmp.Cases {
		data, err := decodeRoot(root, &rc.Data)
		if err != nil {
			return nil, fmt.Errorf("%s case %q: %w", tmp.Type, rc.Name, err)
		}
		cases[i] = TestCase{Name: rc.Name, Description: rc.Description, Data: data}
	}

	formats := make([]string, len(tmp.Formats))
	oracles := make(map[string]string, len(tmp.Formats))
	for i, f := range tmp.Formats {
		if f.Oracle == "" {
			return nil, fmt.Errorf(
				"%s: format %q must declare an oracle (%q or %q):\n  formats:\n    - name: %s\n      oracle: %s",
				path, f.Name, OracleBytes, OracleSemantic, f.Name, OracleBytes)
		}
		if f.Oracle != OracleBytes && f.Oracle != OracleSemantic {
			return nil, fmt.Errorf("%s: format %q has unknown oracle %q (want %q or %q)",
				path, f.Name, f.Oracle, OracleBytes, OracleSemantic)
		}
		formats[i] = f.Name
		oracles[f.Name] = f.Oracle
	}

	cf := &CasesFile{
		Name:     strcase.ToSnake(tmp.Type),
		TypeName: tmp.Type,
		Path:     path,
		Formats:  formats,
		Oracles:  oracles,
		Root:     root,
		Schema:   schema,
		Cases:    cases,
	}
	if err := cf.validate(); err != nil {
		return nil, err
	}
	return cf, nil
}

// LoadCaseFiles loads every case file in dir — each non-_-prefixed *.yaml —
// against the .serify files beside them, including files with no cases yet.
func LoadCaseFiles(dir string) ([]*CasesFile, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: cases path must be a directory holding .serify and case files", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && !strings.HasPrefix(name, "_") && strings.HasSuffix(name, extYAML) {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf(errWrapFmt, dir, ErrNoTypesFound)
	}
	s, err := loadSchema(dir)
	if err != nil {
		return nil, err
	}

	var files []*CasesFile
	tested := map[string]string{}
	for _, p := range paths {
		cf, err := loadCaseFile(p, s)
		if err != nil {
			return nil, err
		}
		if prev, dup := tested[cf.Name]; dup {
			return nil, fmt.Errorf("%s and %s both test %s", prev, p, cf.TypeName)
		}
		tested[cf.Name] = p
		files = append(files, cf)
	}
	slices.SortFunc(files, func(a, b *CasesFile) int { return cmp.Compare(a.Name, b.Name) })
	return files, nil
}

// LoadSuite loads the types a directory tests, with the suite's _config.yaml.
// A case file with no cases yet contributes nothing to run.
func LoadSuite(dir string) (*CasesSet, error) {
	files, err := LoadCaseFiles(dir)
	if err != nil {
		return nil, err
	}
	var types []*CasesFile
	for _, cf := range files {
		if len(cf.Cases) > 0 {
			types = append(types, cf)
		}
	}
	if len(types) == 0 {
		return nil, fmt.Errorf(errWrapFmt, dir, ErrNoTypesFound)
	}
	sc, err := LoadSuiteConfig(dir)
	if err != nil {
		return nil, err
	}
	return &CasesSet{Types: types, ReferenceLanguage: sc.ReferenceLanguage}, nil
}

// validate checks a case file's cases against its formats.
func (cf *CasesFile) validate() error {
	if len(cf.Cases) > 0 && len(cf.Formats) == 0 {
		return fmt.Errorf(
			"type %s: must declare at least one format (add a `formats:` list, e.g. `formats: [binary]`)",
			cf.TypeName,
		)
	}
	seen := make(map[string]bool, len(cf.Cases))
	for _, tc := range cf.Cases {
		if tc.Name == "" {
			return fmt.Errorf("type %s: a test case is missing its name", cf.TypeName)
		}
		if seen[tc.Name] {
			return fmt.Errorf("type %s: case %q appears twice, and a test id must name one case", cf.TypeName, tc.Name)
		}
		seen[tc.Name] = true
	}
	return nil
}

// LoadWorkerManifest reads worker.yaml from a directory. Returns nil (no error)
// if the file does not exist; returns an error only on parse failures.
func LoadWorkerManifest(dir string) (*WorkerManifest, error) {
	path := filepath.Join(dir, "worker.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil //nolint:nilnil // sentinel error not appropriate: builder.go caller checks err != nil
		}
		return nil, err
	}
	var m WorkerManifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf(errParseFmt, path, err)
	}
	return &m, nil
}

// SuiteConfigFile is the optional per-suite configuration: the format-name
// universe every case file must pick from, and the reference language the run
// compares against. It is "_"-prefixed so LoadSuite and schema generation skip
// it as a case file.
const SuiteConfigFile = "_config.yaml"

type suiteConfigFile struct {
	// ReferenceLanguage is the suite's own answer to --ref, which still wins
	// when passed.
	ReferenceLanguage string       `yaml:"reference_language"`
	Formats           []FormatSpec `yaml:"formats"`
}

// suiteConfigKeys is every key _config.yaml accepts; anything else is a load
// error rather than a silently-ignored setting.
var suiteConfigKeys = map[string]bool{"reference_language": true, "formats": true}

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

// FormatSpec is one entry in a case file's `formats:` list — the format's name
// and the oracle its output is judged by:
//
//	formats:
//	  - name: binary
//	    oracle: bytes
//
// A bare name still parses, leaving Oracle empty, so the caller can report a
// missing oracle against the format it belongs to.
type FormatSpec struct {
	Name   string
	Oracle string
}

// UnmarshalYAML accepts either a scalar (bare format name — no oracle, which
// the caller rejects) or a mapping ({name, oracle}).
func (f *FormatSpec) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		f.Name = node.Value
		return nil
	}
	var tmp struct {
		Name   string `yaml:"name"`
		Oracle string `yaml:"oracle"`
	}
	if err := node.Decode(&tmp); err != nil {
		return err
	}
	if tmp.Name == "" {
		return fmt.Errorf("format entry: missing name")
	}
	f.Name, f.Oracle = tmp.Name, tmp.Oracle
	return nil
}

// loadOptionalYAML unmarshals <path> into a T. A missing file is not an error;
// the bool reports it, so a caller can tell it apart from an empty file.
func loadOptionalYAML[T any](path string) (T, bool, error) {
	var v T
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return v, false, nil
	}
	if err != nil {
		return v, false, err
	}
	if err := yaml.Unmarshal(raw, &v); err != nil {
		return v, false, fmt.Errorf(errParseFmt, path, err)
	}
	return v, true, nil
}

// SuiteConfig is <dir>/_config.yaml, already validated. A suite with no such
// file yields the zero value: no format restriction, no declared reference.
type SuiteConfig struct {
	ReferenceLanguage string
	// Formats is the declared format-name universe, names only; the oracle is a
	// property of the (type, format) pair and lives in each case file (see
	// CasesFile.Oracles). Nil means no restriction.
	Formats []string
}

// LoadSuiteConfig reads and validates <dir>/_config.yaml. A missing file is not
// an error — the suite simply declares nothing.
func LoadSuiteConfig(dir string) (SuiteConfig, error) {
	path := filepath.Join(dir, SuiteConfigFile)

	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return SuiteConfig{}, nil
	}
	if err != nil {
		return SuiteConfig{}, err
	}
	var keys map[string]yaml.Node
	if err := yaml.Unmarshal(raw, &keys); err != nil {
		return SuiteConfig{}, fmt.Errorf(errParseFmt, path, err)
	}
	for k := range keys {
		if !suiteConfigKeys[k] {
			return SuiteConfig{}, fmt.Errorf("%s: unknown key %q (want reference_language or formats)", path, k)
		}
	}

	var sc suiteConfigFile
	if err := yaml.Unmarshal(raw, &sc); err != nil {
		return SuiteConfig{}, fmt.Errorf(errParseFmt, path, err)
	}

	out := SuiteConfig{ReferenceLanguage: sc.ReferenceLanguage}
	if _, declared := keys["formats"]; declared {
		if len(sc.Formats) == 0 {
			return SuiteConfig{}, fmt.Errorf("%s: formats list is empty", path)
		}
		out.Formats = make([]string, len(sc.Formats))
		for i, f := range sc.Formats {
			if f.Oracle != "" {
				return SuiteConfig{}, fmt.Errorf(
					"%s: format %q declares an oracle; oracles belong in each case file's formats: list, not here",
					path, f.Name)
			}
			out.Formats[i] = f.Name
		}
	}
	return out, nil
}

// LoadFormatsRegistry returns just the declared format-name universe, or nil if
// the suite declares none.
func LoadFormatsRegistry(dir string) ([]string, error) {
	sc, err := LoadSuiteConfig(dir)
	if err != nil {
		return nil, err
	}
	return sc.Formats, nil
}

// ExpectedSkips declares the coverage a worker is *allowed* to be missing.
// Without it a SKIP is invisible: a renamed type or a dropped registration
// silently turns green instead of failing, so lost coverage never surfaces.
//
//	types:      whole conformance types this SDK has no code for (both directions)
//	operations: per-direction type lists, e.g. deserialize: [a, b]
//
// There is deliberately no per-format granularity and no wildcards: a blanket
// "deserialize" would re-hide the regressions this guards against.
type ExpectedSkips struct {
	Types      []string            `yaml:"types"`
	Operations map[string][]string `yaml:"operations"`
}

// Covers reports whether a SKIP of typeName/op was declared.
func (e ExpectedSkips) Covers(typeName, op string) bool {
	return slices.Contains(e.Types, typeName) || slices.Contains(e.Operations[op], typeName)
}

// LoadExpectedSkips reads <dir>/<lang>.yaml. A missing file means "this worker
// is expected to cover everything", so any skip it reports is unexpected.
func LoadExpectedSkips(dir, lang string) (ExpectedSkips, error) {
	es, _, err := loadOptionalYAML[ExpectedSkips](filepath.Join(dir, lang+extYAML))
	return es, err
}

// LoadKnownFailures reads known_failures/<lang>.yaml, returns empty slice if not found.
func LoadKnownFailures(dir, lang string) ([]KnownFailure, error) {
	kf, _, err := loadOptionalYAML[KnownFailuresFile](filepath.Join(dir, lang+extYAML))
	if err != nil {
		return nil, err
	}
	return kf.KnownFailures, nil
}
