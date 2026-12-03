// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package gen writes random cases into a copy of a suite. The cases carry no
// expected bytes, so the reference worker's output is what every other worker
// is held to: they compare implementations on values beyond the hand-written
// and imported ones.
package gen

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
)

// Options says what to generate.
type Options struct {
	// Cases is the suite directory to copy.
	Cases string
	// Out is the directory to write the copy to; it must not exist.
	Out string
	// Types names the tested types to add cases to, every one when empty.
	Types []string
	// Count is the number of cases added to each type.
	Count int
	// Seed makes a run repeatable. Each type draws from its own stream, so
	// choosing other types with Types leaves a type's cases unchanged.
	Seed uint64
	// MaxLen bounds the length of every string, bytes, bits, list, set, bag and
	// map whose type allows a shorter one.
	MaxLen int
	// Domains are the values each worker's library can hold, by scalar: every
	// value drawn lies in all of them, so no worker is handed a case it cannot
	// run. Values outside a domain are a case gap to declare, never a draw.
	Domains []conf.Domains
}

// CasePrefix starts the name of every generated case.
const CasePrefix = "random_"

// Generate copies the suite in o.Cases to o.Out, adding o.Count random cases
// to the test of each chosen type, and checks that the copy loads.
func Generate(o Options) error {
	if o.Count < 1 {
		return fmt.Errorf("count must be at least 1, got %d", o.Count)
	}
	if o.MaxLen < 0 {
		return fmt.Errorf("max length must not be negative, got %d", o.MaxLen)
	}
	if _, err := os.Stat(o.Out); err == nil {
		return fmt.Errorf("%s already exists", o.Out)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(o.Cases, "*.serify"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("%s holds no .serify files", o.Cases)
	}
	schema, err := idl.ParseFiles(paths...)
	if err != nil {
		return err
	}
	tests, err := chosenTests(schema, o.Types)
	if err != nil {
		return err
	}

	inserts := map[string][]insert{}
	for _, t := range tests {
		text, err := casesFor(schema, t, o)
		if err != nil {
			return fmt.Errorf("test %s: %w", t.Type, err)
		}
		inserts[t.End.File] = append(inserts[t.End.File], insert{t.End, text})
	}

	if err := os.MkdirAll(o.Out, 0o755); err != nil {
		return err
	}
	for _, p := range paths {
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if src, err = apply(src, inserts[p]); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if err := os.WriteFile(filepath.Join(o.Out, filepath.Base(p)), src, 0o644); err != nil {
			return err
		}
	}
	if _, err := conf.LoadSuite(o.Out); err != nil {
		return fmt.Errorf("the generated suite does not load, a bug in serify gen: %w", err)
	}
	return nil
}

func chosenTests(s *idl.Schema, names []string) ([]*idl.Test, error) {
	if len(names) == 0 {
		return s.Tests, nil
	}
	tests := make([]*idl.Test, 0, len(names))
	for _, name := range names {
		t := s.TestOf(name)
		if t == nil {
			return nil, fmt.Errorf("the suite has no test for %s", name)
		}
		tests = append(tests, t)
	}
	return tests, nil
}

func casesFor(s *idl.Schema, t *idl.Test, o Options) (string, error) {
	h := fnv.New64a()
	h.Write([]byte(t.Type))
	g := &generator{schema: s, rand: rand.New(rand.NewPCG(o.Seed, h.Sum64())), maxLen: o.MaxLen, domains: o.Domains}
	named := &idl.Type{Kind: idl.Named, Name: t.Type}
	var b strings.Builder
	for i := 1; i <= o.Count; i++ {
		name := fmt.Sprintf("%s%d", CasePrefix, i)
		if slices.ContainsFunc(t.Cases, func(c *idl.Case) bool { return c.Name == name }) {
			return "", fmt.Errorf("it already has a case %s", name)
		}
		v, err := g.value(named, nil, 0)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "  case %s = %s\n", name, v)
	}
	return b.String(), nil
}

// insert is text to place before a test block's closing brace.
type insert struct {
	brace idl.Pos
	text  string
}

// apply inserts each text before its brace: on a line of its own when the brace
// starts its line, as it does in a test block laid out one case a line.
func apply(src []byte, inserts []insert) ([]byte, error) {
	type at struct {
		offset int
		text   string
	}
	edits := make([]at, 0, len(inserts))
	for _, in := range inserts {
		off, err := offsetOf(src, in.brace)
		if err != nil {
			return nil, err
		}
		lineStart := bytes.LastIndexByte(src[:off], '\n') + 1
		if len(bytes.TrimSpace(src[lineStart:off])) == 0 {
			edits = append(edits, at{lineStart, "\n" + in.text})
		} else {
			edits = append(edits, at{off, "\n" + in.text})
		}
	}
	slices.SortFunc(edits, func(a, b at) int { return b.offset - a.offset })
	for _, e := range edits {
		src = slices.Concat(src[:e.offset], []byte(e.text), src[e.offset:])
	}
	return src, nil
}

// offsetOf turns a position, whose column counts runes, into a byte offset.
func offsetOf(src []byte, p idl.Pos) (int, error) {
	off := 0
	for line := 1; line < p.Line; line++ {
		nl := bytes.IndexByte(src[off:], '\n')
		if nl < 0 {
			return 0, fmt.Errorf("no line %d", p.Line)
		}
		off += nl + 1
	}
	for col := 1; col < p.Col; col++ {
		_, size := utf8.DecodeRune(src[off:])
		off += size
	}
	if off >= len(src) || src[off] != '}' {
		return 0, fmt.Errorf("%s: no closing brace there", p)
	}
	return off, nil
}
