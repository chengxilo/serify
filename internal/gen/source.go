// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package gen

import "math/rand/v2"

// source is every choice the generator makes. Drawing, it takes them from a
// PRNG and records them; replaying, it takes them from a recorded sequence,
// and 0 past its end. The generator reads 0 as the simplest option at every
// choice (none, no elements, the first arm, the shortest length, zero), so a
// shorter or smaller sequence replays as a simpler value: what shrinking
// relies on.
type source struct {
	rng     *rand.Rand
	replay  []uint64
	choices []uint64
	// spans are the choices of each element of a collection, as [start, end).
	spans [][2]int
}

func drawing(rng *rand.Rand) *source { return &source{rng: rng} }

func replaying(choices []uint64) *source { return &source{replay: choices} }

// choose returns a choice in [0, n), or any uint64 when n is 0. A replayed
// choice out of range is taken modulo n, so every sequence replays. A choice
// of one option is not recorded: it would only make sequences longer.
func (s *source) choose(n uint64) uint64 {
	if n == 1 {
		return 0
	}
	var v uint64
	switch {
	case s.rng != nil && n == 0:
		v = s.rng.Uint64()
	case s.rng != nil:
		v = s.rng.Uint64N(n)
	case len(s.choices) < len(s.replay):
		v = s.replay[len(s.choices)]
		if n != 0 {
			v %= n
		}
	}
	s.choices = append(s.choices, v)
	return v
}

func (s *source) IntN(n int) int { return int(s.choose(uint64(n))) }

func (s *source) Uint64() uint64 { return s.choose(0) }

func (s *source) mark() int { return len(s.choices) }

func (s *source) span(start int) { s.spans = append(s.spans, [2]int{start, len(s.choices)}) }

// words returns a value that is n choices: drawn by draw from the PRNG and
// recorded, or replayed.
func (s *source) words(n int, draw func(*rand.Rand) []uint64) []uint64 {
	if s.rng != nil {
		out := draw(s.rng)
		s.choices = append(s.choices, out...)
		return out
	}
	out := make([]uint64, n)
	for i := range out {
		if len(s.choices) < len(s.replay) {
			out[i] = s.replay[len(s.choices)]
		}
		s.choices = append(s.choices, out[i])
	}
	return out
}
