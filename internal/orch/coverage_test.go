// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
)

func skipReport(t *testing.T, entries ...report.Result) *report.Report {
	t.Helper()
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.TestID)
	}
	rep := report.New([]string{lang.Go}, ids, "table")
	for _, e := range entries {
		rep.Add(e)
	}
	return rep
}

func skipAt(testID, op string) report.Result {
	return report.Result{TestID: testID, Language: lang.Go, Operation: op, Status: report.StatusSkip}
}

func cell(rep *report.Report, testID, op string) report.Result {
	return rep.Results[testID][lang.Go][op]
}

// A declared skip becomes a GAP carrying its reason, and keeps the run green.
func TestCheckGaps_DeclaredBecomesGap(t *testing.T) {
	rep := skipReport(t,
		skipAt("wire_name/binary/short", report.OpSerialize),
		skipAt("frame/handoff/typical", report.OpSerialize),
		skipAt("get_stream/binary/numeric_1", report.OpDeserialize),
	)
	CheckGaps(rep, &conf.CasesSet{}, map[string]conf.Gaps{
		lang.Go: {
			Types:      map[string]string{"wire_name": "no codec"},
			Formats:    map[string]string{"frame/handoff": "needs unsafe"},
			Operations: map[string]map[string]string{report.OpDeserialize: {"get_stream": "encode only"}},
		},
	})
	require.True(t, rep.Success(), "declared gaps must not fail the run")
	assert.Equal(t, report.StatusGap, cell(rep, "wire_name/binary/short", report.OpSerialize).Status)
	assert.Equal(t, "needs unsafe", cell(rep, "frame/handoff/typical", report.OpSerialize).Detail)
	assert.Equal(t, report.StatusGap, cell(rep, "get_stream/binary/numeric_1", report.OpDeserialize).Status)
	assert.Empty(t, rep.Warnings, "every entry was used")
}

// An undeclared skip is a coverage regression and must fail. With no gaps
// file at all, that is every skip.
func TestCheckGaps_UndeclaredFails(t *testing.T) {
	for name, gaps := range map[string]map[string]conf.Gaps{
		"other type declared": {lang.Go: {Types: map[string]string{"wire_name": "x"}}},
		"no gaps file":        {},
	} {
		rep := skipReport(t, skipAt("get_client/binary/client_1", report.OpSerialize))
		CheckGaps(rep, &conf.CasesSet{}, gaps)
		assert.False(t, rep.Success(), "%s: an undeclared skip must fail", name)
		assert.Contains(t, cell(rep, "get_client/binary/client_1", report.OpSerialize).Detail, "`gaps go` block")
	}
}

// A format gap names one format, and an operation gap one type's direction.
func TestCheckGaps_EntriesDoNotLeak(t *testing.T) {
	rep := skipReport(t,
		skipAt("frame/safe/typical", report.OpSerialize),
		skipAt("message_header/binary/simple", report.OpDeserialize),
	)
	CheckGaps(rep, &conf.CasesSet{}, map[string]conf.Gaps{lang.Go: {
		Formats:    map[string]string{"frame/handoff": "x"},
		Operations: map[string]map[string]string{report.OpDeserialize: {"get_stream": "x"}},
	}})
	assert.Equal(t, report.StatusFail, cell(rep, "frame/safe/typical", report.OpSerialize).Status)
	assert.Equal(t, report.StatusFail, cell(rep, "message_header/binary/simple", report.OpDeserialize).Status)
}

// A cascade skip (the reference itself could not produce bytes) is fallout from
// a failure already reported elsewhere, not a coverage statement: requiring a
// declaration would bury every worker under a hung reference in bogus failures.
func TestCheckGaps_CascadeSkipsExempt(t *testing.T) {
	for _, detail := range []string{SkipRefSerializeFailed, SkipRefUnsupported, SkipRefProbeFailed} {
		rep := skipReport(t, report.Result{
			TestID: "wrong/binary/hang", Language: lang.Go, Operation: report.OpDeserialize,
			Status: report.StatusSkip, Detail: detail,
		})
		CheckGaps(rep, &conf.CasesSet{}, map[string]conf.Gaps{})
		assert.True(t, rep.Success(), "detail %q: cascade skips are not coverage gaps", detail)
	}
}

// A declaration that no longer matches anything is reported so it gets removed;
// one for a language that did not take part, or for a type the run left out,
// says nothing.
func TestCheckGaps_StaleDeclarationWarns(t *testing.T) {
	rep := skipReport(t, report.Result{
		TestID: "get_client/binary/client_1", Language: lang.Go,
		Operation: report.OpSerialize, Status: report.StatusPass,
	})
	set := &conf.CasesSet{Types: []*conf.CasesFile{{Name: "get_client"}, {Name: "wire_name"}}}
	CheckGaps(rep, set, map[string]conf.Gaps{
		lang.Go:     {Types: map[string]string{"wire_name": "x", "left_out": "y"}},
		lang.Elixir: {Types: map[string]string{"wire_name": "x"}},
	})
	require.Len(t, rep.Warnings, 1, "want exactly go's stale entry")
	assert.Contains(t, rep.Warnings[0].Detail, `stale gap "types: wire_name"`)
	assert.True(t, rep.Success(), "a stale entry warns, it does not fail")
}

