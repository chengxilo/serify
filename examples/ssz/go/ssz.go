// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"slices"
)

const (
	rootSize         = 32
	signatureSize    = 96
	uint256Size      = 32
	checkpointSize   = 8 + rootSize
	attDataSize      = 8 + 8 + rootSize + 2*checkpointSize
	attFixedSize     = 4 + attDataSize + signatureSize
	maxCommitteeBits = 2048
	executionFeeSize = 8 + uint256Size + rootSize
)

type Checkpoint struct {
	Epoch uint64 `serify:"epoch"`
	Root  []byte `serify:"root"`
}

type AttestationData struct {
	Slot            uint64     `serify:"slot"`
	Index           uint64     `serify:"index"`
	BeaconBlockRoot []byte     `serify:"beacon_block_root"`
	Source          Checkpoint `serify:"source"`
	Target          Checkpoint `serify:"target"`
}

type Attestation struct {
	AggregationBits []bool          `serify:"aggregation_bits"`
	Data            AttestationData `serify:"data"`
	Signature       []byte          `serify:"signature"`
}

type ExecutionFee struct {
	BlockNumber   uint64   `serify:"block_number"`
	BaseFeePerGas *big.Int `serify:"base_fee_per_gas"`
	BlockHash     []byte   `serify:"block_hash"`
}

func (c *Checkpoint) MarshalSSZ() ([]byte, error) { return c.appendSSZ(nil) }

func (c *Checkpoint) appendSSZ(buf []byte) ([]byte, error) {
	if len(c.Root) != rootSize {
		return nil, fmt.Errorf("root: want %d bytes, got %d", rootSize, len(c.Root))
	}
	return append(binary.LittleEndian.AppendUint64(buf, c.Epoch), c.Root...), nil
}

func (c *Checkpoint) UnmarshalSSZ(b []byte) error {
	if len(b) != checkpointSize {
		return fmt.Errorf("a Checkpoint is %d bytes, got %d", checkpointSize, len(b))
	}
	c.Epoch = binary.LittleEndian.Uint64(b)
	c.Root = slices.Clone(b[8:])
	return nil
}

func (d *AttestationData) appendSSZ(buf []byte) ([]byte, error) {
	if len(d.BeaconBlockRoot) != rootSize {
		return nil, fmt.Errorf("beacon_block_root: want %d bytes, got %d", rootSize, len(d.BeaconBlockRoot))
	}
	buf = binary.LittleEndian.AppendUint64(buf, d.Slot)
	buf = binary.LittleEndian.AppendUint64(buf, d.Index)
	buf = append(buf, d.BeaconBlockRoot...)
	buf, err := d.Source.appendSSZ(buf)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	return d.Target.appendSSZ(buf)
}

func (d *AttestationData) unmarshalSSZ(b []byte) error {
	d.Slot = binary.LittleEndian.Uint64(b)
	d.Index = binary.LittleEndian.Uint64(b[8:])
	d.BeaconBlockRoot = slices.Clone(b[16 : 16+rootSize])
	b = b[16+rootSize:]
	if err := d.Source.UnmarshalSSZ(b[:checkpointSize]); err != nil {
		return err
	}
	return d.Target.UnmarshalSSZ(b[checkpointSize:])
}

func (a *Attestation) MarshalSSZ() ([]byte, error) {
	if len(a.AggregationBits) > maxCommitteeBits {
		return nil, fmt.Errorf("aggregation_bits: at most %d bits, got %d", maxCommitteeBits, len(a.AggregationBits))
	}
	if len(a.Signature) != signatureSize {
		return nil, fmt.Errorf("signature: want %d bytes, got %d", signatureSize, len(a.Signature))
	}
	buf := binary.LittleEndian.AppendUint32(nil, attFixedSize)
	buf, err := a.Data.appendSSZ(buf)
	if err != nil {
		return nil, err
	}
	buf = append(buf, a.Signature...)
	return append(buf, packBitlist(a.AggregationBits)...), nil
}

func (a *Attestation) UnmarshalSSZ(b []byte) error {
	if len(b) < attFixedSize {
		return fmt.Errorf("an Attestation's fixed part is %d bytes, got %d", attFixedSize, len(b))
	}
	if offset := binary.LittleEndian.Uint32(b); offset != attFixedSize {
		return fmt.Errorf("aggregation_bits offset is %d, not the fixed part's length %d", offset, attFixedSize)
	}
	if err := a.Data.unmarshalSSZ(b[4 : 4+attDataSize]); err != nil {
		return err
	}
	a.Signature = slices.Clone(b[4+attDataSize : attFixedSize])
	bits, err := unpackBitlist(b[attFixedSize:], maxCommitteeBits)
	if err != nil {
		return fmt.Errorf("aggregation_bits: %w", err)
	}
	a.AggregationBits = bits
	return nil
}

func (f *ExecutionFee) MarshalSSZ() ([]byte, error) {
	if f.BaseFeePerGas.Sign() < 0 || f.BaseFeePerGas.BitLen() > 8*uint256Size {
		return nil, fmt.Errorf("base_fee_per_gas %s is not a uint256", f.BaseFeePerGas)
	}
	if len(f.BlockHash) != rootSize {
		return nil, fmt.Errorf("block_hash: want %d bytes, got %d", rootSize, len(f.BlockHash))
	}
	fee := f.BaseFeePerGas.FillBytes(make([]byte, uint256Size))
	slices.Reverse(fee)
	buf := binary.LittleEndian.AppendUint64(nil, f.BlockNumber)
	return append(append(buf, fee...), f.BlockHash...), nil
}

func (f *ExecutionFee) UnmarshalSSZ(b []byte) error {
	if len(b) != executionFeeSize {
		return fmt.Errorf("an ExecutionFee is %d bytes, got %d", executionFeeSize, len(b))
	}
	f.BlockNumber = binary.LittleEndian.Uint64(b)
	fee := slices.Clone(b[8 : 8+uint256Size])
	slices.Reverse(fee)
	f.BaseFeePerGas = new(big.Int).SetBytes(fee)
	f.BlockHash = slices.Clone(b[8+uint256Size:])
	return nil
}

// packBitlist packs bits least-significant first, then one more 1 bit, which
// is how a Bitlist carries its length.
func packBitlist(bits []bool) []byte {
	out := make([]byte, len(bits)/8+1)
	for i, bit := range bits {
		if bit {
			out[i/8] |= 1 << (i % 8)
		}
	}
	out[len(bits)/8] |= 1 << (len(bits) % 8)
	return out
}

// unpackBitlist reads a Bitlist of at most limit bits: its length is the
// position of its highest set bit, which must sit in its last byte.
func unpackBitlist(b []byte, limit int) ([]bool, error) {
	if len(b) == 0 || b[len(b)-1] == 0 {
		return nil, errors.New("a Bitlist ends in a byte holding its delimiter bit")
	}
	high := 7
	for b[len(b)-1]&(1<<high) == 0 {
		high--
	}
	n := 8*(len(b)-1) + high
	if n > limit {
		return nil, fmt.Errorf("at most %d bits, got %d", limit, n)
	}
	out := make([]bool, n)
	for i := range out {
		out[i] = b[i/8]&(1<<(i%8)) != 0
	}
	return out, nil
}
