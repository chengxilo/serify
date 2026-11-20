// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

// TestCLI_Run_AllLanguages runs the happy suite over every language whose
// toolchain is installed and requires a full-board PASS: every case, both
// formats, both operations, byte-parity with the reference. It passes no
// --ref, so the suite's own `reference` is what picks go. Languages with
// missing toolchains are left out of the run (CI has all of them).
func TestCLI_Run_AllLanguages(t *testing.T) {
	requireWorkers(t, lang.Go)

	var paths, langs []string
	for _, w := range happy.Workers() {
		if _, missing := missingLang[w.Language]; missing {
			t.Logf("skipping %s: %s", w.Language, missingLang[w.Language])
			continue
		}
		paths = append(paths, w.Path)
		langs = append(langs, w.Language)
	}

	csv := filepath.Join(t.TempDir(), "out.csv")
	args := append([]string{"run", "--cases", happy.CasePath(), "--csv", csv, "--no-build"}, paths...)
	out, code := testutil.RunSerify(t, args...)
	require.Equal(t, 0, code, "langs: %s\n%s", strings.Join(langs, ", "), out)
	for _, s := range []string{"Suite:", "case id", "PASSED:", "FAIL: 0", "Wrote results to"} {
		assert.Contains(t, out, s)
	}

	cases := []string{
		"basic", "zero", "boundary", "large_collections", "signed_max",
		"escapes", "html_escapes", "unicode", "bytes_all", "empty_vs_null",
	}
	grid := readResultGrid(t, csv)
	for _, lang := range langs {
		for _, format := range []string{"binary", "json"} {
			for _, name := range cases {
				id := "all_types/" + format + "/" + name
				testutil.AssertCell(t, grid, id, lang, report.OpSerialize, report.StatusPass, nil)
				testutil.AssertCell(t, grid, id, lang, report.OpDeserialize, report.StatusPass, nil)
			}
		}
	}

	// `serify table` re-renders the saved run: the data layer / view split.
	tableOut, code := testutil.RunSerify(t, "table", csv)
	require.Equal(t, 0, code, tableOut)
	assert.Contains(t, tableOut, "case id")
	assert.Contains(t, tableOut, "all_types/basic")
}

func TestCLI_Validate(t *testing.T) {
	out, code := testutil.RunSerify(t, "validate", "--cases", happy.CasePath(), happy.WorkerPaths()[0])
	require.Equal(t, 0, code, out)
	assert.Contains(t, out, "Suite:")
	assert.Contains(t, out, "Worker "+lang.Go)
}

// TestCLI_Errors covers every invocation that must fail, and what it must say.
func TestCLI_Errors(t *testing.T) {
	goWorker := happy.WorkerPaths()[0]

	malformed := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(malformed, ".serify"), []byte("{not serify!!"), 0o644))

	// Every fixture in this repo declares a reference, so proving the
	// no-reference error still fires needs a suite that does not.
	noRef := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(noRef, ".serify"), []byte(
		"format binary\ntype T = { x: uint32 }\ntest T {\n  formats: binary(bytes)\n  case c1 = { x: 1 }\n}\n"), 0o644))

	// A go worker whose run command does not exist.
	badRun := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(badRun, "main.go"), []byte("package main\nfunc main() {}"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(badRun, "worker.yaml"), []byte("run: ./no-such-worker"), 0o644))

	run := func(cases string, extra ...string) []string {
		return append([]string{"run", "--ref", lang.Go, "--cases", cases, "--no-build"}, extra...)
	}
	tests := map[string]struct {
		args []string
		want []string
	}{
		"bad output":            {run(happy.CasePath(), "--output", "yaml", goWorker), []string{"--output must be table, json, or junit"}},
		"zero timeout":          {run(happy.CasePath(), "--timeout", "0", goWorker), []string{"--timeout must be > 0"}},
		"build-only + no-build": {run(happy.CasePath(), "--build-only", goWorker), []string{"mutually exclusive"}},
		"no reference anywhere": {[]string{"run", "--cases", noRef, goWorker}, []string{"no reference language", "suite { reference:"}},
		"no formats":            {run(invalidSchema.CasePath(), invalidSchema.WorkerPaths()...), []string{"has cases but no formats"}},
		"malformed suite":       {run(malformed, goWorker), []string{"load cases:", ".serify:1:12: unexpected character"}},
		"missing suite":         {run("/nonexistent", goWorker), []string{"stat"}},
		"bad run command":       {run(happy.CasePath(), badRun), []string{"start " + lang.Go + " worker"}},
		// Results are keyed by language everywhere downstream, so the second
		// worker would otherwise silently overwrite the first.
		"duplicate language": {run(happy.CasePath(), goWorker, goWorker), []string{"two " + lang.Go + " workers"}},
		"table missing file": {[]string{"table", filepath.Join(t.TempDir(), "nope.csv")}, []string{"open"}},
		"validate missing":   {[]string{"validate", "--cases", "/nonexistent"}, []string{"load cases:"}},
		// Positional arguments are worker directories, so `serify validate
		// my-cases` must not validate whatever --cases defaulted to and report
		// it as green.
		"validate positional cases": {[]string{"validate", happy.CasePath()}, []string{"--cases"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			out, code := testutil.RunSerify(t, tc.args...)
			require.NotEqual(t, 0, code, out)
			for _, s := range tc.want {
				assert.Contains(t, out, s)
			}
			assert.NotContains(t, out, "Total:", "a suite report printed before failing")
		})
	}
}
