// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package half converts between float64 and the 16-bit float formats: IEEE-754
// binary16 (float16) and bfloat16.
package half

import "math"

// Format is a 16-bit float layout: a sign bit, then exponent and mantissa.
type Format struct {
	expBits, mantBits uint
}

// The two 16-bit float formats.
var (
	Float16  = Format{expBits: 5, mantBits: 10}
	BFloat16 = Format{expBits: 8, mantBits: 7}
)

const (
	f64MantBits = 52
	f64ExpMask  = 0x7ff
	f64Bias     = 1023
)

func (f Format) bias() int        { return 1<<(f.expBits-1) - 1 }
func (f Format) maxExp() int      { return 1<<f.expBits - 1 }
func (f Format) mantMask() uint64 { return 1<<f.mantBits - 1 }

// FromFloat64 rounds x to the nearest value of f, ties to even. A NaN keeps the
// top bits of its payload and is made quiet; a finite x beyond f's range
// becomes an infinity.
func (f Format) FromFloat64(x float64) uint16 {
	b := math.Float64bits(x)
	sign := uint16(b>>63) << 15
	exp := int(b>>f64MantBits) & f64ExpMask
	mant := b & (1<<f64MantBits - 1)
	inf := sign | uint16(f.maxExp())<<f.mantBits
	switch {
	case exp == f64ExpMask && mant == 0:
		return inf
	case exp == f64ExpMask:
		return inf | uint16(mant>>(f64MantBits-f.mantBits)) | 1<<(f.mantBits-1)
	case exp == 0:
		// Zero, or a float64 subnormal: far below the smallest 16-bit value.
		return sign
	}
	m := mant | 1<<f64MantBits
	e := exp - f64Bias + f.bias()
	if e <= 0 {
		// A subnormal of f: the implicit bit moves into the mantissa.
		return sign | uint16(roundShift(m, f64MantBits-f.mantBits+uint(1-e)))
	}
	r := roundShift(m, f64MantBits-f.mantBits)
	if r == 1<<(f.mantBits+1) {
		r >>= 1
		e++
	}
	if e >= f.maxExp() {
		return inf
	}
	return sign | uint16(e)<<f.mantBits | uint16(r&f.mantMask())
}

// roundShift shifts m right by s, rounding to nearest, ties to even.
func roundShift(m uint64, s uint) uint64 {
	if s > 63 {
		return 0
	}
	q, rem, half := m>>s, m&(1<<s-1), uint64(1)<<(s-1)
	if rem > half || rem == half && q&1 == 1 {
		q++
	}
	return q
}

// ToFloat64 returns the value bits hold in f, exactly.
func (f Format) ToFloat64(bits uint16) float64 {
	neg := bits>>15 == 1
	e := int(bits>>f.mantBits) & f.maxExp()
	m := uint64(bits) & f.mantMask()
	var x float64
	switch {
	case e == f.maxExp() && m == 0:
		x = math.Inf(1)
	case e == f.maxExp():
		x = math.Float64frombits(f64ExpMask<<f64MantBits | m<<(f64MantBits-f.mantBits))
	case e == 0:
		x = math.Ldexp(float64(m), 1-f.bias()-int(f.mantBits))
	default:
		x = math.Ldexp(float64(m|1<<f.mantBits), e-f.bias()-int(f.mantBits))
	}
	if neg {
		x = math.Copysign(x, -1)
	}
	return x
}
