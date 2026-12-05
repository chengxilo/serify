// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package gen

import (
	"errors"
	"fmt"
	"slices"

	"github.com/chengxilo/serify/internal/conf"
)

// Shrunk is the simplest case shrinking found.
type Shrunk struct {
	Case conf.TestCase
	// Checks is how many candidates were run; Improved, whether any of them
	// still failed.
	Checks   int
	Improved bool
}

// Shrink looks for a simpler case than the random case named that still
// fails, running at most budget candidates through fails. It works on the
// choices the case was drawn from, as Hypothesis does: it deletes runs of
// them (each element of a collection whole, then runs of up to 8), zeroes
// them, and lowers each one, keeping any change after which the replayed case
// still fails. A sequence is simpler when it is shorter, or as
// long and smaller at its first difference.
func (r *Random) Shrink(ty *conf.CasesFile, name string, budget int,
	fails func(conf.TestCase) (bool, error)) (Shrunk, error) {
	best, ok := r.choices[ty.TypeName+"/"+name]
	if !ok {
		return Shrunk{}, fmt.Errorf("%s has no random case %s", ty.TypeName, name)
	}
	var out Shrunk
	tried := map[string]bool{}
	src := replaying(best)
	if _, err := r.draw(ty, name, src); err != nil {
		return out, fmt.Errorf("replaying %s: %w", name, err)
	}
	spans := src.spans
	try := func(cand []uint64) (bool, error) {
		if out.Checks >= budget {
			return false, nil
		}
		src := replaying(cand)
		tc, err := r.draw(ty, name, src)
		var dead errDraw
		if errors.As(err, &dead) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		used := src.choices
		key := fmt.Sprint(used)
		if tried[key] || !simpler(used, best) {
			return false, nil
		}
		tried[key] = true
		out.Checks++
		failed, err := fails(tc)
		if err != nil || !failed {
			return false, err
		}
		best, spans, out.Case, out.Improved = used, src.spans, tc, true
		return true, nil
	}

	// lower binary-searches for the smallest value of choice i after which
	// the case still fails.
	lower := func(i int) (bool, error) {
		at := func(v uint64) []uint64 {
			cand := slices.Clone(best)
			cand[i] = v
			return cand
		}
		if best[i] == 0 {
			return false, nil
		}
		if ok, err := try(at(0)); ok || err != nil {
			return ok, err
		}
		lo, hi, improved := uint64(0), best[i], false
		for hi-lo > 1 && i < len(best) {
			mid := lo + (hi-lo)/2
			ok, err := try(at(mid))
			if err != nil {
				return improved, err
			}
			if ok {
				hi, improved = mid, true
			} else {
				lo = mid
			}
		}
		return improved, nil
	}

	for improved := true; improved && out.Checks < budget; {
		improved = false
		for i := len(spans) - 1; i >= 0; i-- {
			if i >= len(spans) {
				continue
			}
			s := spans[i]
			ok, err := try(slices.Delete(slices.Clone(best), s[0], s[1]))
			if err != nil {
				return out, err
			}
			improved = improved || ok
		}
		for i := 0; i < len(spans); i++ {
			s := spans[i]
			if !slices.ContainsFunc(best[s[0]:s[1]], func(v uint64) bool { return v != 0 }) {
				continue
			}
			cand := slices.Clone(best)
			clear(cand[s[0]:s[1]])
			ok, err := try(cand)
			if err != nil {
				return out, err
			}
			improved = improved || ok
		}
		for _, k := range []int{8, 4, 2, 1} {
			for i := len(best) - k; i >= 0; i-- {
				if i+k > len(best) {
					continue
				}
				ok, err := try(slices.Delete(slices.Clone(best), i, i+k))
				if err != nil {
					return out, err
				}
				improved = improved || ok
			}
		}
		for _, k := range []int{8, 4, 2, 1} {
			for i := 0; i+k <= len(best); i++ {
				if !slices.ContainsFunc(best[i:i+k], func(v uint64) bool { return v != 0 }) {
					continue
				}
				cand := slices.Clone(best)
				clear(cand[i : i+k])
				ok, err := try(cand)
				if err != nil {
					return out, err
				}
				improved = improved || ok
			}
		}
		for i := 0; i < len(best); i++ {
			ok, err := lower(i)
			if err != nil {
				return out, err
			}
			improved = improved || ok
		}
	}
	return out, nil
}

// simpler reports whether a is shorter than b, or as long and smaller at the
// first choice they differ in.
func simpler(a, b []uint64) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return slices.Compare(a, b) < 0
}
