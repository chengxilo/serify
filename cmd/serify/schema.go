// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

// Case-file keys, as they appear as YAML/JSON Schema keys.
const (
	keyType    = "type"
	keyFormats = "formats"
	keyCases   = "cases"
)

// defaultCasesDir is where `serify schema` looks when given no arguments.
const defaultCasesDir = "cases"

// Every generated schema is self-contained: one file per case file, with the
// definitions it uses inlined under its own `definitions` and every $ref a
// same-document `#/definitions/...` pointer.
//
// defRef is that pointer; defRefs collects the names one file actually reached
// for, so the file inlines that subset and nothing else.
func defRef(name string) string { return "#/definitions/" + name }

type defRefs map[string]bool

// defDeps are definitions that ref other definitions; adding one pulls in its
// closure.
var defDeps = map[string][]string{"bytes": {kind.Uint8}}

func (d defRefs) add(names ...string) {
	for _, n := range names {
		if n == "" || d[n] {
			continue
		}
		d[n] = true
		d.add(defDeps[n]...)
	}
}

// J is a JSON Schema fragment builder (map[string]any with chainable helpers).
type J map[string]any

func (j J) set(k string, v any) { j[k] = v }

func obj(pairs ...any) J {
	m := J{}
	for i := 0; i+1 < len(pairs); i += 2 {
		k, ok := pairs[i].(string)
		if !ok {
			return J{}
		}
		m[k] = pairs[i+1]
	}
	return m
}

var (
	String  = obj("type", "string")
	Boolean = obj("type", "boolean")
	Null    = obj("type", "null")
)

func ref(path string) J  { return obj("$ref", path) }
func optional(inner J) J { return obj("anyOf", []any{inner, Null}) }
func array(inner J) J    { return obj("type", "array", "items", inner) }
func mapOf(inner J) J    { return obj("type", "object", "additionalProperties", inner) }

func fixedArray(n int, inner J) J {
	return obj("type", "array", "minItems", n, "maxItems", n, "items", inner)
}

func object(props J, required []string) J {
	return obj("type", "object", "additionalProperties", false,
		"required", required, "properties", props)
}

func newSchemaCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schema [cases-dir...]",
		Short: "Generate JSON Schema files for case files from the suite's .serify types",
		Long: `Generate a .schema.json file for each case file, from the .serify type it
names with type:, so editors (VS Code, JetBrains) can give autocomplete and
validation of case data, refinements included.

Writes schemas to <cases>/.schemas/, removes any there that no longer belong to
a case file, and inserts a # yaml-language-server modeline into each case file.
Re-run after changing a .serify file or a case file's type: or formats:.

An optional <cases>/_config.yaml (formats: [name, ...]) declares the suite's
format universe: every case file's formats: is then validated against it, in
the generated schemas and by this command. Without it, each file's enum is
generated from its own formats: list.

Accepts multiple directories. If none given, defaults to "cases".

Examples:
  serify schema                          # generate for ./cases
  serify schema examples/appdata/cases   # single directory
  serify schema cases1 cases2 cases3     # multiple directories`,
		Args: cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			dirs := args
			if len(dirs) == 0 {
				dirs = []string{defaultCasesDir}
			}
			for _, d := range dirs {
				if err := runSchemaGen(d); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return cmd
}

func runSchemaGen(casesDir string) error {
	files, err := conf.LoadCaseFiles(casesDir)
	if err != nil {
		return fmt.Errorf("load cases: %w", err)
	}

	registry, err := conf.LoadFormatsRegistry(casesDir)
	if err != nil {
		return err
	}
	if registry != nil {
		for _, cf := range files {
			for _, f := range cf.Formats {
				if !slices.Contains(registry, f) {
					return fmt.Errorf("%s: format %q is not declared in %s (has: %s)",
						cf.Path, f, conf.SuiteConfigFile, strings.Join(registry, ", "))
				}
			}
		}
	}

	schemasDir := filepath.Join(casesDir, ".schemas")
	_ = os.MkdirAll(schemasDir, 0750)

	written := map[string]bool{}
	for _, cf := range files {
		// With a _config.yaml registry the format universe is suite-level: the
		// enum is the registry, not the formats this file happens to use.
		formats := cf.Formats
		if registry != nil {
			formats = registry
		}
		name := strings.TrimSuffix(filepath.Base(cf.Path), filepath.Ext(cf.Path))
		if err := writeSchema(casesDir, schemasDir, name, fileSchema(cf, formatsSchema(formats))); err != nil {
			return err
		}
		written[name+".schema.json"] = true
	}
	if err := pruneSchemas(schemasDir, written); err != nil {
		return err
	}

	fmt.Printf("\nWrote %d schemas to %s\n", len(files), schemasDir)
	return nil
}

