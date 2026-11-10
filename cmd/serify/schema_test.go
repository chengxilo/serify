// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSchemaGen_FileLevelStructure(t *testing.T) {
	dir := t.TempDir()

	mustWrite(t, filepath.Join(dir, "people.serify"), "type Person = { id: uint64, name: string }\n")
	mustWrite(t, filepath.Join(dir, "person.yaml"), `
type: Person
formats:
  - name: binary
    oracle: bytes
cases:
  - name: alice
    data:
      id: 1
      name: "Alice"
`)

	require.NoError(t, runSchemaGen(dir), "runSchemaGen")

	sd := filepath.Join(dir, ".schemas")
	require.DirExists(t, sd, ".schemas/ not created")

	// One file per case file and nothing else: the definitions live inside each
	// schema, so there is no shared defs file to resolve.
	entries, err := os.ReadDir(sd)
	require.NoError(t, err, "read .schemas")
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	assert.Equal(t, []string{"person.schema.json"}, names, ".schemas must hold exactly one schema per case file")

	person := readSchema(t, dir, "person")

	// The schema carries the definitions it refs — and only those, so editing
	// one scalar's bounds does not rewrite every type's schema.
	d := person["definitions"].(map[string]any)
	assert.Contains(t, d, "uint64")
	for _, name := range []string{"int128", "bytes", "uint8"} {
		assert.NotContains(t, d, name, "definition %q is not used by this type and must not be inlined", name)
	}
	assert.Equal(t, "#/definitions/uint64", dataProps(person)["id"].(map[string]any)["$ref"],
		"a scalar must ref this file's own definitions, not another document")

	assert.Equal(t, "object", person["type"], "top-level schema must be object")
	props := person["properties"].(map[string]any)
	assert.ElementsMatch(t, []string{"type", "formats", "cases"}, keys(props))
	assert.Equal(t, "Person", props["type"].(map[string]any)["const"], "type: must name the type the schema was generated from")
	assert.ElementsMatch(t, []any{"type", "formats", "cases"}, person["required"])

	// A formats entry is a {name, oracle} mapping, both required — the shape the
	// loader demands. The name enum is generated from the file's own formats:.
	fitems := props["formats"].(map[string]any)["items"].(map[string]any)
	assert.Equal(t, "object", fitems["type"], "a formats entry must be a mapping, got %v", fitems)
	assert.ElementsMatch(t, []any{"name", "oracle"}, fitems["required"])
	fprops := fitems["properties"].(map[string]any)
	assert.Equal(t, []any{"binary"}, fprops["name"].(map[string]any)["enum"])
	assert.Equal(t, []any{"bytes", "semantic"}, fprops["oracle"].(map[string]any)["enum"])

	casesProps := props["cases"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	assert.ElementsMatch(t, []string{"name", "description", "data"}, keys(casesProps))
	assert.ElementsMatch(t, []string{"id", "name"}, keys(dataProps(person)))

	yamlB, err := os.ReadFile(filepath.Join(dir, "person.yaml"))
	require.NoError(t, err, "read person.yaml")
	assert.Contains(t, string(yamlB), "# yaml-language-server: $schema=.schemas/person.schema.json", "missing modeline for person.yaml")
}

func TestSchemaGen_FormatsRegistry(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "_config.yaml"), "formats:\n  - binary\n  - json\n")
	mustWrite(t, filepath.Join(dir, "people.serify"), "type Person = { id: uint64 }\n")
	mustWrite(t, filepath.Join(dir, "person.yaml"), `
type: Person
formats:
  - name: binary
    oracle: bytes
cases:
  - name: alice
    data:
      id: 1
`)

	require.NoError(t, runSchemaGen(dir), "runSchemaGen")

	// The registry, not the file's own formats:, becomes the enum — person.yaml
	// declares only binary but the suite allows json too.
	person := readSchema(t, dir, "person")
	f := person["properties"].(map[string]any)["formats"].(map[string]any)
	enum := f["items"].(map[string]any)["properties"].(map[string]any)["name"].(map[string]any)["enum"].([]any)
	assert.Equal(t, []any{"binary", "json"}, enum, "registry enum = %v, want [binary json]", enum)
}

func TestSchemaGen_FormatsRegistryViolation(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "_config.yaml"), "formats:\n  - binary\n")
	mustWrite(t, filepath.Join(dir, "people.serify"), "type Person = { id: uint64 }\n")
	mustWrite(t, filepath.Join(dir, "person.yaml"), `
type: Person
formats:
  - name: xml
    oracle: bytes
cases:
  - name: alice
    data:
      id: 1
`)

	err := runSchemaGen(dir)
	require.Error(t, err, "expected error for format not in _config.yaml")
	assert.Contains(t, err.Error(), `"xml"`, "error should name the format and the registry, got: %v", err)
	assert.Contains(t, err.Error(), "_config.yaml", "error should name the format and the registry, got: %v", err)
}

