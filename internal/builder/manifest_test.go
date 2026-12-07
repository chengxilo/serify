// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package builder

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadManifest_RejectsUnknownKey(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "worker.yaml"), []byte("biuld: make\nrun: ./worker\n"), 0o644))
	_, err := loadManifest(dir)
	require.ErrorContains(t, err, "biuld")
}

func TestLoadManifest_Absent(t *testing.T) {
	m, err := loadManifest(t.TempDir())
	require.NoError(t, err)
	assert.Nil(t, m)
}