// A case gap is settled before anything is sent: the language records GAP for
// each round of the case and drops out of that case only.
func TestWithoutCaseGaps(t *testing.T) {
	rep := report.New([]string{lang.Go, lang.Elixir}, nil, "table")
	gaps := map[string]conf.Gaps{lang.Elixir: {Cases: map[string]string{
		"telemetry/float_nan": "no NaN",
		"telemetry/truncated": "no decoder",
	}}}
	langs := []string{lang.Go, lang.Elixir}

	valued := conf.TestCase{Name: "telemetry/binary/float_nan", Data: map[string]any{}}
	assert.Equal(t, []string{lang.Go}, withoutCaseGaps(rep, valued, false, langs, gaps))
	for _, op := range []string{report.OpSerialize, report.OpDeserialize} {
		res := rep.Results[valued.Name][lang.Elixir][op]
		assert.Equal(t, report.StatusGap, res.Status)
		assert.Equal(t, "no NaN", res.Detail)
	}

	rejecting := conf.TestCase{Name: "telemetry/binary/truncated"}
	assert.Equal(t, []string{lang.Go}, withoutCaseGaps(rep, rejecting, false, langs, gaps))
	assert.Equal(t, report.StatusGap, rep.Results[rejecting.Name][lang.Elixir][report.OpDeserialize].Status)
	assert.NotContains(t, rep.Results[rejecting.Name][lang.Elixir], report.OpSerialize, "a case that rejects bytes is never serialized")

	other := conf.TestCase{Name: "telemetry/binary/zero", Data: map[string]any{}}
	assert.Equal(t, langs, withoutCaseGaps(rep, other, false, langs, gaps))
}

// A fault format exists only to inject a fault for --audit; a language that
// cannot commit it skips it, and that needs no declaration.
func TestCheckGaps_FaultFormatSkipIsHarmless(t *testing.T) {
	rep := skipReport(t, skipAt("audit/value-mutating/basic", report.OpSerialize),
		skipAt("audit/clean/basic", report.OpSerialize))
	set := &conf.CasesSet{Types: []*conf.CasesFile{{Name: "audit", Faults: map[string]bool{"value-mutating": true}}}}
	CheckGaps(rep, set, map[string]conf.Gaps{})
	assert.Equal(t, report.StatusSkip, cell(rep, "audit/value-mutating/basic", report.OpSerialize).Status)
	assert.Equal(t, report.StatusFail, cell(rep, "audit/clean/basic", report.OpSerialize).Status,
		"an ordinary format of the same type is still enforced")
}

// A bind that named kinds the library lacks is settled by kind gaps, which
// must cover every kind it named, or else by the usual type gaps.
func TestCheckGaps_UnsupportedKinds(t *testing.T) {
	const id = "account/binary/typical"
	lacking := func(kinds ...string) report.Result {
		r := skipAt(id, report.OpSerialize)
		r.Kinds = kinds
		return r
	}
	tests := map[string]struct {
		skip       report.Result
		gaps       conf.Gaps
		status     report.Status
		detail     string
		staleEntry bool
	}{
		"declared kind": {lacking("int"), conf.Gaps{Kinds: map[string]string{"int": "no big integers"}},
			report.StatusGap, "int: no big integers", false},
		"one of two kinds declared": {lacking("bits", "int"), conf.Gaps{Kinds: map[string]string{"bits": "x"}},
			report.StatusFail, "declare `kind int", false},
		"undeclared": {lacking("int"), conf.Gaps{}, report.StatusFail, "declare `kind int", false},
		"a type gap covers it": {lacking("int"), conf.Gaps{Types: map[string]string{"account": "not yet"}},
			report.StatusGap, "not yet", false},
		"a kind gap no skip used": {skipAt(id, report.OpSerialize),
			conf.Gaps{Types: map[string]string{"account": "x"}, Kinds: map[string]string{"int": "x"}},
			report.StatusGap, "x", true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			rep := skipReport(t, tc.skip)
			CheckGaps(rep, &conf.CasesSet{}, map[string]conf.Gaps{lang.Go: tc.gaps})
			got := cell(rep, id, report.OpSerialize)
			assert.Equal(t, tc.status, got.Status, got.Detail)
			assert.Contains(t, got.Detail, tc.detail)
			if tc.staleEntry {
				require.Len(t, rep.Warnings, 1)
				assert.Contains(t, rep.Warnings[0].Detail, `stale gap "kinds: int"`)
			} else {
				assert.Empty(t, rep.Warnings)
			}
		})
	}
}
