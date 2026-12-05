// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package gen

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/half"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
)

const (
	// shallowDepth is how deep a value grows freely; below it the generator
	// takes the smallest value a type allows (none, no elements, an arm with no
	// payload), which is what ends a recursive type.
	shallowDepth = 4
	// depthLimit stops a type that recursion cannot end, such as a record that
	// always holds itself.
	depthLimit = 64
	// retries bounds the draws for a value every refinement on it admits, and
	// for a set's or map's distinct elements.
	retries = 100
)

type generator struct {
	schema  *idl.Schema
	rand    *source
	maxLen  int
	domains []conf.Domains
}

// value writes a random value of t as a case literal. refines are the
// refinements of the uses t was reached through, which the value must satisfy
// as well as t's own.
func (g *generator) value(t *idl.Type, refines []*idl.Refinement, depth int) (string, error) {
	if depth > depthLimit {
		return "", fmt.Errorf("%s: the type nests deeper than %d without a way to stop", t.Pos, depthLimit)
	}
	for t.Kind == idl.Named {
		if t.Refine != nil {
			refines = append(refines, t.Refine)
		}
		d := g.schema.Lookup(t.Name)
		if d.Alias == nil {
			return g.decl(d, depth)
		}
		t = d.Alias
	}
	if t.Refine != nil {
		refines = append(refines, t.Refine)
	}
	switch t.Kind {
	case idl.Scalar:
		return g.scalar(t.Scalar, refines, depth)
	case idl.List, idl.Set, idl.Bag:
		draw := func() (string, string, error) {
			v, err := g.value(t.Elem, nil, depth+1)
			return v, v, err
		}
		items, err := g.elements(refines, depth, t.Kind == idl.Set, draw)
		if err != nil {
			return "", err
		}
		return "[" + strings.Join(items, ", ") + "]", nil
	case idl.Option:
		if depth >= shallowDepth || g.rand.IntN(4) == 0 {
			return "null", nil
		}
		v, err := g.value(t.Elem, nil, depth+1)
		if err != nil {
			return "", err
		}
		if elem, _ := g.schema.Underlying(t.Elem); elem != nil && elem.Kind == idl.Option {
			return "some(" + v + ")", nil
		}
		return v, nil
	case idl.Map, idl.OMap:
		return g.mapValue(t, refines, depth)
	}
	return "", fmt.Errorf("%s: no generator for this type", t.Pos)
}

func (g *generator) decl(d *idl.Decl, depth int) (string, error) {
	if d.Arms == nil {
		fields := make([]string, len(d.Fields))
		for i, f := range d.Fields {
			v, err := g.value(f.Type, nil, depth+1)
			if err != nil {
				return "", err
			}
			fields[i] = f.Name + ": " + v
		}
		return "{ " + strings.Join(fields, ", ") + " }", nil
	}
	arms := d.Arms
	if depth >= shallowDepth {
		var bare []*idl.Arm
		for _, a := range d.Arms {
			if a.Payload == nil {
				bare = append(bare, a)
			}
		}
		if len(bare) > 0 {
			arms = bare
		}
	}
	a := arms[g.rand.IntN(len(arms))]
	if a.Payload == nil {
		return a.Name, nil
	}
	v, err := g.value(a.Payload, nil, depth+1)
	if err != nil {
		return "", err
	}
	return a.Name + "(" + v + ")", nil
}

func (g *generator) mapValue(t *idl.Type, refines []*idl.Refinement, depth int) (string, error) {
	entries, err := g.elements(refines, depth, true, func() (string, string, error) {
		k, err := g.value(t.Key, nil, depth+1)
		if err != nil {
			return "", "", err
		}
		v, err := g.value(t.Elem, nil, depth+1)
		return k + ": " + v, k, err
	})
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "{}", nil
	}
	return "{ " + strings.Join(entries, ", ") + " }", nil
}

// eagerSteps is how finely a collection's eagerness to grow is chosen: from 0,
// the shortest length, through continuing with chance 1/eagerSteps … up to
// eagerSteps, the longest.
const eagerSteps = 16

