// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package mutate

import (
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every mutation numbered for a base changes it, and no two numbers name the
// same change.
func TestMutations(t *testing.T) {
	b := &Base{Case: "c", Bytes: []byte{0x10, 0x20, 0x30, 0x40, 0x50}}
	n := count(len(b.Bytes))
	assert.Equal(t, 8*5+2*5+4+4+5+1, n)
	seen := map[string]bool{}
	for i := range n {
		p := nth(b, i)
		assert.False(t, seen[p.Change()], "mutation %d repeats %s", i, p.Change())
		seen[p.Change()] = true
		assert.NotEqual(t, b.Bytes, p.Bytes(), "%s changes the bytes", p)
	}
	assert.Equal(t, []byte{0x11, 0x20, 0x30, 0x40, 0x50}, nth(b, 0).Bytes())
	assert.Equal(t, "case c's bytes, bit 0 of byte 0 flipped", nth(b, 0).String())
	assert.Equal(t, []byte{0x10, 0x20, 0x30, 0x40, 0x50, 0x00}, nth(b, n-1).Bytes())
	assert.Equal(t, []byte{0x10, 0x20, 0x30, 0x40, 0x50}, b.Bytes, "a probe never writes to its base")
}

func TestNewPlan(t *testing.T) {
	short := Base{Case: "short", Bytes: []byte{1, 2}}
	long := Base{Case: "long", Bytes: []byte{1, 2, 3, 4, 5, 6, 7, 8}}
	all := NewPlan([]Base{long, short, short}, 1<<20, 1, "k")
	assert.Equal(t, 2, all.Bases, "a repeated base counts once")
	assert.Equal(t, count(2)+count(8), all.Total)
	assert.Equal(t, all.Total, all.Tried)
	distinct := map[string]bool{string(short.Bytes): true, string(long.Bytes): true}
	for _, p := range all.Probes {
		b := string(p.Bytes())
		assert.NotEmpty(t, b)
		assert.False(t, distinct[b], "%s repeats a byte string", p)
		distinct[b] = true
	}

	some := NewPlan([]Base{long, short}, count(2)+3, 1, "k")
	assert.Equal(t, count(2)+3, some.Tried)
	for _, p := range some.Probes[:len(some.Probes)-3] {
		assert.Equal(t, "short", p.base.Case, "the shortest base is mutated first, every way")
	}
	assert.Equal(t, NewPlan([]Base{long, short}, count(2)+3, 1, "k").Probes, some.Probes, "the same seed and key pick the same")
	assert.NotEqual(t, NewPlan([]Base{long, short}, count(2)+3, 1, "other").Probes, some.Probes)

	empty := NewPlan([]Base{{Case: "empty"}}, 10, 1, "k")
	assert.Zero(t, empty.Bases)
	assert.Empty(t, empty.Probes)
}

func TestSample(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	picked := sample(rng, 1000, 30)
	require.Len(t, picked, 30)
	assert.IsIncreasing(t, picked)
	assert.Len(t, sample(rng, 7, 30), 7, "a budget past the count takes every mutation")
}
