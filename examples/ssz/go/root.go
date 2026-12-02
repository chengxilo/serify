// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// hash_tree_root, as SSZ defines it: every value packed into 32-byte chunks, the
// chunks Merkleized with SHA-256 over a tree with room for the type's limit,
// and a list's root hashed with its length.

type chunk = [32]byte

func uint64Chunk(v uint64) chunk {
	var c chunk
	binary.LittleEndian.PutUint64(c[:], v)
	return c
}

// pack splits bytes into chunks, the last padded with zeros.
func pack(b []byte) []chunk {
	out := make([]chunk, (len(b)+31)/32)
	for i := range out {
		copy(out[i][:], b[32*i:])
	}
	return out
}

// merkleize hashes chunks pairwise up to one root, over a tree whose width is
// limit chunks rounded up to a power of two, the missing leaves zero.
func merkleize(chunks []chunk, limit int) chunk {
	width := 1
	for width < limit {
		width *= 2
	}
	layer := make([]chunk, width)
	copy(layer, chunks)
	for len(layer) > 1 {
		next := make([]chunk, len(layer)/2)
		for i := range next {
			next[i] = sha256.Sum256(append(layer[2*i][:], layer[2*i+1][:]...))
		}
		layer = next
	}
	return layer[0]
}

// mixInLength is a list's root: its contents' root hashed with its length.
func mixInLength(root chunk, n int) chunk {
	length := uint64Chunk(uint64(n))
	return sha256.Sum256(append(root[:], length[:]...))
}

// bitlistRoot packs the bits without the delimiter bit a Bitlist's encoding
// carries: the length is mixed in instead.
func bitlistRoot(bits []bool, limit int) chunk {
	packed := make([]byte, (len(bits)+7)/8)
	for i, bit := range bits {
		if bit {
			packed[i/8] |= 1 << (i % 8)
		}
	}
	return mixInLength(merkleize(pack(packed), (limit+255)/256), len(bits))
}

func bytesRoot(b []byte, size int, field string) (chunk, error) {
	if len(b) != size {
		return chunk{}, fmt.Errorf("%s: want %d bytes, got %d", field, size, len(b))
	}
	return merkleize(pack(b), (size+31)/32), nil
}

func (c *Checkpoint) root() (chunk, error) {
	r, err := bytesRoot(c.Root, rootSize, "root")
	if err != nil {
		return chunk{}, err
	}
	return merkleize([]chunk{uint64Chunk(c.Epoch), r}, 2), nil
}

func (d *AttestationData) root() (chunk, error) {
	block, err := bytesRoot(d.BeaconBlockRoot, rootSize, "beacon_block_root")
	if err != nil {
		return chunk{}, err
	}
	source, err := d.Source.root()
	if err != nil {
		return chunk{}, fmt.Errorf("source: %w", err)
	}
	target, err := d.Target.root()
	if err != nil {
		return chunk{}, fmt.Errorf("target: %w", err)
	}
	return merkleize([]chunk{uint64Chunk(d.Slot), uint64Chunk(d.Index), block, source, target}, 5), nil
}

func (a *Attestation) root() (chunk, error) {
	if len(a.AggregationBits) > maxCommitteeBits {
		return chunk{}, fmt.Errorf("aggregation_bits: at most %d bits, got %d", maxCommitteeBits, len(a.AggregationBits))
	}
	data, err := a.Data.root()
	if err != nil {
		return chunk{}, err
	}
	sig, err := bytesRoot(a.Signature, signatureSize, "signature")
	if err != nil {
		return chunk{}, err
	}
	return merkleize([]chunk{bitlistRoot(a.AggregationBits, maxCommitteeBits), data, sig}, 3), nil
}

func (c *Checkpoint) HashTreeRoot() ([]byte, error) {
	r, err := c.root()
	return r[:], err
}

func (a *Attestation) HashTreeRoot() ([]byte, error) {
	r, err := a.root()
	return r[:], err
}
