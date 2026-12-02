// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! hash_tree_root, as SSZ defines it: every value packed into 32-byte chunks,
//! the chunks Merkleized with SHA-256 over a tree with room for the type's
//! limit, and a list's root hashed with its length.

use sha2::{Digest, Sha256};

use super::{
    Attestation, AttestationData, Checkpoint, MAX_COMMITTEE_BITS, ROOT_SIZE, SIGNATURE_SIZE,
};

type Chunk = [u8; 32];

fn hash_pair(a: &Chunk, b: &Chunk) -> Chunk {
    let mut h = Sha256::new();
    h.update(a);
    h.update(b);
    h.finalize().into()
}

fn u64_chunk(v: u64) -> Chunk {
    let mut c = [0; 32];
    c[..8].copy_from_slice(&v.to_le_bytes());
    c
}

/// Splits bytes into chunks, the last padded with zeros.
fn pack(b: &[u8]) -> Vec<Chunk> {
    b.chunks(32)
        .map(|part| {
            let mut c = [0; 32];
            c[..part.len()].copy_from_slice(part);
            c
        })
        .collect()
}

/// Hashes chunks pairwise up to one root, over a tree whose width is limit
/// chunks rounded up to a power of two, the missing leaves zero.
fn merkleize(chunks: &[Chunk], limit: usize) -> Chunk {
    let mut layer = chunks.to_vec();
    layer.resize(limit.max(1).next_power_of_two(), [0; 32]);
    while layer.len() > 1 {
        layer = layer
            .chunks(2)
            .map(|pair| hash_pair(&pair[0], &pair[1]))
            .collect();
    }
    layer[0]
}

/// A list's root: its contents' root hashed with its length.
fn mix_in_length(root: &Chunk, n: usize) -> Chunk {
    hash_pair(root, &u64_chunk(n as u64))
}

/// Packs the bits without the delimiter bit a Bitlist's encoding carries: the
/// length is mixed in instead.
fn bitlist_root(bits: &[bool], limit: usize) -> Chunk {
    let mut packed = vec![0u8; bits.len().div_ceil(8)];
    for (i, &bit) in bits.iter().enumerate() {
        if bit {
            packed[i / 8] |= 1 << (i % 8);
        }
    }
    mix_in_length(&merkleize(&pack(&packed), limit.div_ceil(256)), bits.len())
}

fn bytes_root(field: &str, b: &[u8], size: usize) -> Result<Chunk, String> {
    if b.len() != size {
        return Err(format!("{field}: want {size} bytes, got {}", b.len()));
    }
    Ok(merkleize(&pack(b), size.div_ceil(32)))
}

impl Checkpoint {
    fn root(&self) -> Result<Chunk, String> {
        let root = bytes_root("root", &self.root, ROOT_SIZE)?;
        Ok(merkleize(&[u64_chunk(self.epoch), root], 2))
    }

    pub fn hash_tree_root(&self) -> Result<Vec<u8>, String> {
        Ok(self.root()?.to_vec())
    }
}

impl AttestationData {
    fn root(&self) -> Result<Chunk, String> {
        let block = bytes_root("beacon_block_root", &self.beacon_block_root, ROOT_SIZE)?;
        let source = self.source.root().map_err(|e| format!("source: {e}"))?;
        let target = self.target.root().map_err(|e| format!("target: {e}"))?;
        Ok(merkleize(
            &[
                u64_chunk(self.slot),
                u64_chunk(self.index),
                block,
                source,
                target,
            ],
            5,
        ))
    }
}

impl Attestation {
    pub fn hash_tree_root(&self) -> Result<Vec<u8>, String> {
        if self.aggregation_bits.len() > MAX_COMMITTEE_BITS {
            return Err(format!(
                "aggregation_bits: at most {MAX_COMMITTEE_BITS} bits, got {}",
                self.aggregation_bits.len()
            ));
        }
        let bits = bitlist_root(&self.aggregation_bits, MAX_COMMITTEE_BITS);
        let data = self.data.root()?;
        let sig = bytes_root("signature", &self.signature, SIGNATURE_SIZE)?;
        Ok(merkleize(&[bits, data, sig], 3).to_vec())
    }
}
