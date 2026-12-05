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
	dir := filepath.Join(testutil.RepoRoot(), "examples", "ssz")
	runSuite(t, filepath.Join(dir, "cases"), lang.Go, map[string]string{
		lang.Go: filepath.Join(dir, "go"), lang.Rust: filepath.Join(dir, "rust"),
	})
}

// TestSSZImported runs the example's workers through a suite `serify import ssz`
// writes from consensus-spec-tests vectors: the bytes and roots the consensus
// clients are held to, rather than bytes worked out by hand.
func TestSSZImported(t *testing.T) {
	dir := filepath.Join(testutil.RepoRoot(), "examples", "ssz")
	cases := importFixtures(t, "--type", "Checkpoint", "--type", "Attestation")
	runSuite(t, cases, lang.Go, map[string]string{
		lang.Go: filepath.Join(dir, "go"), lang.Rust: filepath.Join(dir, "rust"),
	})
}

// TestSSZClients runs three consensus clients' own SSZ code, Lighthouse's
// crates, Lodestar's types and Prysm's protos, through a vector of every phase0
// type. The example's hand-written workers stay out: none has every type.
func TestSSZClients(t *testing.T) {
	runSuite(t, clientFixtures(t), lang.Rust, clients())
}

// TestSSZClientsRandom holds the three clients to each other on random values
// of every phase0 type, which no vector pins: Lighthouse's output is the answer.
func TestSSZClientsRandom(t *testing.T) {
	random := filepath.Join(t.TempDir(), "random")
	out, code := testutil.RunSerify(t, "gen", "--cases", clientFixtures(t), "--count", "10", "--out", random)
	require.Equal(t, 0, code, out)
	runSuite(t, random, lang.Rust, clients())
}

func clients() map[string]string {
	dir := filepath.Join(testutil.RepoRoot(), "examples", "ssz")
	return map[string]string{
		lang.Rust: filepath.Join(dir, "lighthouse"),
		lang.Node: filepath.Join(dir, "lodestar"),
		lang.Go:   filepath.Join(dir, "prysm"),
	}
}

// clientFixtures is importFixtures' suite of every phase0 type, with the gaps
// Prysm's worker declares.
func clientFixtures(t *testing.T) string {
	t.Helper()
	cases := importFixtures(t)
	gaps, err := os.ReadFile(filepath.Join(testutil.RepoRoot(), "examples", "ssz", "prysm", "gaps.serify"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(cases, "prysm_gaps.serify"), gaps, 0o644))
	return cases
}

// importFixtures writes a suite from the importer's fixtures, the types named
// by the --type flags in args or all of them, and returns its directory.
func importFixtures(t *testing.T, args ...string) string {
	t.Helper()
	fixtures := filepath.Join(testutil.RepoRoot(), "internal", "sszimport", "testdata")
	cases := filepath.Join(t.TempDir(), "cases")
	out, code := testutil.RunSerify(t, append([]string{"import", "ssz",
		"--specs", filepath.Join(fixtures, "consensus-specs"),
		"--tests", filepath.Join(fixtures, "consensus-spec-tests", "tests", "minimal", "phase0", "ssz_static"),
		"--preset", "minimal", "--fork", "phase0", "--out", cases}, args...)...)
	require.Equal(t, 0, code, out)
	return cases
}

// runSuite runs the workers in dirs (language → directory) through the suite in
// cases, with ref as the reference, and requires every round of every case to
// pass, or to be a gap the suite declares. ref always runs; any other worker
// whose toolchain is missing is skipped, unless SERIFY_REQUIRE names it, so a
// failed CI install cannot pass silently.
func runSuite(t *testing.T, cases, ref string, dirs map[string]string) {
	t.Helper()
	required := strings.Split(os.Getenv("SERIFY_REQUIRE"), ",")
	langs := []string{ref}
	for l := range dirs {
		if l == ref {
			continue
		}
		if reason := testutil.MissingToolchain(l); reason != "" {
			require.False(t, slices.Contains(required, l), "%s required but unavailable: %s", l, reason)
			t.Logf("skipping %s: %s", l, reason)
			continue
		}
		langs = append(langs, l)
	}
	if reason := testutil.MissingToolchain(ref); reason != "" {
		require.False(t, slices.Contains(required, ref), "%s required but unavailable: %s", ref, reason)
		t.Skipf("the reference, %s, is unavailable: %s", ref, reason)
	}

	set, err := conf.LoadSuite(cases)
	require.NoError(t, err)
	require.NotEmpty(t, set.Types)

	csv := filepath.Join(t.TempDir(), "ssz.csv")
	args := []string{"run", "--ref", ref, "--cases", cases, "--csv", csv}
	for _, l := range langs {
		args = append(args, dirs[l])
	}
	out, code := testutil.RunSerify(t, args...)
	require.Equal(t, 0, code, out)

	grid := testutil.ReadResultGrid(t, csv)
	for _, ty := range set.Types {
		for _, format := range ty.Formats {
			for _, tc := range ty.Cases {
				if !tc.RunsIn(format) {
					continue
				}
				id := conf.TestIDFmt(ty.Name, format, tc.Name)
				for _, l := range langs {
					want := func(op string) report.Status {
						if _, ok := set.Gaps[l].SkipReason(ty.Name, format, op); ok {
							return report.StatusGap
						}
						return report.StatusPass
					}
					if !tc.Rejecting() {
						testutil.AssertCell(t, grid, id, l, report.OpSerialize, want(report.OpSerialize), nil)
					}
					if !ty.OneWay[format] {
						testutil.AssertCell(t, grid, id, l, report.OpDeserialize, want(report.OpDeserialize), nil)
					}
				}
			}
		}
	}
}
