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

// Stake mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
// container. An `int` reaches the model as a *big.Int and `bits` as a []bool;
// the layout is at the top of cases/stake.serify.
type Stake struct {
	Validator uint64   `serify:"validator"`
	Balance   *big.Int `serify:"balance"`
	Delta     *big.Int `serify:"delta"`
	Committee []bool   `serify:"committee"`
	Flags     []bool   `serify:"flags"`
}

const (
	uint256Bytes = 32
	flagCount    = 8
)

// twoTo256 is 2^256, the modulus of a 256-bit two's complement.
var twoTo256 = new(big.Int).Lsh(big.NewInt(1), 8*uint256Bytes)

func (s *Stake) MarshalBinary() ([]byte, error) {
	buf := binary.LittleEndian.AppendUint64(nil, s.Validator)
	buf, err := appendInt256(buf, s.Balance, false)
	if err != nil {
		return nil, fmt.Errorf("balance: %w", err)
	}
	buf, err = appendInt256(buf, s.Delta, true)
	if err != nil {
		return nil, fmt.Errorf("delta: %w", err)
	}
	committee := packBits(s.Committee, true)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(committee)))
	buf = append(buf, committee...)
	if len(s.Flags) != flagCount {
		return nil, fmt.Errorf("flags: want %d bits, got %d", flagCount, len(s.Flags))
	}
	return append(buf, packBits(s.Flags, false)...), nil
}

func (s *Stake) UnmarshalBinary(b []byte) error {
	if len(b) < 8+2*uint256Bytes+4 {
		return errTruncated
	}
	s.Validator = binary.LittleEndian.Uint64(b)
	b = b[8:]
	s.Balance = readInt256(b[:uint256Bytes], false)
	s.Delta = readInt256(b[uint256Bytes:2*uint256Bytes], true)
	b = b[2*uint256Bytes:]
	n := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	if len(b) != n+1 {
		return fmt.Errorf("want a %d-byte committee and one flags byte, got %d bytes", n, len(b))
	}
	committee, err := unpackBitlist(b[:n])
	if err != nil {
		return fmt.Errorf("committee: %w", err)
	}
	s.Committee = committee
	s.Flags = unpackBits(b[n:], flagCount)
	return nil
}

// appendInt256 writes n as 32 little-endian bytes, as two's complement when
// signed.
func appendInt256(buf []byte, n *big.Int, signed bool) ([]byte, error) {
	v := new(big.Int).Set(n)
	switch {
	case !signed && (v.Sign() < 0 || v.BitLen() > 8*uint256Bytes):
		return nil, fmt.Errorf("%s is not a uint256", n)
	case signed && v.Cmp(new(big.Int).Rsh(twoTo256, 1)) >= 0,
		signed && v.Cmp(new(big.Int).Neg(new(big.Int).Rsh(twoTo256, 1))) < 0:
		return nil, fmt.Errorf("%s is not a 256-bit signed integer", n)
	case v.Sign() < 0:
		v.Add(v, twoTo256)
	}
	be := v.FillBytes(make([]byte, uint256Bytes))
	slices.Reverse(be)
	return append(buf, be...), nil
}

func readInt256(le []byte, signed bool) *big.Int {
	be := slices.Clone(le)
	slices.Reverse(be)
	v := new(big.Int).SetBytes(be)
	if signed && be[0]&0x80 != 0 {
		v.Sub(v, twoTo256)
	}
	return v
}

// packBits packs bits least-significant first; a Bitlist adds one more 1 bit
// after the last, which is how it carries its length.
func packBits(bits []bool, delimited bool) []byte {
	n := len(bits)
	size := (n + 7) / 8
	if delimited {
		size = n/8 + 1
	}
	out := make([]byte, size)
	for i, bit := range bits {
		if bit {
			out[i/8] |= 1 << (i % 8)
		}
	}
	if delimited {
		out[n/8] |= 1 << (n % 8)
	}
	return out
}

func unpackBits(b []byte, n int) []bool {
	out := make([]bool, n)
	for i := range out {
		out[i] = b[i/8]&(1<<(i%8)) != 0
	}
	return out
}

// unpackBitlist reads a Bitlist: its length is the position of the highest set
// bit, which must sit in the last byte.
func unpackBitlist(b []byte) ([]bool, error) {
	if len(b) == 0 || b[len(b)-1] == 0 {
		return nil, errors.New("a Bitlist must end in a byte holding its delimiter bit")
	}
	last := b[len(b)-1]
	high := 7
	for last&(1<<high) == 0 {
		high--
	}
	return unpackBits(b, 8*(len(b)-1)+high), nil
}
