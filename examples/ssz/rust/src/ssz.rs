// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The consensus types and their SSZ codec. A uint256 is a `serify::Int`,
//! which converts to its 32 little-endian bytes; a Bitlist is a `Vec<bool>`.

use serify::{Int, SerifyModel};

mod root;

const ROOT_SIZE: usize = 32;
const SIGNATURE_SIZE: usize = 96;
const UINT256_SIZE: usize = 32;
const CHECKPOINT_SIZE: usize = 8 + ROOT_SIZE;
const ATT_DATA_SIZE: usize = 8 + 8 + ROOT_SIZE + 2 * CHECKPOINT_SIZE;
const ATT_FIXED_SIZE: usize = 4 + ATT_DATA_SIZE + SIGNATURE_SIZE;
const MAX_COMMITTEE_BITS: usize = 2048;
const EXECUTION_FEE_SIZE: usize = 8 + UINT256_SIZE + ROOT_SIZE;

#[derive(SerifyModel)]
pub struct Checkpoint {
    epoch: u64,
    root: Vec<u8>,
}

#[derive(SerifyModel)]
pub struct AttestationData {
    slot: u64,
    index: u64,
    beacon_block_root: Vec<u8>,
    source: Checkpoint,
    target: Checkpoint,
}

#[derive(SerifyModel)]
pub struct Attestation {
    aggregation_bits: Vec<bool>,
    data: AttestationData,
    signature: Vec<u8>,
}

#[derive(SerifyModel)]
pub struct ExecutionFee {
    block_number: u64,
    base_fee_per_gas: Int,
    block_hash: Vec<u8>,
}

fn exact<'a>(what: &str, b: &'a [u8], n: usize) -> Result<&'a [u8], String> {
    if b.len() != n {
        return Err(format!("{what}: want {n} bytes, got {}", b.len()));
    }
    Ok(b)
}

fn u64_at(b: &[u8], at: usize) -> u64 {
    u64::from_le_bytes(b[at..at + 8].try_into().unwrap())
}

impl Checkpoint {
    pub fn to_ssz(&self) -> Result<Vec<u8>, String> {
        let mut buf = Vec::with_capacity(CHECKPOINT_SIZE);
        self.append_ssz(&mut buf)?;
        Ok(buf)
    }

    fn append_ssz(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        buf.extend(self.epoch.to_le_bytes());
        buf.extend(exact("root", &self.root, ROOT_SIZE)?);
        Ok(())
    }

    pub fn from_ssz(b: &[u8]) -> Result<Self, String> {
        let b = exact("a Checkpoint", b, CHECKPOINT_SIZE)?;
        Ok(Self {
            epoch: u64_at(b, 0),
            root: b[8..].to_vec(),
        })
    }
}

impl AttestationData {
    fn append_ssz(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        buf.extend(self.slot.to_le_bytes());
        buf.extend(self.index.to_le_bytes());
        buf.extend(exact(
            "beacon_block_root",
            &self.beacon_block_root,
            ROOT_SIZE,
        )?);
        self.source.append_ssz(buf)?;
        self.target.append_ssz(buf)
    }

    fn from_ssz(b: &[u8]) -> Result<Self, String> {
        let roots = 16 + ROOT_SIZE;
        Ok(Self {
            slot: u64_at(b, 0),
            index: u64_at(b, 8),
            beacon_block_root: b[16..roots].to_vec(),
            source: Checkpoint::from_ssz(&b[roots..roots + CHECKPOINT_SIZE])?,
            target: Checkpoint::from_ssz(&b[roots + CHECKPOINT_SIZE..])?,
        })
    }
}

impl Attestation {
    pub fn to_ssz(&self) -> Result<Vec<u8>, String> {
        if self.aggregation_bits.len() > MAX_COMMITTEE_BITS {
            return Err(format!(
                "aggregation_bits: at most {MAX_COMMITTEE_BITS} bits, got {}",
                self.aggregation_bits.len()
            ));
        }
        let mut buf = (ATT_FIXED_SIZE as u32).to_le_bytes().to_vec();
        self.data.append_ssz(&mut buf)?;
        buf.extend(exact("signature", &self.signature, SIGNATURE_SIZE)?);
        buf.extend(pack_bitlist(&self.aggregation_bits));
        Ok(buf)
    }

    pub fn from_ssz(b: &[u8]) -> Result<Self, String> {
        if b.len() < ATT_FIXED_SIZE {
            return Err(format!(
                "an Attestation's fixed part is {ATT_FIXED_SIZE} bytes, got {}",
                b.len()
            ));
        }
        let offset = u32::from_le_bytes(b[..4].try_into().unwrap()) as usize;
        if offset != ATT_FIXED_SIZE {
            return Err(format!(
                "aggregation_bits offset is {offset}, not the fixed part's length {ATT_FIXED_SIZE}"
            ));
        }
        Ok(Self {
            data: AttestationData::from_ssz(&b[4..4 + ATT_DATA_SIZE])?,
            signature: b[4 + ATT_DATA_SIZE..ATT_FIXED_SIZE].to_vec(),
            aggregation_bits: unpack_bitlist(&b[ATT_FIXED_SIZE..], MAX_COMMITTEE_BITS)
                .map_err(|e| format!("aggregation_bits: {e}"))?,
        })
    }
}

impl ExecutionFee {
    pub fn to_ssz(&self) -> Result<Vec<u8>, String> {
        let mut buf = self.block_number.to_le_bytes().to_vec();
        buf.extend(
            self.base_fee_per_gas
                .to_le_bytes(UINT256_SIZE, false)
                .map_err(|e| format!("base_fee_per_gas: {e}"))?,
        );
        buf.extend(exact("block_hash", &self.block_hash, ROOT_SIZE)?);
        Ok(buf)
    }

    pub fn from_ssz(b: &[u8]) -> Result<Self, String> {
        let b = exact("an ExecutionFee", b, EXECUTION_FEE_SIZE)?;
        Ok(Self {
            block_number: u64_at(b, 0),
            base_fee_per_gas: Int::from_le_bytes(&b[8..8 + UINT256_SIZE], false),
            block_hash: b[8 + UINT256_SIZE..].to_vec(),
        })
    }
}

/// Packs bits least-significant first, then one more 1 bit, which is how a
/// Bitlist carries its length.
fn pack_bitlist(bits: &[bool]) -> Vec<u8> {
    let mut out = vec![0u8; bits.len() / 8 + 1];
    for (i, &bit) in bits.iter().enumerate() {
        if bit {
            out[i / 8] |= 1 << (i % 8);
        }
    }
    out[bits.len() / 8] |= 1 << (bits.len() % 8);
    out
}

/// Reads a Bitlist of at most `limit` bits: its length is the position of its
/// highest set bit, which must sit in its last byte.
fn unpack_bitlist(b: &[u8], limit: usize) -> Result<Vec<bool>, String> {
    let last = *b
        .last()
        .filter(|&&last| last != 0)
        .ok_or("a Bitlist ends in a byte holding its delimiter bit")?;
    let n = 8 * (b.len() - 1) + 7 - last.leading_zeros() as usize;
    if n > limit {
        return Err(format!("at most {limit} bits, got {n}"));
    }
    Ok((0..n).map(|i| b[i / 8] & (1 << (i % 8)) != 0).collect())
}
