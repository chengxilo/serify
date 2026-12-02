// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDomain(t *testing.T) {
	r, err := ParseDomain("float64", "[finite]")
	require.NoError(t, err)
	assert.True(t, r.Finite)
	assert.Equal(t, "[finite]", r.Src)

	r, err = ParseDomain("uint64", "[..9007199254740991]")
	require.NoError(t, err)
	assert.True(t, r.ContainsInt(big.NewInt(1<<53-1)))
	assert.False(t, r.ContainsInt(big.NewInt(1<<53)))
}

func TestParseDomainRejects(t *testing.T) {
	for name, tc := range map[string]struct{ scalar, src, want string }{
		"not a scalar":       {"list", "[finite]", "not a scalar"},
		"not a refinement":   {"float64", "finite", "a domain is a refinement"},
		"empty":              {"float64", "", "a domain is a refinement"},
		"trailing":           {"float64", "[finite] x", "after the refinement"},
		"finite on int":      {"uint8", "[finite]", "constrains a float"},
		"bound out of range": {"uint8", "[..300]", "outside uint8"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseDomain(tc.scalar, tc.src)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
