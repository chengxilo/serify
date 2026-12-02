// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package sszimport turns Ethereum's consensus specs and their ssz_static test
// vectors into a serify suite: the types from the specs' Python class
// definitions, the cases from each vector's value and serialized bytes.
package sszimport

import (
	"bufio"
	"fmt"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Forks lists the consensus forks in order; each one's specs extend the last's.
var Forks = []string{"phase0", "altair", "bellatrix", "capella", "deneb", "electra", "fulu"}

// Field is one field of a container, its type an SSZ type expression as the
// spec writes it ("List[ValidatorIndex, MAX_VALIDATORS_PER_COMMITTEE]").
type Field struct {
	Name, Type string
}

// Spec is what one fork's specs declare, its earlier forks' included, with the
// preset's values for the constants a preset sets.
type Spec struct {
	Aliases    map[string]string  // custom type → SSZ type expression
	Containers map[string][]Field // container → fields, in order
	Order      []string           // containers in the order the specs declare them
	constants  map[string]string  // constant → its value expression
	preset     map[string]string  // preset value → its text in the preset file
	evaluating map[string]bool
}

var (
	tableRow  = regexp.MustCompile("^\\|\\s*`([A-Za-z_][A-Za-z0-9_]*)`\\s*\\|\\s*`([^`]+)`")
	classLine = regexp.MustCompile(`^class ([A-Za-z_][A-Za-z0-9_]*)\(Container\):\s*$`)
	fieldLine = regexp.MustCompile(`^\s+([a-z_][a-z0-9_]*): ([^#]+?)\s*(#.*)?$`)
	upperName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
)

// LoadSpec reads the specs of fork and every fork before it from specsDir, a
// checkout of ethereum/consensus-specs, and preset's values for them.
func LoadSpec(specsDir, preset, fork string) (*Spec, error) {
	last := slices.Index(Forks, fork)
	if last < 0 {
		return nil, fmt.Errorf("unknown fork %q (forks: %s)", fork, strings.Join(Forks, ", "))
	}
	s := &Spec{
		Aliases:    map[string]string{},
		Containers: map[string][]Field{},
		constants:  map[string]string{},
		preset:     map[string]string{},
		evaluating: map[string]bool{},
	}
	for _, f := range Forks[:last+1] {
		if err := s.readMarkdown(filepath.Join(specsDir, "specs", f)); err != nil {
			return nil, err
		}
		if err := s.readPreset(filepath.Join(specsDir, "presets", preset, f+".yaml")); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Spec) readMarkdown(dir string) error {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".md") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slices.Sort(files)
	for _, f := range files {
		if err := s.readFile(f); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
	}
	return nil
}

// readFile takes from one spec file its custom types (the table under a
// "Custom types" heading), its constants (any table row naming an UPPER_CASE
// value) and its containers (class X(Container) in a python block). A later
// definition of a name replaces an earlier one, as a later fork's does.
func (s *Spec) readFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	var inPython, inCustomTypes bool
	var class string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "```python"):
			inPython = true
			continue
		case strings.HasPrefix(line, "```"):
			inPython, class = false, ""
			continue
		case strings.HasPrefix(line, "#") && !inPython:
			inCustomTypes = strings.Contains(strings.ToLower(line), "custom types")
			continue
		}
		if inPython {
			if m := classLine.FindStringSubmatch(line); m != nil {
				class = m[1]
				if _, seen := s.Containers[class]; !seen {
					s.Order = append(s.Order, class)
				}
				s.Containers[class] = nil
				continue
			}
			if class == "" {
				continue
			}
			trimmed := strings.TrimSpace(line)
			switch {
			case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			case line[0] != ' ':
				class = ""
			default:
				m := fieldLine.FindStringSubmatch(line)
				if m == nil {
					return fmt.Errorf("class %s: cannot read field line %q", class, line)
				}
				s.Containers[class] = append(s.Containers[class], Field{Name: m[1], Type: m[2]})
			}
			continue
		}
		m := tableRow.FindStringSubmatch(line)
		switch {
		case m == nil:
		case upperName.MatchString(m[1]):
			s.constants[m[1]] = m[2]
		case inCustomTypes:
			s.Aliases[m[1]] = m[2]
		}
	}
	return sc.Err()
}

func (s *Spec) readPreset(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var values map[string]string
	if err := yaml.Unmarshal(b, &values); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	maps.Copy(s.preset, values)
	return nil
}

// Value evaluates a constant: the preset's value when the preset sets it, else
// the value expression the specs give it.
func (s *Spec) Value(name string) (*big.Int, error) {
	if text, ok := s.preset[name]; ok {
		v, isInt := new(big.Int).SetString(text, 0)
		if !isInt {
			return nil, fmt.Errorf("preset value %s = %q is not an integer", name, text)
		}
		return v, nil
	}
	expr, ok := s.constants[name]
	if !ok {
		return nil, fmt.Errorf("no constant or preset value %s", name)
	}
	if s.evaluating[name] {
		return nil, fmt.Errorf("constant %s is defined in terms of itself", name)
	}
	s.evaluating[name] = true
	defer delete(s.evaluating, name)
	v, err := s.Eval(expr)
	if err != nil {
		return nil, fmt.Errorf("%s = %s: %w", name, expr, err)
	}
	return v, nil
}
