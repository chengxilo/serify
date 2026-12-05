// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package mutate plans byte strings one change away from valid encodings: a
// bit flipped, a byte set to 00 or ff, a 4-byte word set to 0, ffffffff, the
// length or one past it, the bytes cut short, a byte removed, or a 00 byte
// added. It knows nothing of any format, so it works the same on all of them.
package mutate

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"maps"
	"math/rand/v2"
	"slices"
)

// Base is a valid encoding mutations start from: the bytes the reference
// writes for one of a test's values.
type Base struct {
	Case  string
	Bytes []byte
}

// Probe is one planned mutation. It holds its base rather than its bytes, so a
// plan of a hundred thousand probes of a large encoding stays small.
type Probe struct {
	base *Base
	op   op
	pos  int
	arg  uint32
}

type op int

const (
	flipBit op = iota
	setByte
	setWord
	truncate
	dropByte
	appendByte
)

var byteValues = []byte{0x00, 0xff}

func wordValues(n int) []uint32 { return []uint32{0, 0xffffffff, uint32(n), uint32(n + 1)} }

// count is how many mutations a base of n bytes has.
func count(n int) int {
	return 8*n + len(byteValues)*n + 4*(n/4) + (n - 1) + n + 1
}

// nth is the base's mutation numbered i, in [0, count(len(b.Bytes))).
func nth(b *Base, i int) Probe {
	n := len(b.Bytes)
	if i < 8*n {
		return Probe{b, flipBit, i / 8, uint32(i % 8)}
	}
	i -= 8 * n
	if i < len(byteValues)*n {
		return Probe{b, setByte, i / len(byteValues), uint32(byteValues[i%len(byteValues)])}
	}
	i -= len(byteValues) * n
	if i < 4*(n/4) {
		return Probe{b, setWord, i / 4 * 4, wordValues(n)[i%4]}
	}
	i -= 4 * (n / 4)
	if i < n-1 {
		return Probe{b, truncate, i + 1, 0}
	}
	i -= n - 1
	if i < n {
		return Probe{b, dropByte, i, 0}
	}
	return Probe{b, appendByte, n, 0}
}

// Bytes returns the mutated byte string, a fresh copy.
func (p Probe) Bytes() []byte {
	out := slices.Clone(p.base.Bytes)
	switch p.op {
	case flipBit:
		out[p.pos] ^= 1 << p.arg
	case setByte:
		out[p.pos] = byte(p.arg)
	case setWord:
		binary.LittleEndian.PutUint32(out[p.pos:], p.arg)
	case truncate:
		out = out[:p.pos]
	case dropByte:
		out = slices.Delete(out, p.pos, p.pos+1)
	case appendByte:
		out = append(out, 0x00)
	}
	return out
}

// String says how the probe's bytes were made, in terms a reader can redo.
func (p Probe) String() string {
	return fmt.Sprintf("case %s's bytes, %s", p.base.Case, p.Change())
}

// Change says what the probe changed in its base.
func (p Probe) Change() string {
	switch p.op {
	case flipBit:
		return fmt.Sprintf("bit %d of byte %d flipped", p.arg, p.pos)
	case setByte:
		return fmt.Sprintf("byte %d set to %02x", p.pos, p.arg)
	case setWord:
		return fmt.Sprintf("bytes %d..%d set to u32le %d", p.pos, p.pos+4, p.arg)
	case truncate:
		return fmt.Sprintf("cut to %d bytes", p.pos)
	case dropByte:
		return fmt.Sprintf("byte %d removed", p.pos)
	}
	return "a 00 byte appended"
}

// Plan is the probes picked for one type in one format.
type Plan struct {
	Probes []Probe
	// Tried is how many mutations were considered, Total how many the bases
	// have: Tried < Total means the budget sampled them.
	Tried, Total int
	Bases        int
}

// NewPlan picks up to budget mutations of the bases: every mutation of the
// shortest base, then of the next shortest, while the budget lasts, sampling
// the base it runs out in. Each probe sends a whole byte string, so the short
// bases are the cheap ones, and a decoder's checks show in them as well as in
// long ones. A mutation that makes an empty string, a base, or a string picked
// already is dropped. The same seed and key pick the same probes.
func NewPlan(bases []Base, budget int, seed uint64, key string) Plan {
	h := fnv.New64a()
	h.Write([]byte(key))
	rng := rand.New(rand.NewPCG(seed, h.Sum64()))

	seen := map[[16]byte]bool{}
	sorted := make([]*Base, 0, len(bases))
	for i := range bases {
		k := digest(bases[i].Bytes)
		if len(bases[i].Bytes) == 0 || seen[k] {
			continue
		}
		seen[k] = true
		sorted = append(sorted, &bases[i])
	}
	slices.SortStableFunc(sorted, func(a, b *Base) int { return len(a.Bytes) - len(b.Bytes) })

	plan := Plan{Bases: len(sorted)}
	for _, b := range sorted {
		plan.Total += count(len(b.Bytes))
	}
	for _, b := range sorted {
		left := budget - plan.Tried
		if left == 0 {
			break
		}
		for _, i := range sample(rng, count(len(b.Bytes)), left) {
			p := nth(b, i)
			plan.Tried++
			out := p.Bytes()
			k := digest(out)
			if len(out) == 0 || seen[k] {
				continue
			}
			seen[k] = true
			plan.Probes = append(plan.Probes, p)
		}
	}
	return plan
}

func digest(b []byte) [16]byte {
	h := fnv.New128a()
	h.Write(b)
	var k [16]byte
	h.Sum(k[:0])
	return k
}

// sample returns k distinct numbers in [0, n), in order: all of them when k is
// at least n.
func sample(rng *rand.Rand, n, k int) []int {
	if k >= n {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	picked := make(map[int]bool, k)
	for j := n - k; j < n; j++ {
		if t := rng.IntN(j + 1); picked[t] {
			picked[j] = true
		} else {
			picked[t] = true
		}
	}
	return slices.Sorted(maps.Keys(picked))
}
