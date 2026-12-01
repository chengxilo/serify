// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! Conversions between `f32` and the 16-bit float formats, IEEE-754 binary16
//! (`float16`) and `bfloat16`. A FieldMap holds either as the `f32` that holds
//! every value of both exactly.

#[derive(Clone, Copy)]
pub(crate) struct Format {
    exp_bits: u32,
    mant_bits: u32,
}

pub(crate) const FLOAT16: Format = Format {
    exp_bits: 5,
    mant_bits: 10,
};
pub(crate) const BFLOAT16: Format = Format {
    exp_bits: 8,
    mant_bits: 7,
};

const F64_MANT_BITS: u32 = 52;
const F64_EXP_MASK: i32 = 0x7ff;
const F64_BIAS: i32 = 1023;

impl Format {
    fn bias(self) -> i32 {
        (1 << (self.exp_bits - 1)) - 1
    }
    fn max_exp(self) -> i32 {
        (1 << self.exp_bits) - 1
    }
    fn mant_mask(self) -> u64 {
        (1 << self.mant_bits) - 1
    }

    /// Rounds `x` to the nearest value of the format, ties to even. A NaN keeps
    /// the top bits of its payload and is made quiet; a finite `x` beyond the
    /// format's range becomes an infinity.
    pub(crate) fn encode(self, x: f32) -> u16 {
        let b = f64::from(x).to_bits();
        let sign = ((b >> 63) as u16) << 15;
        let exp = ((b >> F64_MANT_BITS) as i32) & F64_EXP_MASK;
        let mant = b & ((1 << F64_MANT_BITS) - 1);
        let inf = sign | ((self.max_exp() as u16) << self.mant_bits);
        if exp == F64_EXP_MASK {
            return if mant == 0 {
                inf
            } else {
                inf | (mant >> (F64_MANT_BITS - self.mant_bits)) as u16 | 1 << (self.mant_bits - 1)
            };
        }
        if exp == 0 {
            return sign;
        }
        let m = mant | 1 << F64_MANT_BITS;
        let mut e = exp - F64_BIAS + self.bias();
        if e <= 0 {
            return sign | round_shift(m, F64_MANT_BITS - self.mant_bits + (1 - e) as u32) as u16;
        }
        let mut r = round_shift(m, F64_MANT_BITS - self.mant_bits);
        if r == 1 << (self.mant_bits + 1) {
            r >>= 1;
            e += 1;
        }
        if e >= self.max_exp() {
            return inf;
        }
        sign | (e as u16) << self.mant_bits | (r & self.mant_mask()) as u16
    }

    /// The value `bits` hold, exactly.
    pub(crate) fn decode(self, bits: u16) -> f32 {
        let neg = bits >> 15 == 1;
        let e = i32::from(bits >> self.mant_bits) & self.max_exp();
        let m = u64::from(bits) & self.mant_mask();
        let x = if e == self.max_exp() && m == 0 {
            f64::INFINITY
        } else if e == self.max_exp() {
            f64::from_bits(
                (F64_EXP_MASK as u64) << F64_MANT_BITS | m << (F64_MANT_BITS - self.mant_bits),
            )
        } else if e == 0 {
            m as f64 * 2f64.powi(1 - self.bias() - self.mant_bits as i32)
        } else {
            (m | 1 << self.mant_bits) as f64 * 2f64.powi(e - self.bias() - self.mant_bits as i32)
        };
        (if neg { -x } else { x }) as f32
    }
}

/// Shifts `m` right by `s`, rounding to nearest, ties to even.
fn round_shift(m: u64, s: u32) -> u64 {
    if s > 63 {
        return 0;
    }
    let (q, rem, half) = (m >> s, m & ((1 << s) - 1), 1u64 << (s - 1));
    if rem > half || (rem == half && q & 1 == 1) {
        q + 1
    } else {
        q
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn known_values() {
        assert_eq!(FLOAT16.encode(1.0), 0x3c00);
        assert_eq!(FLOAT16.encode(65504.0), 0x7bff);
        assert_eq!(FLOAT16.encode(65520.0), 0x7c00);
        assert_eq!(FLOAT16.encode(0.1), 0x2e66);
        assert_eq!(FLOAT16.encode(-0.0), 0x8000);
        assert_eq!(FLOAT16.encode(f32::NAN), 0x7e00);
        assert_eq!(BFLOAT16.encode(1.0), 0x3f80);
        assert_eq!(BFLOAT16.encode(f32::MAX), 0x7f80);
    }

    #[test]
    fn every_pattern_round_trips() {
        for f in [FLOAT16, BFLOAT16] {
            for bits in 0..=u16::MAX {
                let x = f.decode(bits);
                let back = f.encode(x);
                if x.is_nan() {
                    assert!(f.decode(back).is_nan());
                } else {
                    assert_eq!(back, bits, "{bits:#06x} -> {x}");
                }
            }
        }
    }
}