// A schema is named after its case file, not its type: the editor finds it
// through the case file's modeline. One whose case file is gone is removed.
func TestSchemaGen_NamesAndPrunes(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "shop.serify"), "type LineItem = { sku: string }\ntype Pet = { name: string }\n")
	mustWrite(t, filepath.Join(dir, "items.yaml"), "type: LineItem\nformats:\n  - name: binary\n    oracle: bytes\n"+
		"cases:\n  - name: one\n    data:\n      sku: a\n")
	// No cases yet: the author is about to write some, which is when the
	// editor's help is wanted most.
	mustWrite(t, filepath.Join(dir, "pet.yaml"), "type: Pet\nformats:\n  - name: binary\n    oracle: bytes\n")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".schemas"), 0o750))
	mustWrite(t, filepath.Join(dir, ".schemas", "address.schema.json"), "{}\n")

	require.NoError(t, runSchemaGen(dir), "runSchemaGen")

	entries, err := os.ReadDir(filepath.Join(dir, ".schemas"))
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	assert.Equal(t, []string{"items.schema.json", "pet.schema.json"}, names)
	assert.Equal(t, "LineItem", readSchema(t, dir, "items")["properties"].(map[string]any)["type"].(map[string]any)["const"])
}

func TestSchemaGen_ModelineUpdate(t *testing.T) {
	dir := t.TempDir()

	mustWrite(t, filepath.Join(dir, "rec.serify"), "type Rec = { id: uint64 }\n")
	mustWrite(t, filepath.Join(dir, "rec.yaml"), `
# yaml-language-server: $schema=.schemas/old.schema.json
type: Rec
formats:
  - name: binary
    oracle: bytes
cases:
  - name: one
    data:
      id: 1
`)
	require.NoError(t, runSchemaGen(dir), "first run")

	yamlB, _ := os.ReadFile(filepath.Join(dir, "rec.yaml"))
	assert.NotContains(t, string(yamlB), "old.schema.json", "stale modeline must be replaced")
	assert.Contains(t, string(yamlB), "rec.schema.json", "current modeline must be present")

	// Second run with correct modeline already present — must be idempotent.
	require.NoError(t, runSchemaGen(dir), "second run")
	yamlB2, _ := os.ReadFile(filepath.Join(dir, "rec.yaml"))
	assert.Equal(t, 1, strings.Count(string(yamlB2), "# yaml-language-server:"), "modeline must not be duplicated")
}

func TestSchemaGen_AllTypeForms(t *testing.T) {
	dir := t.TempDir()

	mustWrite(t, filepath.Join(dir, "all.serify"), `
type All = {
  u8: uint8, u16: uint16, u32: uint32, u64: uint64,
  i8: int8, i16: int16, i32: int32, i64: int64,
  u128: uint128, i128: int128, f32: float32, f64: float64,
  b: bool, s: string, raw: bytes,
  opt: option<string>, lst: list<uint32>, arr: list<uint8>[4], mp: map<string, uint32>,
}
`)
	mustWrite(t, filepath.Join(dir, "all.yaml"), `
type: All
formats:
  - name: binary
    oracle: bytes
cases:
  - name: basic
    data:
      u8: 42
      u16: 1024
      u32: 100000
      u64: 1
      i8: -10
      i16: -500
      i32: -100000
      i64: -1
      u128: "0"
      i128: "0"
      f32: 1.0
      f64: 2.0
      b: true
      s: "hello"
      raw: "deadbeef"
      opt: null
      lst: [1, 2]
      arr: [1, 2, 3, 4]
      mp: {}
`)
	require.NoError(t, runSchemaGen(dir), "runSchemaGen")
	props := dataProps(readSchema(t, dir, "all"))

	checks := map[string]struct{ hasRef, hasAnyOf bool }{
		"u8":   {hasRef: true},
		"u16":  {hasRef: true},
		"u128": {hasRef: true},
		"i64":  {hasRef: true},
		"f32":  {},
		"b":    {},
		"s":    {},
		"raw":  {hasRef: true},
		"opt":  {hasAnyOf: true},
		"lst":  {},
		"arr":  {},
		"mp":   {},
	}
	for field, expect := range checks {
		if !assert.Contains(t, props, field, "field %q missing from data schema", field) {
			continue
		}
		fm := props[field].(map[string]any)
		if expect.hasRef {
			assert.NotNil(t, fm["$ref"], "field %q: expected $ref, got %v", field, fm)
		}
		if expect.hasAnyOf {
			assert.NotNil(t, fm["anyOf"], "field %q: expected anyOf, got %v", field, fm)
		}
	}

	arrF := props["arr"].(map[string]any)
	assert.Equal(t, float64(4), arrF["minItems"], "list<uint8>[4]: expected minItems=maxItems=4, got %v", arrF)
	assert.Equal(t, float64(4), arrF["maxItems"], "list<uint8>[4]: expected minItems=maxItems=4, got %v", arrF)
}

