// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package half

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFromFloat64(t *testing.T) {
	tests := []struct {
		f    Format
		x    float64
		want uint16
	}{
		{Float16, 1, 0x3c00},
		{Float16, -2, 0xc000},
		{Float16, 65504, 0x7bff},
		{Float16, 65520, 0x7c00}, // rounds past the largest finite value
		{Float16, 0.1, 0x2e66},   // 0.0999755859375
		{Float16, 5.960464477539063e-8, 0x0001},
		{Float16, 2.9802322387695312e-8, 0x0000}, // half the smallest subnormal: ties to even
		{Float16, 6.097555160522461e-5, 0x03ff},  // the largest subnormal
		{Float16, math.Copysign(0, -1), 0x8000},
		{Float16, math.Inf(-1), 0xfc00},
		{Float16, math.NaN(), 0x7e00},
		{Float16, 1 + 1.0/2048, 0x3c00}, // a tie, to the even mantissa
		{Float16, 1 + 3.0/2048, 0x3c02},
		{BFloat16, 1, 0x3f80},
		{BFloat16, 3.140625, 0x4049},
		{BFloat16, math.MaxFloat32, 0x7f80},
		{BFloat16, -0.5, 0xbf00},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, tc.f.FromFloat64(tc.x), "%v", tc.x)
	}
}

// Every 16-bit pattern but a NaN's survives ToFloat64 and back; a NaN stays a
// NaN with its payload.
func TestRoundTripsEveryPattern(t *testing.T) {
	for _, f := range []Format{Float16, BFloat16} {
		for b := range 1 << 16 {
			bits := uint16(b)
			x := f.ToFloat64(bits)
			got := f.FromFloat64(x)
			if math.IsNaN(x) {
				assert.True(t, math.IsNaN(f.ToFloat64(got)))
				continue
			}
			if got != bits {
				t.Fatalf("%#04x → %v → %#04x", bits, x, got)
			}
		}
	}
}
