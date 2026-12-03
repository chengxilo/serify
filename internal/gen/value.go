// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package gen

import (
	"encoding/hex"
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
	rand    *rand.Rand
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
		n, err := g.length(refines, depth)
		if err != nil {
			return "", err
		}
		items, err := g.items(n, t.Kind == idl.Set, func() (string, error) { return g.value(t.Elem, nil, depth+1) })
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
	n, err := g.length(refines, depth)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "{}", nil
	}
	keys, err := g.items(n, true, func() (string, error) { return g.value(t.Key, nil, depth+1) })
	if err != nil {
		return "", err
	}
	entries := make([]string, n)
	for i, k := range keys {
		v, err := g.value(t.Elem, nil, depth+1)
		if err != nil {
			return "", err
		}
		entries[i] = k + ": " + v
	}
	return "{ " + strings.Join(entries, ", ") + " }", nil
}

// items draws n values, distinct ones when distinct is set. Two literals that
// differ name two values: every literal the generator writes is canonical.
func (g *generator) items(n int, distinct bool, draw func() (string, error)) ([]string, error) {
	items := make([]string, 0, n)
	seen := map[string]bool{}
	for tries := 0; len(items) < n; tries++ {
		if tries > n*retries {
			return nil, fmt.Errorf("could not draw %d distinct values", n)
		}
		v, err := draw()
		if err != nil {
			return nil, err
		}
		if distinct && seen[v] {
			continue
		}
		seen[v] = true
		items = append(items, v)
	}
	return items, nil
}

// length draws a length every refinement admits: up to maxLen, or the shortest
// admitted when none is that short (a fixed bytes[96], say). Below the shallow
// depth it takes the shortest.
func (g *generator) length(refines []*idl.Refinement, depth int) (int, error) {
	limit := g.maxLen
	if depth >= shallowDepth {
		limit = 0
	}
	var fits []int
	for n := 0; n <= limit; n++ {
		if admitsLen(refines, n) {
			fits = append(fits, n)
		}
	}
	if len(fits) == 0 {
		return shortestLen(refines)
	}
	if g.rand.IntN(4) == 0 {
		return []int{fits[0], fits[len(fits)-1]}[g.rand.IntN(2)], nil
	}
	return fits[g.rand.IntN(len(fits))], nil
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
		return strconv.FormatBool(g.rand.IntN(2) == 0), nil
	case kind.Float16, kind.BFloat16, kind.Float32, kind.Float64:
		return g.float(base, refines), nil
	case kind.String:
		return g.str(refines, depth)
	case kind.Bytes:
		n, err := g.length(refines, depth)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "[]", nil
		}
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(g.rand.UintN(256))
		}
		return "0x" + hex.EncodeToString(b), nil
	case kind.Bits:
		n, err := g.length(refines, depth)
		if err != nil {
			return "", err
		}
		bits := make([]byte, n)
		for i := range bits {
			bits[i] = "01"[g.rand.IntN(2)]
		}
		return `"` + string(bits) + `"`, nil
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

// integer draws from one of the ranges the type admits: a third of the time an
// edge of it (or 0, 1, -1 inside it), a third uniformly, and a third from a
// random number of low bits, so values of every magnitude come up — a uniform
// uint64 is almost never below 2^53.
func (g *generator) integer(base string, refines []*idl.Refinement) (string, error) {
	lo, hi := intBounds(base)
	ranges := []idl.Range{{Lo: lo, Hi: hi}}
	for _, r := range refines {
		if len(r.Ranges) > 0 {
			ranges = r.Ranges
			break
		}
	}
	for range retries {
		rg := ranges[g.rand.IntN(len(ranges))]
		rlo, rhi := maxInt(lo, rg.Lo), minInt(hi, rg.Hi)
		if rlo.Cmp(rhi) > 0 {
			continue
		}
		n := g.intIn(rlo, rhi)
		if admitsInt(refines, n) {
			return n.String(), nil
		}
	}
	return "", fmt.Errorf("no %s value satisfies %s", base, describeRefines(refines))
}

func (g *generator) intIn(lo, hi *big.Int) *big.Int {
	span := new(big.Int).Sub(hi, lo)
	switch g.rand.IntN(3) {
	case 0:
		var edges []*big.Int
		for _, e := range []*big.Int{lo, hi, new(big.Int).Add(lo, big.NewInt(1)), new(big.Int).Sub(hi, big.NewInt(1)),
			big.NewInt(0), big.NewInt(1), big.NewInt(-1)} {
			if e.Cmp(lo) >= 0 && e.Cmp(hi) <= 0 {
				edges = append(edges, e)
			}
		}
		return edges[g.rand.IntN(len(edges))]
	case 1:
		return new(big.Int).Add(lo, g.below(new(big.Int).Add(span, big.NewInt(1))))
	}
	bits := g.rand.IntN(span.BitLen() + 1)
	low := g.below(new(big.Int).Lsh(big.NewInt(1), uint(bits)))
	return new(big.Int).Add(lo, minInt(low, span))
}

// below draws uniformly from [0, n).
func (g *generator) below(n *big.Int) *big.Int {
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
		return floatLiteral(f)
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

func floatLiteral(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	case f == 0 && math.Signbit(f):
		return "-0.0"
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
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
	n, err := g.length(refines, depth)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteByte('"')
	for range n {
		pool := runePools[g.rand.IntN(len(runePools))]
		r := pool[0] + rune(g.rand.IntN(int(pool[1]-pool[0])+1))
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
