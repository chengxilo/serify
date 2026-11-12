// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/testutil"
)

// resultGrid indexes CSV records as testID -> language -> operation -> record.
type resultGrid = testutil.ResultGrid

// readResultGrid reads a CSV and indexes it (delegates to testutil).
var readResultGrid = testutil.ReadResultGrid

func ptr[T any](v T) *T { return &v }

// copySuite copies a suite's .serify files into a fresh directory, passing each
// file's text through edit, and adds the extra files (name → text).
func copySuite(t *testing.T, src string, edit func(string) string, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	entries, err := os.ReadDir(src)
	require.NoError(t, err)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		require.NoError(t, err)
		text := string(raw)
		if edit != nil {
			text = edit(text)
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, e.Name()), []byte(text), 0o600))
	}
	for name, text := range extra {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	return dir
}