// pruneSchemas removes generated schemas whose case file is gone. The
// directory is this command's own output, so nothing in it is hand-written.
func pruneSchemas(schemasDir string, keep map[string]bool) error {
	stale, err := filepath.Glob(filepath.Join(schemasDir, "*.schema.json"))
	if err != nil {
		return err
	}
	for _, p := range stale {
		if keep[filepath.Base(p)] {
			continue
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		fmt.Printf("  removed .schemas/%s (no case file)\n", filepath.Base(p))
	}
	return nil
}

// writeSchema writes one case file's schema and points the case file at it.
func writeSchema(casesDir, schemasDir, name string, schema J) error {
	if err := writeJSON(filepath.Join(schemasDir, name+".schema.json"), schema); err != nil {
		return err
	}
	_ = writeModeline(filepath.Join(casesDir, name+".yaml"), name+".schema.json")
	fmt.Printf("  %-12s → .schemas/%s.schema.json\n", name, name)
	return nil
}

// formatsSchema validates a `formats:` list. Each entry is a mapping of the
// format's name and the oracle its output is judged by, both required:
//
//	formats:
//	  - name: binary
//	    oracle: bytes
//
// A bare name is rejected here even though FormatSpec.UnmarshalYAML accepts one
// (its leniency exists only to produce a better loader error).
//
// Names come from the suite registry (_config.yaml) when one exists, else from
// the file's own declared formats; with no names at all any non-empty string
// is allowed.
func formatsSchema(formats []string) J {
	name := obj("type", "string", "minLength", 1)
	if len(formats) > 0 {
		vals := make([]any, len(formats))
		for i, f := range formats {
			vals[i] = f
		}
		name = obj("enum", vals)
	}
	entry := obj(
		"type", "object", "additionalProperties", false,
		"required", []any{"name", "oracle"},
		"properties", obj(
			"name", name,
			"oracle", obj("enum", []any{conf.OracleBytes, conf.OracleSemantic}),
			"fault", obj("type", "boolean"),
		),
	)
	return obj("type", "array", "minItems", 1, "items", entry)
}

func fileSchema(cf *conf.CasesFile, formatsJ J) J {
	used := defRefs{}
	data := fieldToSchema(used, cf.Root)
	return obj(
		"$schema", "http://json-schema.org/draft-07/schema#",
		"$comment", "AUTO-GENERATED by `serify schema`. Do not edit manually.",
		"title", "serify case file for "+cf.TypeName,
		"type", "object", "additionalProperties", false,
		// Keys starting with "_" are scratch space (YAML anchors); the loader
		// allows them, so the schema must not flag them.
		"patternProperties", obj("^_", obj()),
		"required", []any{keyType, keyFormats, keyCases},
		"properties", obj(
			keyType, obj("const", cf.TypeName),
			keyFormats, formatsJ,
			keyCases, array(obj(
				"type", "object", "additionalProperties", false,
				"required", []any{"name", "data"},
				"properties", obj("name", String, "description", String, "data", data),
			)),
		),
		"definitions", definitions(used),
	)
}

func dataSchema(used defRefs, fields []conf.Field) J {
	props := J{}
	var req []string
	for _, f := range fields {
		props[f.Name] = fieldToSchema(used, f.Type)
		req = append(req, f.Name)
	}
	return object(props, req)
}

// fieldToSchema describes a value of ft as case data writes it, refinements
// included where JSON Schema can say them.
func fieldToSchema(used defRefs, ft conf.FieldType) J {
	j := shapeSchema(used, ft)
	parts := []any{j}
	for _, r := range ft.Refine {
		if c := refinementSchema(ft, r); c != nil {
			parts = append(parts, c)
		}
	}
	if len(parts) == 1 {
		return j
	}
	return obj("allOf", parts)
}

func shapeSchema(used defRefs, ft conf.FieldType) J {
	switch ft.Base {
	case kind.Optional:
		return optional(fieldToSchema(used, *ft.Elem))
	case kind.List:
		return array(fieldToSchema(used, *ft.Elem))
	case kind.Array:
		return fixedArray(ft.ArrayN, fieldToSchema(used, *ft.Elem))
	case kind.Map:
		return mapOf(fieldToSchema(used, *ft.Elem))
	case kind.Struct:
		return dataSchema(used, ft.Fields)
	case kind.Enum:
		vals := make([]any, len(ft.Values))
		for i, v := range ft.Values {
			vals[i] = v
		}
		return obj("enum", vals)
	case kind.Bytes:
		used.add(kind.Bytes)
		return ref(defRef(kind.Bytes))
	case kind.Sum:
		return sumSchema(used, ft.Variants)
	default:
		j, name := scalarSchema(ft.Base)
		used.add(name)
		return j
	}
}

// refinementSchema is the JSON Schema form of one refinement, or nil where
// JSON Schema has no way to say it (`finite`: a JSON number is finite anyway).
// A union of ranges becomes an anyOf. Bounds on a 64/128-bit integer constrain
// its number form only; the loader checks the quoted form.
func refinementSchema(ft conf.FieldType, r *idl.Refinement) J {
	var alts []any
	for _, rg := range r.Ranges {
		switch ft.Base {
		case kind.String:
			alts = append(alts, bounds("minLength", "maxLength", rg))
		case kind.List, kind.Array:
			alts = append(alts, bounds("minItems", "maxItems", rg))
		case kind.Map:
			alts = append(alts, bounds("minProperties", "maxProperties", rg))
		case kind.Bytes:
			hex := obj("type", "string", "pattern", hexLengthPattern(rg))
			list := bounds("minItems", "maxItems", rg)
			list.set("type", "array")
			alts = append(alts, obj("anyOf", []any{hex, list}))
		default:
			alts = append(alts, bounds("minimum", "maximum", rg))
		}
	}
	var c J
	switch len(alts) {
	case 0:
		c = J{}
	case 1:
		c = alts[0].(J)
	default:
		c = obj("anyOf", alts)
	}
	if r.Pattern != nil {
		c.set("pattern", r.Pattern.String())
	}
	if len(c) == 0 {
		return nil
	}
	return c
}

func bounds(minKey, maxKey string, rg idl.Range) J {
	j := J{}
	if rg.Lo != nil {
		j.set(minKey, json.Number(rg.Lo.String()))
	}
	if rg.Hi != nil {
		j.set(maxKey, json.Number(rg.Hi.String()))
	}
	return j
}

func hexLengthPattern(rg idl.Range) string {
	lo, hi := "0", ""
	if rg.Lo != nil {
		lo = rg.Lo.String()
	}
	if rg.Hi != nil {
		hi = rg.Hi.String()
	}
	return fmt.Sprintf("^([0-9a-fA-F]{2}){%s,%s}$", lo, hi)
}

// sumSchema describes a sum value as it is written in case data. There are two
// spellings and the loader is strict about which one applies where: an arm
// without a payload is written bare, as just its tag, while an arm carrying a
// payload must be a single-key mapping {tag: payload}. Writing a payload arm
// bare ("arm %q needs a payload"), naming an unknown tag, or naming two arms at
// once are all load errors, so none of them validate here either.
func sumSchema(used defRefs, variants []conf.Variant) J {
	var units []any
	tagged := J{}
	for _, v := range variants {
		if v.Type == nil {
			units = append(units, v.Name)
			tagged[v.Name] = Null
			continue
		}
		tagged[v.Name] = fieldToSchema(used, *v.Type)
	}
	mapping := obj(
		"type", "object", "additionalProperties", false,
		"minProperties", 1, "maxProperties", 1,
		"properties", tagged,
	)
	if len(units) == 0 {
		return mapping
	}
	return obj("oneOf", []any{obj("enum", units), mapping})
}

// scalarSchema maps a serify scalar type name to its JSON Schema form, and
// names the definition that form refs (empty when it is written inline, so the
// caller can record it without a special case).
var scalarSchema = func() func(string) (J, string) {
	m := make(map[string]J, len(kind.Scalars))
	refs := make(map[string]string, len(kind.Scalars))
	for _, s := range kind.Scalars {
		switch s {
		case kind.Bytes:
			// handled before scalarSchema is called
		case kind.Bool:
			m[s] = Boolean
		case kind.String:
			m[s] = String
		case kind.Float32, kind.Float64:
			m[s] = obj("type", "number",
				"description", "YAML float; .nan/.inf/-.inf are accepted for binary-only types.")
		default:
			m[s] = ref(defRef(s))
			refs[s] = s
		}
	}
	return func(base string) (J, string) {
		if j, ok := m[base]; ok {
			return j, refs[base]
		}
		return String, ""
	}
}()

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	// Skip write if unchanged — avoid editor reload churn.
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, b) {
		return nil
	}
	return os.WriteFile(path, b, 0600)
}

