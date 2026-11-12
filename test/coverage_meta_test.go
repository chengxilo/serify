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

// The decision logic behind gaps/<lang>.yaml is unit-tested in
// internal/conf/gaps_test.go and internal/orch/coverage_test.go. What those
// cannot reach is the wiring in the CLI: finding the suite's gaps directory,
// loading it after --ref is settled, keeping case gaps away from the worker,
// and settling every skip afterwards. A break there would fail open, and look
// exactly like a passing run.
//
// The fixture is the audit suite driven by go and python, with `fault: true`
// taken off its formats so that they count as ordinary ones. python's worker
// does not register three formats, two under `audit` and one under
// `audit_model`, so it reports six skips (three formats x two directions)
// while go reports none. They are coverage skips, not the cascade kind
// CheckGaps exempts.

const coverageSkipper = lang.Python

// coverageSkipIDs are the three test ids python skips.
var coverageSkipIDs = []string{
	"audit/zero-copy/basic",
	"audit/list-zero-copy/basic",
	"audit_model/zero-copy/basic",
}

// pythonGaps declares exactly the formats python skips.
const pythonGaps = `formats:
  audit/zero-copy: a bytes copy of the input
  audit/list-zero-copy: str is a copy
  audit_model/zero-copy: a bytes copy of the input
`

// coverageSuite copies the audit fixture's suite, without its gaps and, unless
// keepFaults, without its `fault: true` marks, into a fresh directory, and
// writes one gaps file per entry (language → body). An empty map leaves no
// gaps directory at all.
func coverageSuite(t *testing.T, files map[string]string, keepFaults ...bool) string {
	t.Helper()
	src := audit.CasePath()
	dir := t.TempDir()
	entries, err := os.ReadDir(src)
	require.NoError(t, err)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		require.NoError(t, err)
		if len(keepFaults) == 0 || !keepFaults[0] {
			raw = []byte(strings.ReplaceAll(string(raw), "    fault: true\n", ""))
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, e.Name()), raw, 0o600))
	}
	if len(files) > 0 {
		require.NoError(t, os.Mkdir(filepath.Join(dir, "gaps"), 0o755))
	}
	for l, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gaps", l+".yaml"), []byte(body), 0o600))
	}
	return dir
}

// TestCLI_Gaps covers each outcome the gaps files define.
func TestCLI_Gaps(t *testing.T) {
	c := audit.With(lang.Go, coverageSkipper)
	requireWorkers(t, c.langs...)

	run := func(t *testing.T, casesDir string) (string, int, resultGrid) {
		t.Helper()
		csv := filepath.Join(t.TempDir(), "out.csv")
		out, code := testutil.RunSerify(t, c.runArgs(lang.Go, casesDir, "--csv", csv, "--audit")...)
		return out, code, readResultGrid(t, csv)
	}

	// The regression this guards: a worker stops covering something and says
	// nothing. No gaps directory means every worker must cover everything, so
	// each of python's skips fails.
	t.Run("undeclared skip fails the run", func(t *testing.T) {
		out, code, grid := run(t, coverageSuite(t, nil))
		require.Equal(t, 1, code, "serify exit = %d, want 1 (undeclared skips are lost coverage)\n%s", code, out)
		for _, id := range coverageSkipIDs {
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpSerialize, report.StatusFail, nil)
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpDeserialize, report.StatusFail, nil)
		}
		rec := grid[coverageSkipIDs[0]][coverageSkipper][report.OpSerialize]
		assert.Contains(t, rec.Detail, "gaps/python.yaml",
			"detail = %q, want it to say where the gap belongs", rec.Detail)

		// go covers everything and must be untouched: the check is per
		// language, not a switch that reclassifies every skip in the run.
		testutil.AssertCell(t, grid, "audit/clean/basic", lang.Go, report.OpSerialize, report.StatusPass, nil)
	})

	// A declared gap is the honest case: green, and reported as GAP with its
	// reason rather than as SKIP.
	t.Run("declared gap is reported, not failed", func(t *testing.T) {
		out, code, grid := run(t, coverageSuite(t, map[string]string{coverageSkipper: pythonGaps}))
		require.Equal(t, 0, code, "serify exit = %d, want 0 (the gaps are declared)\n%s", code, out)
		for _, id := range coverageSkipIDs {
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpSerialize, report.StatusGap, nil)
		}
		assert.Equal(t, "a bytes copy of the input",
			grid["audit/zero-copy/basic"][coverageSkipper][report.OpSerialize].Detail)
		assert.Contains(t, out, "GAP: 6")
	})

	// A case gap keeps the case away from the worker entirely, in every format
	// it would otherwise run.
	t.Run("case gap is never sent", func(t *testing.T) {
		out, code, grid := run(t, coverageSuite(t, map[string]string{
			coverageSkipper: pythonGaps + "cases:\n  audit/basic: not sent\n",
		}))
		require.Equal(t, 0, code, "serify exit = %d\n%s", code, out)
		for _, format := range []string{"clean", "mutating", "unstable"} {
			id := "audit/" + format + "/basic"
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpSerialize, report.StatusGap, ptr("not sent"))
			assertNoAuditRow(t, grid, id, coverageSkipper)
		}
		testutil.AssertCell(t, grid, "audit_model/clean/basic", coverageSkipper,
			report.OpSerialize, report.StatusPass, nil)
	})

	// A format that exists only to inject a fault may be skipped by a language
	// that cannot commit it, with nothing declared.
	t.Run("fault format skip needs no declaration", func(t *testing.T) {
		out, code, grid := run(t, coverageSuite(t, nil, true))
		require.Equal(t, 0, code, "serify exit = %d, want 0 (fault formats may be skipped)\n%s", code, out)
		for _, id := range coverageSkipIDs {
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpSerialize, report.StatusSkip, nil)
		}
	})

	// The other direction of drift: a worker gains coverage and its declaration
	// stays behind. That warns rather than fails: the run is honest, the file
	// is merely stale.
	t.Run("stale declaration warns without failing", func(t *testing.T) {
		out, code, _ := run(t, coverageSuite(t, map[string]string{
			coverageSkipper: pythonGaps + "  audit/clean: implemented after all\n",
		}))
		require.Equal(t, 0, code, "serify exit = %d, want 0 (a stale entry is advisory)\n%s", code, out)
		assert.Contains(t, out, `stale gap "formats: audit/clean"`,
			"a declaration nothing used must be reported so it gets deleted\n%s", out)
	})

	// A gap without a reason, or one for the reference, stops the run before
	// any worker starts.
	t.Run("bad declarations are load errors", func(t *testing.T) {
		for name, files := range map[string]map[string]string{
			"no reason":     {coverageSkipper: "formats:\n  audit/zero-copy: \"\"\n"},
			"the reference": {lang.Go: "cases:\n  audit/basic: x\n"},
		} {
			out, code := testutil.RunSerify(t, c.runArgs(lang.Go, coverageSuite(t, files))...)
			assert.NotEqual(t, 0, code, "%s: want a load error\n%s", name, out)
			assert.Contains(t, out, "load gaps", "%s", name)
		}
	})
}
