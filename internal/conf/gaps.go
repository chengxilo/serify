// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/chengxilo/serify/internal/lang"
)

// GapsDir is the suite subdirectory holding one <lang>.yaml per language whose
// worker cannot cover the whole suite.
const GapsDir = "gaps"

// Gaps is what one language's worker declares it cannot cover, each entry with
// its reason. Every other skip that worker reports fails the run, so a dropped
// registration or a renamed type surfaces instead of turning green.
//
//	types:      type → reason; every format, both directions
//	formats:    "type/format" → reason; both directions
//	operations: serialize|deserialize → type → reason
//	cases:      "type/case" → reason; every format. The case is never sent to
//	            the worker: it is for a value the language cannot represent.
type Gaps struct {
	Types      map[string]string            `yaml:"types"`
	Formats    map[string]string            `yaml:"formats"`
	Operations map[string]map[string]string `yaml:"operations"`
	Cases      map[string]string            `yaml:"cases"`
}

// SkipReason returns the declared reason a worker may skip one direction of a
// (type, format), and whether there is one.
func (g Gaps) SkipReason(typeName, format, op string) (string, bool) {
	if r, ok := g.Types[typeName]; ok {
		return r, true
	}
	if r, ok := g.Formats[typeName+"/"+format]; ok {
		return r, true
	}
	r, ok := g.Operations[op][typeName]
	return r, ok
}

// CaseReason returns the declared reason a case is not sent to the worker.
func (g Gaps) CaseReason(typeName, caseName string) (string, bool) {
	r, ok := g.Cases[typeName+"/"+caseName]
	return r, ok
}

// LoadGaps reads <dir>/gaps/<lang>.yaml for every language that has one and
// checks each entry against the suite: it must name a tested type, one of that
// type's formats, a direction or one of its cases, and say why. A suite with no
// gaps directory declares nothing, so every worker must cover everything.
//
// The reference language may declare nothing: it is what every other worker is
// compared against, so a gap there would leave the others unjudged.
func LoadGaps(dir string, set *CasesSet) (map[string]Gaps, error) {
	gapsDir := filepath.Join(dir, GapsDir)
	entries, err := os.ReadDir(gapsDir)
	if os.IsNotExist(err) {
		return map[string]Gaps{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]Gaps{}
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(gapsDir, name)
		l, ok := strings.CutSuffix(name, extYAML)
		if e.IsDir() || !ok {
			return nil, fmt.Errorf("%s: a gaps directory holds only <language>.yaml files", path)
		}
		if !slices.Contains(lang.All, l) {
			return nil, fmt.Errorf("%s: %q is not a language (languages: %s)", path, l, strings.Join(lang.All, ", "))
		}
		g, err := readGaps(path)
		if err != nil {
			return nil, err
		}
		if err := g.check(set); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if l == set.ReferenceLanguage && !g.empty() {
			return nil, fmt.Errorf("%s: %s is the reference language and must cover every case, "+
				"since every other worker is compared against it", path, l)
		}
		out[l] = g
	}
	return out, nil
}

func readGaps(path string) (Gaps, error) {
	var g Gaps
	raw, err := os.ReadFile(path)
	if err != nil {
		return g, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&g); err != nil && !errors.Is(err, io.EOF) {
		return g, fmt.Errorf(errParseFmt, path, err)
	}
	return g, nil
}

func (g Gaps) empty() bool {
	return len(g.Types) == 0 && len(g.Formats) == 0 && len(g.Operations) == 0 && len(g.Cases) == 0
}

func (g Gaps) check(set *CasesSet) error {
	types := map[string]*CasesFile{}
	for _, ty := range set.Types {
		types[ty.Name] = ty
	}
	lookup := func(section, typeName string) (*CasesFile, error) {
		ty := types[typeName]
		if ty == nil {
			return nil, fmt.Errorf("%s: %q is not a tested type in this suite", section, typeName)
		}
		return ty, nil
	}
	reason := func(section, key, r string) error {
		if strings.TrimSpace(r) == "" {
			return fmt.Errorf("%s: %s needs a reason", section, key)
		}
		return nil
	}
	split := func(section, key, what string) (string, string, error) {
		a, b, ok := strings.Cut(key, "/")
		if !ok || a == "" || b == "" {
			return "", "", fmt.Errorf("%s: %q must be written type/%s", section, key, what)
		}
		return a, b, nil
	}

	for _, key := range sortedKeys(g.Types) {
		if _, err := lookup("types", key); err != nil {
			return err
		}
		if err := reason("types", key, g.Types[key]); err != nil {
			return err
		}
	}
	for _, key := range sortedKeys(g.Formats) {
		typeName, format, err := split("formats", key, "format")
		if err != nil {
			return err
		}
		ty, err := lookup("formats", typeName)
		if err != nil {
			return err
		}
		if !slices.Contains(ty.Formats, format) {
			return fmt.Errorf("formats: %s is not tested in %q (formats: %s)",
				typeName, format, strings.Join(ty.Formats, ", "))
		}
		if err := reason("formats", key, g.Formats[key]); err != nil {
			return err
		}
	}
	for _, op := range sortedKeys(g.Operations) {
		if op != "serialize" && op != "deserialize" {
			return fmt.Errorf("operations: %q is not an operation (serialize, deserialize)", op)
		}
		for _, typeName := range sortedKeys(g.Operations[op]) {
			if _, err := lookup("operations."+op, typeName); err != nil {
				return err
			}
			if err := reason("operations."+op, typeName, g.Operations[op][typeName]); err != nil {
				return err
			}
		}
	}
	for _, key := range sortedKeys(g.Cases) {
		typeName, caseName, err := split("cases", key, "case")
		if err != nil {
			return err
		}
		ty, err := lookup("cases", typeName)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(ty.Cases, func(tc TestCase) bool { return tc.Name == caseName }) {
			return fmt.Errorf("cases: %s has no case %q", typeName, caseName)
		}
		if err := reason("cases", key, g.Cases[key]); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
