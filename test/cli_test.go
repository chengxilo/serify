// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

// TestCLI_Run drives the whole CLI path: load the suite, start the workers,
// compare, report, write the CSV, exit 0. It passes no --ref, so the suite's own
// `reference` is what picks go. `serify table` then re-renders the saved run:
// the data layer / view split.
func TestCLI_Run(t *testing.T) {
	requireWorkers(t, appdata.langs...)

	csv := filepath.Join(t.TempDir(), "out.csv")
	args := append([]string{"run", "--cases", appdata.CasePath(), "--csv", csv, "--no-build"}, appdata.WorkerPaths()...)
	out, code := testutil.RunSerify(t, args...)
	require.Equal(t, 0, code, out)
	for _, s := range []string{"Suite:", "case id", "PASSED:", "FAIL: 0", "Wrote results to"} {
		assert.Contains(t, out, s)
	}
	grid := readResultGrid(t, csv)
	for _, l := range appdata.langs {
		testutil.AssertCell(t, grid, sampleID, l, report.OpSerialize, report.StatusPass, nil)
		testutil.AssertCell(t, grid, sampleID, l, report.OpDeserialize, report.StatusPass, nil)
	}

	tableOut, code := testutil.RunSerify(t, "table", csv)
	require.Equal(t, 0, code, tableOut)
	assert.Contains(t, tableOut, "case id")
	assert.Contains(t, tableOut, "customer/typical")
}

func TestCLI_Validate(t *testing.T) {
	out, code := testutil.RunSerify(t, "validate", "--cases", appdata.CasePath(), appdata.WorkerPaths()[0])
	require.Equal(t, 0, code, out)
	assert.Contains(t, out, "Suite:")
	assert.Contains(t, out, "Worker "+lang.Go)
}

// TestCLI_Errors covers every invocation that must fail, and what it must say.
func TestCLI_Errors(t *testing.T) {
	goWorker := appdata.WorkerPaths()[0]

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
		"bad output":            {run(appdata.CasePath(), "--output", "yaml", goWorker), []string{"--output must be table, json, or junit"}},
		"zero timeout":          {run(appdata.CasePath(), "--timeout", "0", goWorker), []string{"--timeout must be > 0"}},
		"build-only + no-build": {run(appdata.CasePath(), "--build-only", goWorker), []string{"mutually exclusive"}},
		"no reference anywhere": {[]string{"run", "--cases", noRef, goWorker}, []string{"no reference language", "suite { reference:"}},
		"no formats":            {run(invalidSchema.CasePath(), invalidSchema.WorkerPaths()...), []string{"has cases but no formats"}},
		"malformed suite":       {run(malformed, goWorker), []string{"load cases:", ".serify:1:12: unexpected character"}},
		"missing suite":         {run("/nonexistent", goWorker), []string{"stat"}},
		"bad run command":       {run(appdata.CasePath(), badRun), []string{"start " + lang.Go + " worker"}},
		// Results are keyed by language everywhere downstream, so the second
		// worker would otherwise silently overwrite the first.
		"duplicate language": {run(appdata.CasePath(), goWorker, goWorker), []string{"two " + lang.Go + " workers"}},
		"table missing file": {[]string{"table", filepath.Join(t.TempDir(), "nope.csv")}, []string{"open"}},
		"validate missing":   {[]string{"validate", "--cases", "/nonexistent"}, []string{"load cases:"}},
		// Positional arguments are worker directories, so `serify validate
		// my-cases` must not validate whatever --cases defaulted to and report
		// it as green.
		"validate positional cases": {[]string{"validate", appdata.CasePath()}, []string{"--cases"}},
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
