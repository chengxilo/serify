// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package sszimport

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Snappy's block format (github.com/google/snappy, format_description.txt):
// the decoded length as a varint, then elements, each a literal or a copy of
// earlier output, told apart by a tag byte's low two bits.
const (
	tagLiteral = 0
	tagCopy1   = 1
	tagCopy2   = 2
	tagCopy4   = 3
)

// unsnappy decodes a Snappy block, the compression consensus-spec-tests applies
// to every serialized.ssz_snappy.
func unsnappy(src []byte) ([]byte, error) {
	n, read := binary.Uvarint(src)
	if read <= 0 {
		return nil, errors.New("snappy: bad decoded length")
	}
	if n > 1<<32 {
		return nil, fmt.Errorf("snappy: decoded length %d is beyond the format's 2^32-1", n)
	}
	dst := make([]byte, 0, n)
	s := src[read:]
	for len(s) > 0 {
		tag := s[0]
		var length, offset int
		switch tag & 3 {
		case tagLiteral:
			length = int(tag>>2) + 1
			s = s[1:]
			if length > 60 {
				extra := length - 60
				if len(s) < extra {
					return nil, errors.New("snappy: truncated literal length")
				}
				length = 0
				for i := range extra {
					length |= int(s[i]) << (8 * i)
				}
				length++
				s = s[extra:]
			}
			if len(s) < length {
				return nil, errors.New("snappy: truncated literal")
			}
			dst = append(dst, s[:length]...)
			s = s[length:]
			continue
		case tagCopy1:
			if len(s) < 2 {
				return nil, errors.New("snappy: truncated copy")
			}
			length = int(tag>>2&7) + 4
			offset = int(tag>>5)<<8 | int(s[1])
			s = s[2:]
		case tagCopy2:
			if len(s) < 3 {
				return nil, errors.New("snappy: truncated copy")
			}
			length = int(tag>>2) + 1
			offset = int(binary.LittleEndian.Uint16(s[1:3]))
			s = s[3:]
		case tagCopy4:
			if len(s) < 5 {
				return nil, errors.New("snappy: truncated copy")
			}
			length = int(tag>>2) + 1
			offset = int(binary.LittleEndian.Uint32(s[1:5]))
			s = s[5:]
		}
		if offset == 0 || offset > len(dst) {
			return nil, fmt.Errorf("snappy: copy offset %d outside the %d bytes decoded so far", offset, len(dst))
		}
		// A copy may overlap its own output (offset < length), which repeats
		// the last offset bytes, so it goes one byte at a time.
		start := len(dst) - offset
		for i := range length {
			dst = append(dst, dst[start+i])
		}
	}
	if uint64(len(dst)) != n {
		return nil, fmt.Errorf("snappy: decoded %d bytes, the header says %d", len(dst), n)
	}
	return dst, nil
}
