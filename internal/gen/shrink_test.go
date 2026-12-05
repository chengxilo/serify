// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package gen

import (
	"errors"
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
)

const shrinkSuite = `
format bin
type Bag = { items: list<uint32>, name: string, flag: bool, tags: set<uint8> }
test Bag {
  formats: bin(bytes)
}
`

func items(tc conf.TestCase) []any { return tc.Data.(map[string]any)["items"].([]any) }

// firstWith draws cases until one has at least n items, and returns its name.
func firstWith(t *testing.T, set *conf.CasesSet, n int) string {
	t.Helper()
	for _, c := range set.Type("Bag").Cases {
		if len(items(c)) >= n {
			return c.Name
		}
	}
	t.Fatalf("no case has %d items", n)
	return ""
}

// A case shrinks to the simplest that still fails: here the fewest items that
// fail, each the simplest value, and every other field the simplest too.
func TestShrink_ToSimplest(t *testing.T) {
	set := loadSuite(t, shrinkSuite)
	r, err := AddRandom(set, Options{Count: 50, Seed: 2, MaxLen: 8})
	require.NoError(t, err)
	name := firstWith(t, set, 5)

	got, err := r.Shrink(set.Type("Bag"), name, 2000, func(tc conf.TestCase) (bool, error) {
		return len(items(tc)) >= 3, nil
	})
	require.NoError(t, err)
	require.True(t, got.Improved)
	assert.Equal(t, "case "+name+` = { items: [0, 0, 0], name: "", flag: false, tags: [] }`, got.Case.Source)
	assert.Equal(t, name, got.Case.Name)
	assert.LessOrEqual(t, got.Checks, 2000)
}

// Integers shrink toward 0 and strings toward short ones of spaces, each as
// far as the failure lets them; a set keeps the distinct elements it must.
func TestShrink_Scalars(t *testing.T) {
	const src = `
format bin
type Rec = { id: uint32, delta: int64, name: string, tags: set<uint8> }
test Rec {
  formats: bin(bytes)
}
`
	tests := map[string]struct {
		fails func(map[string]any) bool
		want  string
	}{
		"id at least 1000": {
			func(v map[string]any) bool { return v["id"].(int) >= 1000 },
			`{ id: 1000, delta: 0, name: "", tags: [] }`,
		},
		"delta below -5": {
			func(v map[string]any) bool { return v["delta"].(int64) < -5 },
			`{ id: 0, delta: -6, name: "", tags: [] }`,
		},
		"name of two or more": {
			func(v map[string]any) bool { return len([]rune(v["name"].(string))) >= 2 },
			`{ id: 0, delta: 0, name: "  ", tags: [] }`,
		},
		"two tags": {
			func(v map[string]any) bool { return len(v["tags"].([]any)) >= 2 },
			`{ id: 0, delta: 0, name: "", tags: [1, 0] }`,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			set := loadSuite(t, src)
			r, err := AddRandom(set, Options{Count: 100, Seed: 5, MaxLen: 8})
			require.NoError(t, err)
			rec := set.Type("Rec")
			var start string
			for _, c := range rec.Cases {
				if tc.fails(c.Data.(map[string]any)) {
					start = c.Name
					break
				}
			}
			require.NotEmpty(t, start, "a drawn case fails")
			got, err := r.Shrink(rec, start, 5000, func(c conf.TestCase) (bool, error) {
				return tc.fails(c.Data.(map[string]any)), nil
			})
			require.NoError(t, err)
			assert.Equal(t, "case "+start+" = "+tc.want, got.Case.Source)
		})
	}
}

func TestShrink_BudgetAndErrors(t *testing.T) {
	set := loadSuite(t, shrinkSuite)
	r, err := AddRandom(set, Options{Count: 50, Seed: 2, MaxLen: 8})
	require.NoError(t, err)
	name := firstWith(t, set, 5)
	bag := set.Type("Bag")

	calls := 0
	got, err := r.Shrink(bag, name, 7, func(conf.TestCase) (bool, error) { calls++; return true, nil })
	require.NoError(t, err)
	assert.Equal(t, 7, got.Checks)
	assert.Equal(t, 7, calls)

	got, err = r.Shrink(bag, name, 100, func(conf.TestCase) (bool, error) { return false, nil })
	require.NoError(t, err)
	assert.False(t, got.Improved, "nothing simpler fails")

	broken := errors.New("worker died")
	_, err = r.Shrink(bag, name, 100, func(conf.TestCase) (bool, error) { return false, broken })
	assert.ErrorIs(t, err, broken)

	_, err = r.Shrink(bag, "origin", 100, func(conf.TestCase) (bool, error) { return true, nil })
	assert.ErrorContains(t, err, "has no random case origin")
}

func TestSimpler(t *testing.T) {
	assert.True(t, simpler([]uint64{9}, []uint64{0, 0}))
	assert.True(t, simpler([]uint64{1, 5}, []uint64{2, 0}))
	assert.False(t, simpler([]uint64{1, 2}, []uint64{1, 2}))
}

// The outward order visits every value of a range once, nearest 0 first, and a
// place past the last is the last.
func TestOutward(t *testing.T) {
	ranges := [][2]int64{{-3, 5}, {-6, 2}, {10, 13}, {-13, -10}, {0, 0}, {7, 7}}
	for _, r := range ranges {
		o := newOutward(big.NewInt(r[0]), big.NewInt(r[1]))
		var order []int64
		for k := uint64(0); k <= uint64(r[1]-r[0]); k++ {
			n := o.decode([]uint64{k})
			order = append(order, n.Int64())
			assert.Equal(t, []uint64{k}, o.encode(n), "range %v: %d", r, n)
		}
		assert.Len(t, order, int(r[1]-r[0]+1))
		for i := 1; i < len(order); i++ {
			assert.LessOrEqual(t, abs(order[i-1]), abs(order[i]), "range %v visits %v", r, order)
		}
		assert.Equal(t, order[len(order)-1], o.decode([]uint64{1 << 40}).Int64())
	}
	assert.Equal(t, []int64{0, 1, -1, 2, -2, 3, -3, 4, 5}, outwardOrder(-3, 5))

	wide := newOutward(big.NewInt(0), new(big.Int).Lsh(big.NewInt(1), 128))
	assert.Equal(t, 3, wide.words)
	huge := new(big.Int).Lsh(big.NewInt(1), 100)
	assert.Equal(t, huge, wide.decode(wide.encode(huge)))
}

func outwardOrder(lo, hi int64) []int64 {
	o := newOutward(big.NewInt(lo), big.NewInt(hi))
	var out []int64
	for k := uint64(0); k <= uint64(hi-lo); k++ {
		out = append(out, o.decode([]uint64{k}).Int64())
	}
	return out
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
