// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

// The decision logic behind `gaps` blocks is unit-tested in
// internal/conf/gaps_test.go and internal/orch/coverage_test.go. What those
// cannot reach is the wiring in the CLI: reading the blocks from the suite,
// checking them after --ref is settled, keeping case gaps away from the worker,
// and settling every skip afterwards. A break there would fail open, and look
// exactly like a passing run.
//
// The fixture is the audit suite driven by go and python, with its `fault`
// marks taken off so that its formats count as ordinary ones. python's worker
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
const pythonGaps = `
  format Audit.zero-copy: "a bytes copy of the input"
  format Audit.list-zero-copy: "str is a copy"
  format AuditModel.zero-copy: "a bytes copy of the input"
`

// gapsBlock wraps entries in a gaps block for one language.
func gapsBlock(lang, entries string) string { return "gaps " + lang + " {" + entries + "}\n" }

var gapsBlockRe = regexp.MustCompile(`(?ms)^gaps \w+ \{.*?^\}\n`)

// coverageSuite copies the audit fixture's suite without its gaps blocks and,
// unless keepFaults, without its `fault` marks, and adds the gaps text given
// (empty for none) as gaps.serify.
func coverageSuite(t *testing.T, gaps string, keepFaults ...bool) string {
	t.Helper()
	edit := func(text string) string {
		text = gapsBlockRe.ReplaceAllString(text, "")
		if len(keepFaults) == 0 || !keepFaults[0] {
			text = strings.ReplaceAll(text, ", fault)", ")")
		}
		return text
	}
	var extra map[string]string
	if gaps != "" {
		extra = map[string]string{"gaps.serify": gaps}
	}
	return copySuite(t, audit.CasePath(), edit, extra)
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
		out, code, grid := run(t, coverageSuite(t, ""))
		require.Equal(t, 1, code, "serify exit = %d, want 1 (undeclared skips are lost coverage)\n%s", code, out)
		for _, id := range coverageSkipIDs {
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpSerialize, report.StatusFail, nil)
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpDeserialize, report.StatusFail, nil)
		}
		rec := grid[coverageSkipIDs[0]][coverageSkipper][report.OpSerialize]
		assert.Contains(t, rec.Detail, "gaps python",
			"detail = %q, want it to say where the gap belongs", rec.Detail)

		// go covers everything and must be untouched: the check is per
		// language, not a switch that reclassifies every skip in the run.
		testutil.AssertCell(t, grid, "audit/clean/basic", lang.Go, report.OpSerialize, report.StatusPass, nil)
	})

	// A declared gap is the honest case: green, and reported as GAP with its
	// reason rather than as SKIP.
	t.Run("declared gap is reported, not failed", func(t *testing.T) {
		out, code, grid := run(t, coverageSuite(t, gapsBlock(coverageSkipper, pythonGaps)))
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
		out, code, grid := run(t, coverageSuite(t,
			gapsBlock(coverageSkipper, pythonGaps+"  case Audit.basic: \"not sent\"\n")))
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
		out, code, grid := run(t, coverageSuite(t, "", true))
		require.Equal(t, 0, code, "serify exit = %d, want 0 (fault formats may be skipped)\n%s", code, out)
		for _, id := range coverageSkipIDs {
			testutil.AssertCell(t, grid, id, coverageSkipper, report.OpSerialize, report.StatusSkip, nil)
		}
	})

	// The other direction of drift: a worker gains coverage and its declaration
	// stays behind. That warns rather than fails: the run is honest, the file
	// is merely stale.
	t.Run("stale declaration warns without failing", func(t *testing.T) {
		out, code, _ := run(t, coverageSuite(t,
			gapsBlock(coverageSkipper, pythonGaps+"  format Audit.clean: \"implemented after all\"\n")))
		require.Equal(t, 0, code, "serify exit = %d, want 0 (a stale entry is advisory)\n%s", code, out)
		assert.Contains(t, out, `stale gap "formats: audit/clean"`,
			"a declaration nothing used must be reported so it gets deleted\n%s", out)
	})

	// A gap without a reason, or one for the reference, stops the run before
	// any worker starts.
	t.Run("bad declarations are load errors", func(t *testing.T) {
		for name, tc := range map[string]struct{ gaps, want string }{
			"no reason":     {gapsBlock(coverageSkipper, `format Audit.zero-copy: ""`+"\n"), "a gap needs a reason"},
			"the reference": {gapsBlock(lang.Go, `case Audit.basic: "x"`+"\n"), "go is the reference language"},
		} {
			out, code := testutil.RunSerify(t, c.runArgs(lang.Go, coverageSuite(t, tc.gaps))...)
			assert.NotEqual(t, 0, code, "%s: want a load error\n%s", name, out)
			assert.Contains(t, out, tc.want, "%s", name)
		}
	})
}
