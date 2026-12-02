// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package ssz holds the SSZ example to the spec: every worker in it must
// reproduce the hand-computed bytes and reject the malformed ones.
package ssz

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

func TestSSZ(t *testing.T) {
	runSuite(t, filepath.Join(testutil.RepoRoot(), "examples", "ssz", "cases"))
}

// TestSSZImported runs the workers through a suite `serify import ssz` writes
// from consensus-spec-tests vectors: the bytes the consensus clients are held
// to, rather than bytes worked out by hand.
func TestSSZImported(t *testing.T) {
	fixtures := filepath.Join(testutil.RepoRoot(), "internal", "sszimport", "testdata")
	cases := filepath.Join(t.TempDir(), "cases")
	out, code := testutil.RunSerify(t, "import", "ssz",
		"--specs", filepath.Join(fixtures, "consensus-specs"),
		"--tests", filepath.Join(fixtures, "consensus-spec-tests", "tests", "minimal", "phase0", "ssz_static"),
		"--preset", "minimal", "--fork", "phase0", "--reference", lang.Go, "--out", cases)
	require.Equal(t, 0, code, out)
	runSuite(t, cases)
}

// runSuite runs the example's workers through the suite in cases and requires
// every round of every case to pass.
func runSuite(t *testing.T, cases string) {
	t.Helper()
	dir := filepath.Join(testutil.RepoRoot(), "examples", "ssz")
	required := strings.Split(os.Getenv("SERIFY_REQUIRE"), ",")

	// go is the reference and always runs. Rust is skipped when missing, unless
	// SERIFY_REQUIRE names it, so a failed CI install cannot pass silently.
	langs := []string{lang.Go}
	if reason := testutil.MissingToolchain(lang.Rust); reason != "" {
		require.False(t, slices.Contains(required, lang.Rust), "rust required but unavailable: %s", reason)
		t.Logf("skipping rust: %s", reason)
	} else {
		langs = append(langs, lang.Rust)
	}

	set, err := conf.LoadSuite(cases)
	require.NoError(t, err)
	require.NotEmpty(t, set.Types)

	csv := filepath.Join(t.TempDir(), "ssz.csv")
	args := []string{"run", "--cases", cases, "--csv", csv}
	for _, l := range langs {
		args = append(args, filepath.Join(dir, l))
	}
	out, code := testutil.RunSerify(t, args...)
	require.Equal(t, 0, code, out)

	grid := testutil.ReadResultGrid(t, csv)
	for _, ty := range set.Types {
		for _, tc := range ty.Cases {
			id := conf.TestIDFmt(ty.Name, "ssz", tc.Name)
			for _, l := range langs {
				if !tc.Rejecting() {
					testutil.AssertCell(t, grid, id, l, report.OpSerialize, report.StatusPass, nil)
				}
				testutil.AssertCell(t, grid, id, l, report.OpDeserialize, report.StatusPass, nil)
			}
		}
	}
}
