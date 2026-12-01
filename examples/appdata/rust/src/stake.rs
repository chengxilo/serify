// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! `Stake` mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
//! container. An `int` reaches the model as a `serify::Int`, which converts to
//! fixed-width bytes and nothing else, and `bits` as a `Vec<bool>`; the layout
//! is at the top of cases/stake.serify.

use serify::{Int, SerifyModel};

use crate::wire::read_bytes;

const UINT256_BYTES: usize = 32;
const FLAG_COUNT: usize = 8;

#[derive(SerifyModel)]
pub struct Stake {
    validator: u64,
    balance: Int,
    delta: Int,
    committee: Vec<bool>,
    flags: Vec<bool>,
}

impl Stake {
    pub fn marshal(&self) -> Result<Vec<u8>, String> {
        let mut buf = self.validator.to_le_bytes().to_vec();
        buf.extend(
            self.balance
                .to_le_bytes(UINT256_BYTES, false)
                .map_err(|e| format!("balance: {e}"))?,
        );
        buf.extend(
            self.delta
                .to_le_bytes(UINT256_BYTES, true)
                .map_err(|e| format!("delta: {e}"))?,
        );
        let committee = pack_bits(&self.committee, true);
        buf.extend((committee.len() as u32).to_le_bytes());
        buf.extend(committee);
        if self.flags.len() != FLAG_COUNT {
            return Err(format!(
                "flags: want {FLAG_COUNT} bits, got {}",
                self.flags.len()
            ));
        }
        buf.extend(pack_bits(&self.flags, false));
        Ok(buf)
    }

    pub fn unmarshal(data: &[u8]) -> Result<Self, String> {
        let mut p = 0usize;
        let validator = u64::from_le_bytes(read_bytes!(data, p, 8).try_into().unwrap());
        let balance = Int::from_le_bytes(read_bytes!(data, p, UINT256_BYTES), false);
        let delta = Int::from_le_bytes(read_bytes!(data, p, UINT256_BYTES), true);
        let n = u32::from_le_bytes(read_bytes!(data, p, 4).try_into().unwrap()) as usize;
        let committee =
            unpack_bitlist(read_bytes!(data, p, n)).map_err(|e| format!("committee: {e}"))?;
        let flags = unpack_bits(read_bytes!(data, p, 1), FLAG_COUNT);
        if p != data.len() {
            return Err(format!("{} trailing bytes", data.len() - p));
        }
        Ok(Self {
            validator,
            balance,
            delta,
            committee,
            flags,
        })
    }
}

/// Packs bits least-significant first; a Bitlist adds one more 1 bit after the
/// last, which is how it carries its length.
fn pack_bits(bits: &[bool], delimited: bool) -> Vec<u8> {
    let n = bits.len();
    let mut out = vec![0u8; if delimited { n / 8 + 1 } else { n.div_ceil(8) }];
    for (i, &bit) in bits.iter().enumerate() {
        if bit {
            out[i / 8] |= 1 << (i % 8);
        }
    }
    if delimited {
        out[n / 8] |= 1 << (n % 8);
    }
    out
}

fn unpack_bits(b: &[u8], n: usize) -> Vec<bool> {
    (0..n).map(|i| b[i / 8] & (1 << (i % 8)) != 0).collect()
}

/// Reads a Bitlist: its length is the position of the highest set bit, which
/// must sit in the last byte.
fn unpack_bitlist(b: &[u8]) -> Result<Vec<bool>, String> {
    let last = *b
        .last()
        .filter(|&&last| last != 0)
        .ok_or("a Bitlist must end in a byte holding its delimiter bit")?;
    let high = 7 - last.leading_zeros() as usize;
    Ok(unpack_bits(b, 8 * (b.len() - 1) + high))
}
