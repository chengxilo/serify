// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const userSuite = `format binary
format json
format zero-copy
type User = { id: uint32, name: string, active: bool }
test User {
  formats: binary(bytes), json(semantic), zero-copy(bytes)
`

func userCase(t *testing.T, cases string) *Case {
	t.Helper()
	s := parse(t, userSuite+cases+"\n}")
	tb := s.TestOf("User")
	return tb.Cases[len(tb.Cases)-1]
}

func TestParse_ExpectBlocks(t *testing.T) {
	c := userCase(t, `
  case typical = { id: 42, name: "Ada", active: true }
    expect binary {
      u32le 42       // id
      u32le 3        // name length
      utf8 "Ada"     // name
      01             // active
    }
    expect json { utf8 '{"active":true,"id":42,"name":"Ada}"}' }
    expect zero-copy { 2a000000 03000000 416461 01 }`)
	require.Len(t, c.Expects, 3)

	bin := c.ExpectFor("binary")
	assert.Equal(t, "2a00000003000000416461"+"01", hex.EncodeToString(bin.Bytes))
	labels := make([]string, len(bin.Spans))
	for i, sp := range bin.Spans {
		labels[i] = sp.Label
	}
	assert.Equal(t, []string{"id", "name length", "name", "active"}, labels)
	sp, ok := bin.SpanAt(9)
	require.True(t, ok)
	assert.Equal(t, "name", sp.Label)
	_, ok = bin.SpanAt(12)
	assert.False(t, ok)

	assert.Equal(t, `{"active":true,"id":42,"name":"Ada}"}`, string(c.ExpectFor("json").Bytes))
	assert.Len(t, c.ExpectFor("zero-copy").Spans, 1, "one line is one span")
}

func TestParse_ExpectPrimitives(t *testing.T) {
	tests := map[string]string{
		`u8 255`:                     "ff",
		`i8 -1`:                      "ff",
		`u16be 0x0102`:               "0102",
		`i32le -2`:                   "feffffff",
		`u64be 18446744073709551615`: "ffffffffffffffff",
		`i128le -1`:                  "ffffffffffffffffffffffffffffffff",
		`f32le 1.5`:                  "0000c03f",
		`f64be -0.0`:                 "8000000000000000",
		`f64le inf`:                  "000000000000f07f",
		`f32be nan`:                  "7fc00000",
		`utf8 'it''s'`:               hex.EncodeToString([]byte("it's")),
		`utf8 "a\u{263A}"`:           hex.EncodeToString([]byte("a☺")),
		`DEAD beef`:                  "deadbeef",
	}
	for body, want := range tests {
		c := userCase(t, "case c = { id: 1, name: \"\", active: true }\n expect binary { "+body+" }")
		assert.Equal(t, want, hex.EncodeToString(c.Expects[0].Bytes), body)
	}
}

func TestParse_With(t *testing.T) {
	s := parse(t, userSuite+`
  case base = { id: 1, name: "a", active: true }
  case renamed = base with { name: "b" }
  case twice = renamed with { id: 2, active: false }
}`)
	cs := s.TestOf("User").Cases
	field := func(c *Case, name string) *Value {
		for _, e := range c.Value.Entries {
			if e.Key.Text == name {
				return e.Val
			}
		}
		return nil
	}
	assert.Equal(t, "a", field(cs[0], "name").Str, "the base is left as it was")
	assert.Equal(t, "b", field(cs[1], "name").Str)
	assert.Equal(t, "b", field(cs[2], "name").Str, "a derived case can be derived from")
	assert.Equal(t, "2", field(cs[2], "id").Text)
	assert.Equal(t, "false", field(cs[2], "active").Text)
	assert.Len(t, cs[2].Value.Entries, 3)
}

func TestParse_WithAndExpectErrors(t *testing.T) {
	const base = "case base = { id: 1, name: \"a\", active: true }\n"
	tests := []struct{ cases, want string }{
		{"case c = later with { id: 2 }\ncase later = { id: 1, name: \"\", active: true }", "an earlier case of the same test"},
		{base + `case c = base with { nmae: "b" }`, "case base sets no field nmae"},
		{base + `case c = base with { id: 2, id: 3 }`, "field id is replaced twice"},
		{base + `case c = base with { }`, "`with` takes the fields to replace"},
		{base + `case c = base with [1]`, "`with` takes the fields to replace"},
		{`case base = [1]` + "\n" + `case c = base with { id: 2 }`, "case base is not a record"},
		{base + "  expect binary { 2a }\n  expect binary { 2a }", "already expects bytes in format binary"},
		{base + "  expect protobuf { 2a }", "format protobuf, which test User is not tested in"},
		{base + "  expect binary { }", "expect binary is empty"},
		{base + "  expect binary { 2a0 }", `"2a0" is neither hex`},
		{base + "  expect binary { u32 1 }", "u32 needs a byte order"},
		{base + "  expect binary { u8le 1 }", "u8le has no byte order"},
		{base + "  expect binary { u8 256 }", "256 does not fit in 8 bits"},
		{base + "  expect binary { i8 128 }", "128 does not fit in 8 bits"},
		{base + "  expect binary { u16le 1.5 }", `"1.5" is not an integer`},
		{base + "  expect binary { f32le 1e39 }", "does not fit in a float32"},
		{base + "  expect binary { f64le 0x1p3 }", `"0x1p3" is not a float`},
		{base + "  expect binary { u32le }", "u32le needs a value"},
		{base + "  expect binary { \"Ada\" }", "a string here must follow utf8"},
		{base + "  expect binary { utf8 'Ada }", "unterminated string"},
	}
	for _, tc := range tests {
		_, err := Parse("t.serify", []byte(userSuite+tc.cases+"\n}"))
		if assert.Error(t, err, tc.cases) {
			assert.Contains(t, err.Error(), tc.want, tc.cases)
		}
	}
	_, err := Parse("t.serify", []byte(userSuite+base+"  expect binary { 2a"))
	assert.ErrorContains(t, err, "unterminated expect block")
}

// A field, an arm or a case may still be called expect, reject or with: only
// `expect <format> {` and `reject <format> {` open a block.
func TestParse_BlockKeywordsAreNames(t *testing.T) {
	s := parse(t, `format binary
type Verdict = accept | reject
type T = { expect: bool, with: bool, reject: Verdict }
test T {
  formats: binary(bytes)
  case c = { expect: true, with: false, reject: reject }
  case reject = { expect: true, with: false, reject: accept }
}`)
	cs := s.TestOf("T").Cases
	assert.Len(t, cs[0].Value.Entries, 3)
	assert.Equal(t, "reject", cs[1].Name)
	assert.Empty(t, cs[1].Rejects)
}

func TestParse_RejectBlocks(t *testing.T) {
	c := userCase(t, `
  /// the name's length promises three bytes and two follow
  case truncated
    reject binary {
      u32le 42     // id
      u32le 3      // name length
      utf8 "Ad"    // two of the three
    }
    reject json { utf8 '{"id":42' }`)
	assert.Nil(t, c.Value)
	assert.Empty(t, c.Expects)
	assert.Equal(t, "the name's length promises three bytes and two follow", c.Doc)
	require.Len(t, c.Rejects, 2)
	bin := c.RejectFor("binary")
	assert.Equal(t, "2a000000"+"03000000"+"4164", hex.EncodeToString(bin.Bytes))
	sp, ok := bin.SpanAt(8)
	require.True(t, ok)
	assert.Equal(t, "two of the three", sp.Label)
	assert.Equal(t, `{"id":42`, string(c.RejectFor("json").Bytes))
	assert.Nil(t, c.RejectFor("zero-copy"))
}

func TestParse_RejectErrors(t *testing.T) {
	const base = "case base = { id: 1, name: \"a\", active: true }\n"
	tests := []struct{ cases, want string }{
		{"case c\n", "expected `=` and the value of case c, or `reject <format> { … }`"},
		{"case c reject binary { 2a }\n  reject binary { 2b }", "case c already rejects bytes in format binary"},
		{"case c reject protobuf { 2a }", "case c rejects bytes in format protobuf, which test User is not tested in"},
		{"case c reject binary { }", "reject binary is empty: write the bytes every decoder must reject"},
		{"case c reject binary { 2a }\n  expect binary { 2a }", "case c has no value, so it encodes to no bytes"},
		{base + "  expect binary { 2a }\n  reject binary { 2a }", "case base has a value, so it rejects no bytes"},
		{"case c reject binary { 2a }\ncase d = c with { id: 2 }", "case c has no value to derive from"},
	}
	for _, tc := range tests {
		_, err := Parse("t.serify", []byte(userSuite+tc.cases+"\n}"))
		if assert.Error(t, err, tc.cases) {
			assert.Contains(t, err.Error(), tc.want, tc.cases)
		}
	}
	_, err := Parse("t.serify", []byte(userSuite+"case c reject binary { 2a"))
	assert.ErrorContains(t, err, "unterminated reject block")
}

// A case that rejects bytes has a test only in the formats it has bytes for, so
// a known failure can name it in no other.
func TestParse_KnownFailureOfARejectCase(t *testing.T) {
	src := userSuite + "case truncated reject binary { 2a }\n}\nknown_failures go {\n  User.%s.truncated: \"lenient\"\n}"
	_, err := Parse("t.serify", []byte(fmt.Sprintf(src, "binary")))
	require.NoError(t, err)
	_, err = Parse("t.serify", []byte(fmt.Sprintf(src, "json")))
	assert.ErrorContains(t, err, "case truncated rejects no bytes in format json, so User.json.truncated is no test")
}
