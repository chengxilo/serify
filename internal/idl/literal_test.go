// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Any string a decoder hands back, control characters included, reads back as
// itself.
func TestQuote_ReadsBack(t *testing.T) {
	for _, s := range []string{"", `say "hi" \ bye`, "tab\there\nnl\rcr", "\x00\x01\x1f\x7f", "\u0085 ", "�", "日本🎉"} {
		v, err := ParseValue("t", Quote(s))
		require.NoError(t, err, "%q quoted as %s", s, Quote(s))
		assert.Equal(t, s, v.Str, "quoted as %s", Quote(s))
	}
}

func TestQuote_EscapesWhatCannotBeSeen(t *testing.T) {
	assert.Equal(t, `"a b\u{a0}\u{200b}é"`, Quote("a b\u00a0\u200bé"))
}

func TestFloatLiteral(t *testing.T) {
	assert.Equal(t, "nan", FloatLiteral(math.NaN()))
	assert.Equal(t, "-inf", FloatLiteral(math.Inf(-1)))
	assert.Equal(t, "-0.0", FloatLiteral(math.Copysign(0, -1)))
	f := float64(float32(0.1))
	back, err := strconv.ParseFloat(FloatLiteral(f), 64)
	require.NoError(t, err)
	assert.Equal(t, f, back)
}

func TestParseValue_OneValue(t *testing.T) {
	v, err := ParseValue("t", "{ x: [1, 2], y: some(null) }")
	require.NoError(t, err)
	assert.Equal(t, VMap, v.Kind)
	_, err = ParseValue("t", "1 2")
	assert.ErrorContains(t, err, "expected the end of the value")
}
