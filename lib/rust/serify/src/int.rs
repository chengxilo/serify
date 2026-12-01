// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! [`Int`], the value of a schema `int`.

use std::fmt;
use std::str::FromStr;

/// An integer of any size, the value of a schema `int`.
///
/// serify takes no big-integer dependency (docs/spec/idl.md, Decision 6): a
/// codec needs bytes, not arithmetic, so an `Int` converts to and from
/// fixed-width two's-complement bytes and decimal text, and nothing more. A
/// worker that wants arithmetic converts to its own big-integer type through
/// those.
#[derive(Debug, Clone, Default, PartialEq, Eq, Hash)]
pub struct Int {
    negative: bool,
    /// The magnitude, big-endian, with no leading zero byte; empty for zero.
    magnitude: Vec<u8>,
}

impl Int {
    fn new(negative: bool, mut magnitude: Vec<u8>) -> Self {
        let first = magnitude
            .iter()
            .position(|&b| b != 0)
            .unwrap_or(magnitude.len());
        magnitude.drain(..first);
        let negative = negative && !magnitude.is_empty();
        Self {
            negative,
            magnitude,
        }
    }

    pub fn is_negative(&self) -> bool {
        self.negative
    }

    /// Reads big-endian bytes; with `signed`, as two's complement.
    pub fn from_be_bytes(bytes: &[u8], signed: bool) -> Self {
        if signed && bytes.first().is_some_and(|b| b & 0x80 != 0) {
            Self::new(true, negate(bytes))
        } else {
            Self::new(false, bytes.to_vec())
        }
    }

    /// Reads little-endian bytes; with `signed`, as two's complement.
    pub fn from_le_bytes(bytes: &[u8], signed: bool) -> Self {
        let mut be = bytes.to_vec();
        be.reverse();
        Self::from_be_bytes(&be, signed)
    }

    /// Writes exactly `width` big-endian bytes; with `signed`, as two's
    /// complement. Fails when the value does not fit.
    pub fn to_be_bytes(&self, width: usize, signed: bool) -> Result<Vec<u8>, String> {
        let too_big = || {
            format!(
                "{self} does not fit in {width} {}bytes",
                if signed { "signed " } else { "" }
            )
        };
        if self.negative && !signed {
            return Err(format!("{self} is negative, so it has no unsigned bytes"));
        }
        if self.magnitude.len() > width {
            return Err(too_big());
        }
        let mut out = vec![0u8; width - self.magnitude.len()];
        out.extend_from_slice(&self.magnitude);
        if self.negative {
            out = negate(&out);
        }
        let top_set = out.first().is_some_and(|b| b & 0x80 != 0);
        if signed && top_set != self.negative {
            return Err(too_big());
        }
        Ok(out)
    }

    /// Writes exactly `width` little-endian bytes; with `signed`, as two's
    /// complement. Fails when the value does not fit.
    pub fn to_le_bytes(&self, width: usize, signed: bool) -> Result<Vec<u8>, String> {
        let mut out = self.to_be_bytes(width, signed)?;
        out.reverse();
        Ok(out)
    }
}

/// Two's-complement negation of a big-endian byte string, at its own width.
fn negate(bytes: &[u8]) -> Vec<u8> {
    let mut out: Vec<u8> = bytes.iter().map(|b| !b).collect();
    for b in out.iter_mut().rev() {
        let (sum, carry) = b.overflowing_add(1);
        *b = sum;
        if !carry {
            break;
        }
    }
    out
}

impl From<u128> for Int {
    fn from(v: u128) -> Self {
        Self::new(false, v.to_be_bytes().to_vec())
    }
}

impl From<i128> for Int {
    fn from(v: i128) -> Self {
        Self::from_be_bytes(&v.to_be_bytes(), true)
    }
}

impl FromStr for Int {
    type Err = String;

    /// Parses decimal text, with an optional leading `-`.
    fn from_str(s: &str) -> Result<Self, String> {
        let (negative, digits) = match s.strip_prefix('-') {
            Some(rest) => (true, rest),
            None => (false, s),
        };
        if digits.is_empty() || !digits.bytes().all(|c| c.is_ascii_digit()) {
            return Err(format!("{s:?} is not a decimal integer"));
        }
        let mut magnitude: Vec<u8> = Vec::new();
        for d in digits.bytes() {
            let mut carry = u32::from(d - b'0');
            for b in magnitude.iter_mut().rev() {
                let x = u32::from(*b) * 10 + carry;
                *b = x as u8;
                carry = x >> 8;
            }
            while carry > 0 {
                magnitude.insert(0, carry as u8);
                carry >>= 8;
            }
        }
        Ok(Self::new(negative, magnitude))
    }
}

impl fmt::Display for Int {
    /// Writes decimal text.
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.magnitude.is_empty() {
            return f.write_str("0");
        }
        let mut rest = self.magnitude.clone();
        let mut digits = Vec::new();
        while !rest.is_empty() {
            let mut rem = 0u32;
            for b in rest.iter_mut() {
                let x = (rem << 8) | u32::from(*b);
                *b = (x / 10) as u8;
                rem = x % 10;
            }
            digits.push(b'0' + rem as u8);
            let first = rest.iter().position(|&b| b != 0).unwrap_or(rest.len());
            rest.drain(..first);
        }
        if self.negative {
            digits.push(b'-');
        }
        digits.reverse();
        f.write_str(std::str::from_utf8(&digits).expect("ASCII digits"))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn decimal_round_trips() {
        for s in [
            "0",
            "1",
            "-1",
            "255",
            "256",
            "-128",
            "115792089237316195423570985008687907853269984665640564039457584007913129639935",
            "-2037035976334486086268445688409378161051468393665936250636140449354381299763336706183397376",
        ] {
            assert_eq!(s.parse::<Int>().unwrap().to_string(), s);
        }
        assert_eq!("-0".parse::<Int>().unwrap(), Int::default());
        for bad in ["", "-", "1.5", "0x10", "+1", " 1"] {
            assert!(bad.parse::<Int>().is_err(), "{bad:?}");
        }
    }

    #[test]
    fn fixed_width_bytes() {
        assert_eq!(
            Int::from(-1i128).to_le_bytes(2, true).unwrap(),
            [0xff, 0xff]
        );
        assert_eq!(Int::from(-128i128).to_be_bytes(1, true).unwrap(), [0x80]);
        assert!(Int::from(-129i128).to_be_bytes(1, true).is_err());
        assert!(Int::from(128u128).to_be_bytes(1, true).is_err());
        assert_eq!(Int::from(255u128).to_be_bytes(1, false).unwrap(), [0xff]);
        assert!(Int::from(256u128).to_be_bytes(1, false).is_err());
        assert!(Int::from(-1i128).to_be_bytes(4, false).is_err());
        assert_eq!(Int::from_le_bytes(&[0xff, 0xff], true), Int::from(-1i128));
        assert_eq!(
            Int::from_le_bytes(&[0xff, 0xff], false),
            Int::from(65535u128)
        );

        let max: Int =
            "115792089237316195423570985008687907853269984665640564039457584007913129639935"
                .parse()
                .unwrap();
        assert_eq!(max.to_le_bytes(32, false).unwrap(), [0xff; 32]);
        assert_eq!(Int::from_le_bytes(&[0xff; 32], false), max);
        assert_eq!(
            Int::from(i128::MIN),
            Int::from_be_bytes(&i128::MIN.to_be_bytes(), true)
        );
        assert_eq!(Int::from(i128::MIN).to_string(), i128::MIN.to_string());
    }
}