func writeModeline(yamlPath, schemaFile string) error {
	raw, err := os.ReadFile(yamlPath)
	if err != nil {
		return err
	}
	want := fmt.Sprintf("# yaml-language-server: $schema=.schemas/%s", schemaFile)
	content := string(raw)
	if strings.Contains(content, want) {
		return nil
	}
	// An existing modeline is rewritten where it stands. Stripping and
	// re-inserting instead would shuffle it to the bottom of the file's
	// hand-written header prose every time its target changes.
	var filtered []string
	replaced := false
	for line := range strings.SplitSeq(content, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "# yaml-language-server:") {
			filtered = append(filtered, line)
			continue
		}
		if !replaced {
			filtered = append(filtered, want)
			replaced = true
		}
	}
	out := filtered
	if !replaced {
		// No modeline yet: insert after the last leading #-comment line
		// (license header).
		insertAt := 0
		for i, line := range filtered {
			if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				break
			}
			insertAt = i + 1
		}
		out = slices.Insert(filtered, insertAt, want)
	}
	// #nosec G703 -- yamlPath is the case file we just read above, under a cases
	// dir the developer named on their own command line. There is no privilege
	// boundary here to traverse across.
	return os.WriteFile(yamlPath, []byte(strings.Join(out, "\n")), 0600)
}

