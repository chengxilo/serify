// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package gen draws random cases for the tests of a suite, in memory. The
// cases carry no expected bytes, so the reference worker's output is what
// every other worker is held to: they compare implementations on values beyond
// the hand-written and imported ones.
package gen

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
)

// Options says what to draw.
type Options struct {
	// Count is the number of cases added to each type.
	Count int
	// Seed makes a run repeatable. Each type draws from its own stream, so
	// testing other types leaves a type's cases unchanged.
	Seed uint64
	// MaxLen bounds the length of every string, bytes, bits, list, set, bag and
	// map whose type allows a shorter one.
	MaxLen int
	// Domains are the values each worker's library can hold, by scalar: every
	// value drawn lies in all of them, so no worker is handed a case it cannot
	// run. Values outside a domain are a case gap to declare, never a draw.
	Domains []conf.Domains
}

// Random is the random cases a run added, with the choices each was drawn
// from, so that a failing one can be shrunk.
type Random struct {
	o       Options
	schema  *idl.Schema
	choices map[string][]uint64 // "Type/case" → choices
}

// AddRandom adds o.Count random cases to every type in set. Each case keeps
// its literal as its Source, decoded the way a case in a .serify file is, so
// the value tested is the value a report shows.
func AddRandom(set *conf.CasesSet, o Options) (*Random, error) {
	if o.Count < 1 {
		return nil, fmt.Errorf("count must be at least 1, got %d", o.Count)
	}
	if o.MaxLen < 0 {
		return nil, fmt.Errorf("max length must not be negative, got %d", o.MaxLen)
	}
	r := &Random{o: o, schema: set.Schema, choices: map[string][]uint64{}}
	for _, ty := range set.Types {
		h := fnv.New64a()
		h.Write([]byte(ty.TypeName))
		rng := rand.New(rand.NewPCG(o.Seed, h.Sum64()))
		for i := 1; i <= o.Count; i++ {
			name := fmt.Sprintf("%s%d", conf.RandomPrefix, i)
			src := drawing(rng)
			tc, err := r.draw(ty, name, src)
			if err != nil {
				return nil, fmt.Errorf("test %s: %w", ty.TypeName, err)
			}
			r.choices[ty.TypeName+"/"+name] = src.choices
			ty.Cases = append(ty.Cases, tc)
		}
	}
	return r, nil
}

// errDraw marks a choice sequence the generator cannot make a value from, such
// as one that leaves too few distinct elements for a set: a dead end for
// shrinking, not a bug.
type errDraw struct{ err error }

func (e errDraw) Error() string { return e.err.Error() }

func (r *Random) draw(ty *conf.CasesFile, name string, src *source) (conf.TestCase, error) {
	g := &generator{schema: r.schema, rand: src, maxLen: r.o.MaxLen, domains: r.o.Domains}
	lit, err := g.value(&idl.Type{Kind: idl.Named, Name: ty.TypeName}, nil, 0)
	if err != nil {
		return conf.TestCase{}, errDraw{err}
	}
	data, err := conf.DecodeLiteral(ty.Root, name, lit)
	if err != nil {
		return conf.TestCase{}, fmt.Errorf("the value drawn does not load, a bug in serify: %s: %w", lit, err)
	}
	return conf.TestCase{Name: name, Data: data, Source: "case " + name + " = " + lit}, nil
}
