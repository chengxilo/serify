// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/chengxilo/serify/internal/testutil"
)

type vector struct {
	Name   string              `json:"name"`
	Schema []proto.SchemaField `json:"schema"`
	Data   map[string]any      `json:"data"`
}

// TestVectorsMatchTheRunner keeps lib/vectors/vectors.json, which every
// library's unit tests round-trip, in step with what the runner actually sends
// for lib/vectors/.serify. SERIFY_UPDATE_VECTORS=1 rewrites the file.
func TestVectorsMatchTheRunner(t *testing.T) {
	dir := filepath.Join(testutil.RepoRoot(), "lib", "vectors")
	set, err := conf.LoadSuite(dir)
	require.NoError(t, err)

	var want []vector
	for _, ty := range set.Types {
		for _, tc := range ty.Cases {
			data, err := encodeCase(tc, ty.Schema)
			require.NoError(t, err)
			want = append(want, vector{ty.Name + "/" + tc.Name, proto.SchemaFields(ty.Schema), data})
		}
	}
	b, err := json.MarshalIndent(want, "", "  ")
	require.NoError(t, err)
	b = append(b, '\n')

	path := filepath.Join(dir, "vectors.json")
	if os.Getenv("SERIFY_UPDATE_VECTORS") == "1" {
		require.NoError(t, os.WriteFile(path, b, 0o644))
	}
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(b), string(got), "vectors.json is stale: SERIFY_UPDATE_VECTORS=1 go test ./internal/orch")
}
