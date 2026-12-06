// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package cmp provides hex-level and field-level diff utilities.
// All diffs are plain text (no ANSI escape codes); colorization is the
// caller's responsibility at render time.
package cmp

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/google/go-cmp/cmp"
)

// HexDiff compares two hex strings byte-by-byte and returns an
// offset-anchored diff with a context window, or "" if equal.
func HexDiff(expected, got string) string {
	expBytes, err := hex.DecodeString(expected)
	if err != nil {
		return fmt.Sprintf("Error decoding expected hex: %v", err)
	}
	gotBytes, err := hex.DecodeString(got)
	if err != nil {
		return fmt.Sprintf("Error decoding got hex: %v", err)
	}
	if bytes.Equal(expBytes, gotBytes) {
		return ""
	}
	return hexOffsetDiff(expBytes, gotBytes)
}

// DataDiff compares two decoded data maps field by field, in fieldOrder, and
// reports any field of got that expected lacks. It returns a description of the
// differences, or "" if there are none.
//
// Fields named in floatFields hold a float32/float64 value in its IEEE-754
// little-endian wire hex. For those, two values that both decode to NaN compare
// equal — the bit pattern is not significant under a semantic comparison. Pass
// nil to compare every field verbatim.
func DataDiff(expected, got map[string]any, fieldOrder []string, floatFields map[string]bool) string {
	var diffs []string
	for _, k := range fieldOrder {
		ev := expected[k]
		gv := got[k]
		if floatFields[k] && bothNaNHex(ev, gv) {
			continue
		}
		if diff := valueDiff(ev, gv); diff != "" {
			diffs = append(diffs, fmt.Sprintf("  field %q:\n%s", k, diff))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(got)) {
		if _, ok := expected[k]; !ok {
			diffs = append(diffs, fmt.Sprintf("  field %q: unexpected (not in expected)", k))
		}
	}
	return strings.Join(diffs, "\n")
}

// ValueDiff diffs a whole value, for a type under test that is not a record.
func ValueDiff(expected, got any) string {
	if diff := valueDiff(expected, got); diff != "" {
		return "  value:\n" + diff
	}
	return ""
}

// valueDiff is cmp.Diff with a fast path for equal values, by far the common
// case: cmp.Diff walks an equal value as slowly as an unequal one, and on a
// large decoded value that walk is most of a run's time.
func valueDiff(expected, got any) string {
	if reflect.DeepEqual(expected, got) {
		return ""
	}
	return cmp.Diff(expected, got)
}

// bothNaNHex reports whether a and b are both float32/float64 wire hex strings
// (4 or 8 bytes, little-endian) that decode to NaN.
func bothNaNHex(a, b any) bool {
	return isNaNHex(a) && isNaNHex(b)
}

func isNaNHex(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	raw, err := hex.DecodeString(s)
	if err != nil {
		return false
	}
	switch len(raw) {
	case 4:
		return math.IsNaN(float64(math.Float32frombits(binary.LittleEndian.Uint32(raw))))
	case 8:
		return math.IsNaN(math.Float64frombits(binary.LittleEndian.Uint64(raw)))
	default:
		return false
	}
}

const (
	// contextWindow is the number of bytes on each side of the first
	// divergence to include in the diff output.
	contextWindow = 16
	// hexRowSize is the number of bytes displayed per hex-dump row.
	hexRowSize = 16
	// hexColPad is the width of one byte in the hex column: two digits and a
	// space.
	hexColPad = 3
)

// hexOffsetDiff describes how two unequal buffers differ: their lengths, the
// offset of the first divergent byte, and a hex + ASCII context window around
// it in both, with the divergent byte marked.
func hexOffsetDiff(a, b []byte) string {
	var sb strings.Builder

	fmt.Fprintf(&sb, "length: expected %d, got %d\n", len(a), len(b))

	// A shorter buffer that is a prefix of the longer diverges where it ends.
	firstDiv := min(len(a), len(b))
	for i := range firstDiv {
		if a[i] != b[i] {
			firstDiv = i
			break
		}
	}

	fmt.Fprintf(&sb, "first divergence at offset %d (0x%x)\n", firstDiv, firstDiv)

	start, end := contextBounds(firstDiv, len(a), len(b))

	sb.WriteString("\n--- expected\n")
	sb.WriteString(hexRows(a, start, end, firstDiv))
	sb.WriteString("+++ got\n")
	sb.WriteString(hexRows(b, start, end, firstDiv))

	return sb.String()
}

// contextBounds returns the [start, end) byte range for the context window
// around the divergent byte at div.
func contextBounds(div, lenA, lenB int) (int, int) {
	start := max(div-contextWindow, 0)
	end := min(div+1+contextWindow, max(lenA, lenB))
	return start, end
}

// hexRows formats the bytes in [start, end) as hex + ASCII rows.
// The divergent byte at div gets a visual marker.
func hexRows(data []byte, start, end, div int) string {
	var sb strings.Builder
	for rowStart := start; rowStart < end; rowStart += hexRowSize {
		// rowWidth is the row's width in the context window, before clamping to
		// this buffer. The blank row below is padded to it — clamping first would
		// make it negative whenever this buffer ends before the row starts, which
		// is exactly the case for the shorter of two buffers.
		rowWidth := min(rowStart+hexRowSize, end) - rowStart
		if rowStart >= len(data) {
			fmt.Fprintf(&sb, "%08x  %s\n", rowStart, strings.Repeat("   ", rowWidth))
			break
		}
		rowEnd := min(rowStart+rowWidth, len(data))

		fmt.Fprintf(&sb, "%08x  ", rowStart)

		hexParts := make([]string, 0, rowEnd-rowStart)
		for i := rowStart; i < rowEnd; i++ {
			h := fmt.Sprintf("%02x", data[i])
			if i == div {
				h = "[" + h + "]"
			}
			hexParts = append(hexParts, h)
		}
		hexLine := strings.Join(hexParts, " ")
		sb.WriteString(hexLine)

		if rowEnd-rowStart < hexRowSize {
			pad := (hexRowSize - (rowEnd - rowStart)) * hexColPad
			sb.WriteString(strings.Repeat(" ", pad))
		}

		sb.WriteString("  |")
		for i := rowStart; i < rowEnd; i++ {
			b := data[i]
			if b >= 32 && b < 127 {
				sb.WriteByte(b)
			} else {
				sb.WriteByte('.')
			}
		}
		sb.WriteString("|\n")
	}
	return sb.String()
}

// ColorizeDiff applies terminal color to - / + prefixed lines in a plain-text
// diff string, at render time, so no ANSI codes are baked into the data layer.
func ColorizeDiff(plain, minusColor, plusColor string) string {
	var sb strings.Builder
	for line := range strings.SplitSeq(plain, "\n") {
		switch {
		case strings.HasPrefix(line, "- "):
			sb.WriteString(minusColor)
			sb.WriteString(line)
			sb.WriteString("\033[0m")
		case strings.HasPrefix(line, "+ "):
			sb.WriteString(plusColor)
			sb.WriteString(line)
			sb.WriteString("\033[0m")
		default:
			sb.WriteString(line)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
