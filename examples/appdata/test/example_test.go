// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package example

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

var appdata = filepath.Join(testutil.RepoRoot(), "examples", "appdata")

func runArgs(extra ...string) []string {
	args := append([]string{"run", "--ref", lang.Go, "--cases", filepath.Join(appdata, "cases")}, extra...)
	for _, l := range availableLangs {
		args = append(args, filepath.Join(appdata, l))
	}
	return args
}

// TestExamples requires every available language to PASS every round of every
// case the suite declares; what each type guards is said atop its
// cases/<type>.serify. A case that rejects bytes has only a deserialize round.
// A clean exit is a coverage assertion too: any skip not declared in a gaps
// block fails the run.
//
// The exceptions read GAP, declared in cases/.serify's gaps blocks: a BEAM
// float is always finite, so Elixir cannot hold telemetry's float_nan or
// float_inf; and only four libraries implement int and bits, so the other
// workers do not register stake.
// intAndBitsLangs are the languages whose libraries implement int and bits.
var intAndBitsLangs = []string{lang.Go, lang.Rust, lang.Java, lang.Node}

func TestExamples(t *testing.T) {
	requireLang(t, lang.Go)
	set, err := conf.LoadSuite(filepath.Join(appdata, "cases"))
	require.NoError(t, err)
	decodeOnly := map[string]bool{}
	for _, ty := range set.Types {
		for _, tc := range ty.Cases {
			for format := range tc.Rejects {
				decodeOnly[conf.TestIDFmt(ty.Name, format, tc.Name)] = true
			}
		}
	}

	csv := filepath.Join(t.TempDir(), "out.csv")
	out, code := testutil.RunSerify(t, runArgs("--csv", csv)...)
	require.Equal(t, 0, code, out)

	grid := testutil.ReadResultGrid(t, csv)
	elixirGaps := []string{"telemetry/binary/float_nan", "telemetry/binary/float_inf"}
	for _, id := range set.TestIDs() {
		for _, l := range availableLangs {
			want := report.StatusPass
			if l == lang.Elixir && slices.Contains(elixirGaps, id) {
				want = report.StatusGap
			}
			if typeName, _, _ := conf.ParseTestID(id); typeName == "stake" && !slices.Contains(intAndBitsLangs, l) {
				want = report.StatusGap
			}
			if !decodeOnly[id] {
				testutil.AssertCell(t, grid, id, l, report.OpSerialize, want, nil)
			}
			testutil.AssertCell(t, grid, id, l, report.OpDeserialize, want, nil)
		}
	}
}

// TestExamples_Audit runs --audit over the same workers. Its findings are
// warnings, so the run must still exit 0.
func TestExamples_Audit(t *testing.T) {
	requireLang(t, lang.Go)
	out, code := testutil.RunSerify(t, runArgs("--audit")...)
	require.Equal(t, 0, code, out)
}
