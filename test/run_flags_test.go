// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

const sampleID = "customer/json/typical"

func TestCLI_Run_FullMatrix(t *testing.T) {
	requireWorkers(t, appdata.langs...)

	csv := filepath.Join(t.TempDir(), "out.csv")
	out, code := testutil.RunSerify(t, appdata.runArgs(lang.Go, appdata.CasePath(), "--full-matrix", "--csv", csv)...)
	require.Equal(t, 0, code, out)

	grid := readResultGrid(t, csv)
	for _, src := range []string{lang.Go, lang.Rust} {
		for _, dst := range []string{lang.Go, lang.Rust} {
			testutil.AssertCell(t, grid, sampleID, src+"→"+dst, report.OpMatrix, report.StatusPass, nil)
		}
		testutil.AssertCell(t, grid, sampleID, src, report.OpSerialize, report.StatusPass, nil)
	}
}

func TestCLI_Run_JSONOutput(t *testing.T) {
	requireWorkers(t, appdata.langs...)

	out, code := testutil.RunSerify(t, appdata.runArgs(lang.Go, appdata.CasePath(), "--output", "json")...)
	require.Equal(t, 0, code, out)

	// Nothing prints after the JSON array when --csv is absent.
	idx := strings.Index(out, "[")
	require.GreaterOrEqual(t, idx, 0, "no JSON array found in output:\n%s", out)
	var records []report.Record
	require.NoError(t, json.Unmarshal([]byte(out[idx:]), &records))
	assert.Contains(t, records, report.Record{
		TestID: sampleID, Type: "customer", Format: "json", Case: "typical",
		Language: lang.Go, Operation: report.OpSerialize, Status: report.StatusPass,
	})
}

func TestCLI_Run_JUnit(t *testing.T) {
	requireWorkers(t, appdata.langs...)
	out, code := testutil.RunSerify(t, appdata.runArgs(lang.Go, appdata.CasePath(), "--output", "junit")...)
	require.Equal(t, 0, code, out)
	assert.Contains(t, out, "<testsuites>")
	assert.Contains(t, out, "<testcase")
}

// TestCLI_Run_BuildOnly is the only coverage of the real build path.
func TestCLI_Run_BuildOnly(t *testing.T) {
	requireWorkers(t, appdata.langs...)
	out, code := testutil.RunSerify(t, "run", "--ref", lang.Go, "--cases", appdata.CasePath(), "--build-only", appdata.WorkerPaths()[0])
	require.Equal(t, 0, code, out)
	assert.Contains(t, out, "Build complete (--build-only).")
	assert.NotContains(t, out, "Suite:", "should not run tests")
}