// definitions returns the `definitions` block for one file: the subset of the
// catalogue that file reached for, so a change to one scalar's bounds rewrites
// only the schemas that spell that scalar.
func definitions(used defRefs) J {
	out := J{}
	for name, def := range allDefinitions {
		if used[name] {
			out.set(name, def)
		}
	}
	return out
}

// allDefinitions is every definition a generated schema may inline: scalar
// bounds and the two spellings of bytes.
var allDefinitions = func() J {
	defs := J{}

	for _, s := range []struct {
		name     string
		min, max int64
	}{
		{"int8", -128, 127}, {"int16", -32768, 32767}, {"int32", -2147483648, 2147483647},
		{"uint8", 0, 255}, {"uint16", 0, 65535}, {"uint32", 0, 4294967295},
	} {
		defs.set(s.name, obj("type", "integer", "minimum", s.min, "maximum", s.max))
	}
	// 64/128-bit integers: the loader decodes these schema-directed from the
	// literal text (exact at any size), so both a bare integer literal and a
	// quoted decimal string are valid. Bounds apply to the integer form,
	// the pattern to the string form.
	defs.set("int64", J{
		"type":    []any{"integer", "string"},
		"minimum": json.Number("-9223372036854775808"),
		"maximum": json.Number("9223372036854775807"),
		"pattern": "^-?[0-9]{1,19}$",
	})
	defs.set("uint64", J{
		"type":    []any{"integer", "string"},
		"minimum": json.Number("0"),
		"maximum": json.Number("18446744073709551615"),
		"pattern": "^[0-9]{1,20}$",
	})
	defs.set("int128", J{
		"type":    []any{"integer", "string"},
		"minimum": json.Number("-170141183460469231731687303715884105728"),
		"maximum": json.Number("170141183460469231731687303715884105727"),
		"pattern": "^-?[0-9]{1,39}$",
	})
	defs.set("uint128", J{
		"type":    []any{"integer", "string"},
		"minimum": json.Number("0"),
		"maximum": json.Number("340282366920938463463374607431768211455"),
		"pattern": "^[0-9]{1,39}$",
	})

	defs.set("bytes", obj("anyOf", []any{
		obj("type", "string", "pattern", "^([0-9a-fA-F]{2})*$", "description", "hex string"),
		obj("type", "array", "items", ref(defRef(kind.Uint8)), "description", "byte array, e.g. [0xde, 0xad]"),
	}))

	return defs
}()