// elements draws a collection's elements one at a time until it has a length
// every refinement admits, up to maxLen (or the shortest admitted, when none
// is that short), and a choice says stop. Below the shallow depth it stops at
// the shortest. draw returns an element and its key, which must be distinct
// when distinct is set.
//
// Each element's choices, with the choice to draw it, are a span the shrinker
// can delete whole: the collection comes out one shorter, and every choice
// after it means what it meant before.
func (g *generator) elements(refines []*idl.Refinement, depth int, distinct bool,
	draw func() (string, string, error)) ([]string, error) {
	limit := g.maxLen
	if depth >= shallowDepth {
		limit = 0
	}
	fits := map[int]bool{}
	last := -1
	for n := 0; n <= limit; n++ {
		if admitsLen(refines, n) {
			fits[n], last = true, n
		}
	}
	if last < 0 {
		n, err := shortestLen(refines)
		if err != nil {
			return nil, err
		}
		fits[n], last = true, n
	}
	eager := 0
	if len(fits) > 1 {
		eager = g.rand.IntN(eagerSteps + 1)
	}
	var items []string
	seen := map[string]bool{}
	for n := 0; n < last; n++ {
		start := g.rand.mark()
		if fits[n] && !g.more(eager) {
			break
		}
		for tries := 0; ; tries++ {
			if tries == retries {
				return nil, fmt.Errorf("could not draw %d distinct values", n+1)
			}
			v, key, err := draw()
			if err != nil {
				return nil, err
			}
			if distinct && seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, v)
			break
		}
		g.rand.span(start)
	}
	return items, nil
}

func (g *generator) more(eager int) bool {
	switch eager {
	case 0:
		return false
	case eagerSteps:
		return true
	}
	return g.rand.IntN(eagerSteps) >= eagerSteps-eager
}

func admitsLen(refines []*idl.Refinement, n int) bool {
	for _, r := range refines {
		if !r.ContainsLen(n) {
			return false
		}
	}
	return true
}

func shortestLen(refines []*idl.Refinement) (int, error) {
	shortest := -1
	for _, r := range refines {
		for _, rg := range r.Ranges {
			if rg.Lo == nil || !rg.Lo.IsInt64() {
				continue
			}
			n := int(rg.Lo.Int64())
			if admitsLen(refines, n) && (shortest < 0 || n < shortest) {
				shortest = n
			}
		}
	}
	if shortest < 0 {
		return 0, fmt.Errorf("no length satisfies %s", describeRefines(refines))
	}
	return shortest, nil
}

func describeRefines(refines []*idl.Refinement) string {
	srcs := make([]string, len(refines))
	for i, r := range refines {
		srcs[i] = r.Src
	}
	return strings.Join(srcs, " and ")
}

func (g *generator) scalar(base string, refines []*idl.Refinement, depth int) (string, error) {
	for _, d := range g.domains {
		if r := d[base]; r != nil {
			refines = append(refines, r)
		}
	}
	switch base {
	case kind.Bool:
		return strconv.FormatBool(g.rand.IntN(2) == 1), nil
	case kind.Float16, kind.BFloat16, kind.Float32, kind.Float64:
		return g.float(base, refines), nil
	case kind.String:
		return g.str(refines, depth)
	case kind.Bytes:
		b, err := g.elements(refines, depth, false, func() (string, string, error) {
			return hex.EncodeToString([]byte{byte(g.rand.IntN(256))}), "", nil
		})
		if err != nil {
			return "", err
		}
		if len(b) == 0 {
			return "[]", nil
		}
		return "0x" + strings.Join(b, ""), nil
	case kind.Bits:
		bits, err := g.elements(refines, depth, false, func() (string, string, error) {
			return string("01"[g.rand.IntN(2)]), "", nil
		})
		if err != nil {
			return "", err
		}
		return `"` + strings.Join(bits, "") + `"`, nil
	}
	return g.integer(base, refines)
}

// unboundedInt is how far an `int` with no bound on a side reaches: past every
// fixed width, which is where implementations disagree.
var unboundedInt = new(big.Int).Lsh(big.NewInt(1), 256)

func intBounds(base string) (lo, hi *big.Int) {
	one := big.NewInt(1)
	pow := func(n uint) *big.Int { return new(big.Int).Lsh(one, n) }
	unsigned := func(bits uint) (*big.Int, *big.Int) { return big.NewInt(0), new(big.Int).Sub(pow(bits), one) }
	signed := func(bits uint) (*big.Int, *big.Int) {
		return new(big.Int).Neg(pow(bits - 1)), new(big.Int).Sub(pow(bits-1), one)
	}
	switch base {
	case kind.Uint8:
		return unsigned(8)
	case kind.Uint16:
		return unsigned(16)
	case kind.Uint32:
		return unsigned(32)
	case kind.Uint64:
		return unsigned(64)
	case kind.Uint128:
		return unsigned(128)
	case kind.Int8:
		return signed(8)
	case kind.Int16:
		return signed(16)
	case kind.Int32:
		return signed(32)
	case kind.Int64:
		return signed(64)
	case kind.Int128:
		return signed(128)
	}
	return new(big.Int).Neg(unboundedInt), unboundedInt
}

