// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package hello keeps the quick-start example honest: every worker in it must
// agree with go on every case.
package hello

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

func TestHello(t *testing.T) {
	dir := filepath.Join(testutil.RepoRoot(), "examples", "hello")
	required := strings.Split(os.Getenv("SERIFY_REQUIRE"), ",")

	// go is the reference and always runs. A missing follower is skipped unless
	// SERIFY_REQUIRE names it, so a failed CI install cannot pass silently.
	langs := []string{lang.Go}
	for _, l := range []string{lang.Python, lang.Rust} {
		if reason := testutil.MissingToolchain(l); reason != "" {
			require.False(t, slices.Contains(required, l), "%s required but unavailable: %s", l, reason)
			t.Logf("skipping %s: %s", l, reason)
			continue
		}
		langs = append(langs, l)
	}

	csv := filepath.Join(t.TempDir(), "hello.csv")
	args := []string{"run", "--cases", filepath.Join(dir, "cases"), "--csv", csv}
	for _, l := range langs {
		args = append(args, filepath.Join(dir, l))
	}
	out, code := testutil.RunSerify(t, args...)
	require.Equal(t, 0, code, out)

	grid := testutil.ReadResultGrid(t, csv)
	for _, c := range []string{"typical", "empty_name", "unicode"} {
		for _, l := range langs {
			for _, op := range []string{"serialize", "deserialize"} {
				testutil.AssertCell(t, grid, "user/binary/"+c, l, op, report.StatusPass, nil)
			}
		}
	}
}