// A sum field has two spellings in case data and the loader distinguishes them:
// a unit arm is written bare, a payload arm as a single-key mapping.
func TestSchemaGen_SumField(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "note.serify"), `
type Channel = silent | sms(string) | push(uint64)
type Note    = { channel: Channel }
`)
	mustWrite(t, filepath.Join(dir, "note.yaml"), `
type: Note
formats:
  - name: binary
    oracle: bytes
cases:
  - name: quiet
    data:
      channel: silent
`)
	mustWrite(t, filepath.Join(dir, "channel.yaml"), `
type: Channel
formats:
  - name: binary
    oracle: bytes
cases:
  - name: text
    data: { sms: hi }
`)

	require.NoError(t, runSchemaGen(dir), "runSchemaGen")

	ch := dataProps(readSchema(t, dir, "note"))["channel"].(map[string]any)
	branches, ok := ch["oneOf"].([]any)
	require.True(t, ok, "a sum with unit arms needs both spellings, got %v", ch)
	require.Len(t, branches, 2, "expected the bare-tag and single-key-mapping branches, got %v", branches)

	// Only the unit arm may be written bare: `channel: sms` is a load error
	// ("arm %q needs a payload"), so it must not validate either.
	bare := branches[0].(map[string]any)
	assert.Equal(t, []any{"silent"}, bare["enum"], "the bare form must list unit arms only, got %v", bare["enum"])

	mapping := branches[1].(map[string]any)
	assert.Equal(t, float64(1), mapping["maxProperties"], "a sum value names exactly one arm, got %v", mapping)
	assert.Equal(t, false, mapping["additionalProperties"], "an unknown tag is a load error and must not validate, got %v", mapping)

	tags := mapping["properties"].(map[string]any)
	assert.ElementsMatch(t, []string{"silent", "sms", "push"}, keys(tags))
	assert.Equal(t, "null", tags["silent"].(map[string]any)["type"], "a unit arm's payload in the mapping form is null")
	assert.Equal(t, "string", tags["sms"].(map[string]any)["type"], "sms carries a string payload")

	// A sum under test is written directly, with no `value:` wrapper: the
	// wrapper is the wire's, not the case file's.
	data := caseData(readSchema(t, dir, "channel"))
	assert.Contains(t, data, "oneOf", "the data of a tested sum is the sum itself, got %v", data)
}

func TestSchemaGen_Refinements(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "r.serify"), `
type R = {
  pct:  uint8[0..100],
  char: uint32[0..0xD7FF, 0xE000..0x10FFFF],
  code: string[3] ~ /[A-Z]+/,
  tags: list<string>[..8],
  id:   bytes[16],
  pin:  option<uint16[1..9999]>,
}
`)
	mustWrite(t, filepath.Join(dir, "r.yaml"), "type: R\nformats:\n  - name: binary\n    oracle: bytes\n")
	require.NoError(t, runSchemaGen(dir), "runSchemaGen")
	props := dataProps(readSchema(t, dir, "r"))

	refined := func(field string) map[string]any {
		all, ok := props[field].(map[string]any)["allOf"].([]any)
		require.True(t, ok, "%s: a refined type is its shape allOf its refinement, got %v", field, props[field])
		require.Len(t, all, 2, field)
		return all[1].(map[string]any)
	}
	assert.Equal(t, map[string]any{"minimum": float64(0), "maximum": float64(100)}, refined("pct"))
	assert.Len(t, refined("char")["anyOf"], 2, "a union of ranges is an anyOf")
	assert.Equal(t, map[string]any{"minLength": float64(3), "maxLength": float64(3), "pattern": "^(?:[A-Z]+)$"}, refined("code"))
	assert.Equal(t, map[string]any{"maxItems": float64(8)}, refined("tags"))
	idAlts := refined("id")["anyOf"].([]any)
	assert.Equal(t, "^([0-9a-fA-F]{2}){16,16}$", idAlts[0].(map[string]any)["pattern"], "the hex form counts two digits per byte")
	assert.Equal(t, float64(16), idAlts[1].(map[string]any)["minItems"])

	pin := props["pin"].(map[string]any)["anyOf"].([]any)[0].(map[string]any)
	assert.Contains(t, pin, "allOf", "an option's element keeps its refinement")
}

func TestSchemaGen_RejectsEmptyDir(t *testing.T) {
	dir := t.TempDir()
	err := runSchemaGen(dir)
	assert.Error(t, err, "expected error for empty directory")
}

func readSchema(t *testing.T, dir, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".schemas", name+".schema.json"))
	require.NoError(t, err, name+".schema.json")
	var s map[string]any
	require.NoError(t, json.Unmarshal(b, &s), "unmarshal "+name+".schema.json")
	return s
}

func caseData(schema map[string]any) map[string]any {
	c := schema["properties"].(map[string]any)["cases"].(map[string]any)
	return c["items"].(map[string]any)["properties"].(map[string]any)["data"].(map[string]any)
}

func dataProps(schema map[string]any) map[string]any {
	return caseData(schema)["properties"].(map[string]any)
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(strings.TrimLeft(content, "\n")), 0644))
}