// integer draws from one of the ranges the type admits: a third of the time a
// random number of low bits away from the value nearest 0, so values of every
// magnitude come up (a uniform uint64 is almost never below 2^53), a third an
// edge of it (or 0, 1, -1 inside it), and a third uniformly.
//
// The choice recorded is the value itself, as its place in the order 0, 1, -1,
// 2, -2, … outward from the admitted value nearest 0, in a fixed number of
// 64-bit words: every value of the type takes the same choices, and a smaller
// choice is a value nearer 0, which is what shrinking needs.
func (g *generator) integer(base string, refines []*idl.Refinement) (string, error) {
	lo, hi := intBounds(base)
	ranges := []idl.Range{{Lo: lo, Hi: hi}}
	for _, r := range refines {
		if len(r.Ranges) > 0 {
			ranges = r.Ranges
			break
		}
	}
	var alo, ahi *big.Int
	for _, rg := range ranges {
		rlo, rhi := maxInt(lo, rg.Lo), minInt(hi, rg.Hi)
		if rlo.Cmp(rhi) <= 0 {
			alo, ahi = minInt(rlo, alo), maxInt(rhi, ahi)
		}
	}
	if alo == nil {
		return "", fmt.Errorf("no %s value satisfies %s", base, describeRefines(refines))
	}
	order := newOutward(alo, ahi)
	var drawErr error
	words := g.rand.words(order.words, func(rng *rand.Rand) []uint64 {
		fresh := &generator{schema: g.schema, rand: drawing(rng), maxLen: g.maxLen, domains: g.domains}
		n, err := fresh.drawInteger(lo, hi, ranges, refines)
		if err != nil {
			drawErr = err
			return make([]uint64, order.words)
		}
		return order.encode(n)
	})
	if drawErr != nil {
		return "", fmt.Errorf("no %s value satisfies %s: %w", base, describeRefines(refines), drawErr)
	}
	n := order.decode(words)
	if !admitsInt(refines, n) {
		return "", fmt.Errorf("%s is not a %s value %s admits", n, base, describeRefines(refines))
	}
	return n.String(), nil
}

func (g *generator) drawInteger(lo, hi *big.Int, ranges []idl.Range, refines []*idl.Refinement) (*big.Int, error) {
	for range retries {
		rg := ranges[g.rand.IntN(len(ranges))]
		rlo, rhi := maxInt(lo, rg.Lo), minInt(hi, rg.Hi)
		if rlo.Cmp(rhi) > 0 {
			continue
		}
		n := g.intIn(rlo, rhi)
		if admitsInt(refines, n) {
			return n, nil
		}
	}
	return nil, errors.New("every draw fell outside it")
}

// outward orders the integers in [lo, hi] by distance from the one nearest 0,
// the side above first at each distance: near, near+1, near-1, near+2, ….
type outward struct {
	near, up, down *big.Int // up and down: how far the range reaches each way
	words          int
}

func newOutward(lo, hi *big.Int) outward {
	near := minInt(maxInt(big.NewInt(0), lo), hi)
	o := outward{near: near, up: new(big.Int).Sub(hi, near), down: new(big.Int).Sub(near, lo)}
	o.words = max(1, (new(big.Int).Add(o.up, o.down).BitLen()+63)/64)
	return o
}

func (o outward) encode(n *big.Int) []uint64 {
	d := new(big.Int).Sub(n, o.near)
	above := d.Sign() > 0
	d.Abs(d)
	both := minInt(o.up, o.down)
	k := new(big.Int)
	switch {
	case d.Sign() == 0:
	case d.Cmp(both) <= 0 && above:
		k.Lsh(d, 1).Sub(k, big.NewInt(1))
	case d.Cmp(both) <= 0:
		k.Lsh(d, 1)
	default:
		k.Lsh(both, 1).Add(k, d).Sub(k, both)
	}
	out := make([]uint64, o.words)
	for i := o.words - 1; i >= 0; i-- {
		out[i] = new(big.Int).And(k, new(big.Int).SetUint64(math.MaxUint64)).Uint64()
		k.Rsh(k, 64)
	}
	return out
}

// decode is encode's inverse; a place past the last is the last.
func (o outward) decode(words []uint64) *big.Int {
	k := new(big.Int)
	for _, w := range words {
		k.Lsh(k, 64).Or(k, new(big.Int).SetUint64(w))
	}
	k = minInt(k, new(big.Int).Add(o.up, o.down))
	both := minInt(o.up, o.down)
	if k.Cmp(new(big.Int).Lsh(both, 1)) <= 0 {
		d := new(big.Int).Rsh(new(big.Int).Add(k, big.NewInt(1)), 1)
		if k.Bit(0) == 1 {
			return d.Add(o.near, d)
		}
		return d.Sub(o.near, d)
	}
	d := new(big.Int).Sub(k, both)
	if o.up.Cmp(o.down) > 0 {
		return d.Add(o.near, d)
	}
	return d.Sub(o.near, d)
}

