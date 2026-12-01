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
	Name        string                       `json:"name"`
	Schema      proto.SchemaField            `json:"schema"`
	Definitions map[string]proto.SchemaField `json:"definitions,omitempty"`
	Data        any                          `json:"data"`
}

// TestVectorsMatchTheRunner keeps lib/vectors/vectors.json, which every
// library's unit tests round-trip, and lib/vectors/partial/vectors.json, which
// those that implement its kinds do, in step with what the runner actually
// sends for the .serify beside each. SERIFY_UPDATE_VECTORS=1 rewrites them.
func TestVectorsMatchTheRunner(t *testing.T) {
	for _, sub := range []string{"", "partial"} {
		t.Run("lib/vectors/"+sub, func(t *testing.T) {
			checkVectors(t, filepath.Join(testutil.RepoRoot(), "lib", "vectors", sub))
		})
	}
}

func checkVectors(t *testing.T, dir string) {
	set, err := conf.LoadSuite(dir)
	require.NoError(t, err)

	var want []vector
	for _, ty := range set.Types {
		for _, tc := range ty.Cases {
			data, err := encodeCase(tc, ty.Root)
			require.NoError(t, err)
			want = append(want, vector{ty.Name + "/" + tc.Name, proto.Schema(ty.Root), proto.Definitions(ty.Root), data})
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
	assert.Equal(t, string(b), string(got), "%s is stale: SERIFY_UPDATE_VECTORS=1 go test ./internal/orch", path)
}
