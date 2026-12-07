// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package cmp

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHexDiff_Equal(t *testing.T) {
	a := hex.EncodeToString([]byte("hello"))
	b := hex.EncodeToString([]byte("hello"))
	diff := HexDiff(a, b)
	assert.Empty(t, diff, "equal buffers should produce empty diff, got:\n%s", diff)
}

func TestHexDiff_OffsetAndContext(t *testing.T) {
	a := make([]byte, 100)
	b := make([]byte, 100)
	// Diverge at byte 42.
	b[42] = 0xFF

	diff := HexDiff(hex.EncodeToString(a), hex.EncodeToString(b))
	require.NotEmpty(t, diff, "expected non-empty diff for divergent buffers")
	assert.Contains(t, diff, "length: expected 100, got 100", "diff should report lengths:\n%s", diff)
	assert.Contains(t, diff, "first divergence at offset 42 (0x2a)", "diff should report first divergence offset:\n%s", diff)
	assert.Contains(t, diff, "[00]", "diff should mark expected's byte at offset 42 with [00]:\n%s", diff)
	assert.Contains(t, diff, "[ff]", "diff should mark got's byte at offset 42 with [ff]:\n%s", diff)
}

func TestHexDiff_LengthMismatch(t *testing.T) {
	a := hex.EncodeToString([]byte("abc"))
	b := hex.EncodeToString([]byte("abcdef"))
	diff := HexDiff(a, b)
	assert.Contains(t, diff, "length: expected 3, got 6", "diff should report length mismatch:\n%s", diff)
}

func TestHexDiff_InvalidHex(t *testing.T) {
	diff := HexDiff("not hex", "deadbeef")
	assert.Contains(t, diff, "Error decoding expected hex", "diff should report decode error:\n%s", diff)
}

func TestHexDiff_NoANSI(t *testing.T) {
	// All diffs must be plain text — no ANSI escapes.
	a := make([]byte, 32)
	b := make([]byte, 32)
	b[10] = 0xAB

	diff := HexDiff(hex.EncodeToString(a), hex.EncodeToString(b))
	assert.NotContains(t, diff, "\x1b[", "diff must contain no ANSI escapes:\n%s", diff)
}

func TestHexDiff_ContextWindow(t *testing.T) {
	// Verify the context window shows ~16 bytes around the divergence.
	a := make([]byte, 128)
	b := make([]byte, 128)
	b[64] = 0xCC // diverge at byte 64

	diff := HexDiff(hex.EncodeToString(a), hex.EncodeToString(b))

	// Should include bytes around offset 64 (context window of 16).
	// Byte 64-16 = 48 should be visible, byte 64+16 = 80 should be too.
	assert.Contains(t, diff, "00000030", "context window should include bytes near divergence:\n%s", diff)  // offset 48
	assert.Contains(t, diff, "00000050", "context window should include bytes after divergence:\n%s", diff) // offset 80
}

func TestHexDiff_BeginningOfBuffer(t *testing.T) {
	// Divergence at offset 0 — context should handle bounds correctly.
	a := []byte{0x00, 0x01, 0x02}
	b := []byte{0xFF, 0x01, 0x02}

	diff := HexDiff(hex.EncodeToString(a), hex.EncodeToString(b))
	assert.Contains(t, diff, "first divergence at offset 0 (0x0)", "should detect divergence at offset 0:\n%s", diff)
}

func TestColorizeDiff(t *testing.T) {
	plain := "- removed\n+ added\n  unchanged"
	colored := ColorizeDiff(plain, "\033[31m", "\033[32m")

	assert.Contains(t, colored, "\033[31m- removed\033[0m", "minus lines should be colored:\n%s", colored)
	assert.Contains(t, colored, "\033[32m+ added\033[0m", "plus lines should be colored:\n%s", colored)
	assert.Contains(t, colored, "  unchanged", "unchanged lines should not be colored:\n%s", colored)
}

func TestDataDiff_PlainText(t *testing.T) {
	a := map[string]any{"x": 1, "y": "hello"}
	b := map[string]any{"x": 2, "y": "hello"}
	diff := DataDiff(a, b, []string{"x", "y"})
	require.NotEmpty(t, diff, "expected non-empty diff")
	assert.NotContains(t, diff, "\x1b[", "DataDiff must contain no ANSI escapes:\n%s", diff)
}