func (g *generator) intIn(lo, hi *big.Int) *big.Int {
	span := new(big.Int).Sub(hi, lo)
	switch g.rand.IntN(3) {
	case 0:
		// A random number of low bits away from the value nearest 0, so values of
		// every magnitude come up, and smaller choices are smaller values.
		near := minInt(maxInt(big.NewInt(0), lo), hi)
		bits := g.rand.IntN(span.BitLen() + 1)
		mag := g.below(new(big.Int).Lsh(big.NewInt(1), uint(bits)))
		if mag.Sign() != 0 && (near.Cmp(hi) == 0 || (near.Cmp(lo) != 0 && g.rand.IntN(2) == 1)) {
			mag.Neg(mag)
		}
		return minInt(maxInt(new(big.Int).Add(near, mag), lo), hi)
	case 1:
		var edges []*big.Int
		for _, e := range []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(-1), lo, hi,
			new(big.Int).Add(lo, big.NewInt(1)), new(big.Int).Sub(hi, big.NewInt(1))} {
			if e.Cmp(lo) >= 0 && e.Cmp(hi) <= 0 {
				edges = append(edges, e)
			}
		}
		return edges[g.rand.IntN(len(edges))]
	}
	return new(big.Int).Add(lo, g.below(new(big.Int).Add(span, big.NewInt(1))))
}

// below draws uniformly from [0, n).
func (g *generator) below(n *big.Int) *big.Int {
	if n.Cmp(big.NewInt(1)) == 0 {
		return new(big.Int)
	}
	bits := n.BitLen()
	for {
		v := new(big.Int)
		for i := 0; i < bits; i += 64 {
			v.Lsh(v, 64).Or(v, new(big.Int).SetUint64(g.rand.Uint64()))
		}
		v.Rsh(v, uint((bits+63)/64*64-bits))
		if v.Cmp(n) < 0 {
			return v
		}
	}
}

func admitsInt(refines []*idl.Refinement, n *big.Int) bool {
	for _, r := range refines {
		if !r.ContainsInt(n) {
			return false
		}
	}
	return true
}

func maxInt(a, b *big.Int) *big.Int {
	if b != nil && b.Cmp(a) > 0 {
		return b
	}
	return a
}

func minInt(a, b *big.Int) *big.Int {
	if b != nil && b.Cmp(a) < 0 {
		return b
	}
	return a
}

// float draws a random bit pattern of the width, or a quarter of the time one
// of the values implementations trip on. Its literal is exact: a value of any
// width is a float64, which the shortest round-tripping form spells exactly.
func (g *generator) float(base string, refines []*idl.Refinement) string {
	finite := false
	for _, r := range refines {
		finite = finite || r.Finite
	}
	for {
		var f float64
		if g.rand.IntN(4) == 0 {
			specials := []float64{0, math.Copysign(0, -1), 1, -1, math.Inf(1), math.Inf(-1), math.NaN(),
				g.fromBits(base, 1), g.fromBits(base, g.maxFiniteBits(base))}
			f = specials[g.rand.IntN(len(specials))]
		} else {
			f = g.fromBits(base, g.rand.Uint64())
		}
		if finite && (math.IsNaN(f) || math.IsInf(f, 0)) {
			continue
		}
		return idl.FloatLiteral(f)
	}
}

func (g *generator) fromBits(base string, bits uint64) float64 {
	switch base {
	case kind.Float16:
		return half.Float16.ToFloat64(uint16(bits))
	case kind.BFloat16:
		return half.BFloat16.ToFloat64(uint16(bits))
	case kind.Float32:
		return float64(math.Float32frombits(uint32(bits)))
	}
	return math.Float64frombits(bits)
}

func (g *generator) maxFiniteBits(base string) uint64 {
	switch base {
	case kind.Float16:
		return 0x7bff
	case kind.BFloat16:
		return 0x7f7f
	case kind.Float32:
		return uint64(math.Float32bits(math.MaxFloat32))
	}
	return math.Float64bits(math.MaxFloat64)
}

// runePools are drawn from for strings: ASCII most often, then characters of
// two, three and four UTF-8 bytes.
var runePools = [][2]rune{{0x20, 0x7e}, {0x20, 0x7e}, {0xa0, 0x7ff}, {0x4e00, 0x9fff}, {0x1f300, 0x1faff}}

func (g *generator) str(refines []*idl.Refinement, depth int) (string, error) {
	for _, r := range refines {
		if r.Pattern != nil {
			return "", fmt.Errorf("cannot generate a string matching the pattern of %s", r.Src)
		}
	}
	runes, err := g.elements(refines, depth, false, func() (string, string, error) {
		pool := runePools[g.rand.IntN(len(runePools))]
		return string(pool[0] + rune(g.rand.IntN(int(pool[1]-pool[0])+1))), "", nil
	})
	if err != nil {
		return "", err
	}
	return idl.Quote(strings.Join(runes, "")), nil
}
