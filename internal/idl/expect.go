// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"encoding/binary"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// CaseBytes is one `expect format { … }` or `reject format { … }` block after
// a case, written by hand (docs/spec/expected-bytes.md): the bytes the case
// must encode to in that format, or bytes every decoder of it must reject.
type CaseBytes struct {
	Pos    Pos
	Format string
	Bytes  []byte
	// Spans holds what each line of the block wrote, in order.
	Spans []Span
}

// Span is the bytes one line of a block wrote, labelled with that line's
// comment, so a mismatch can be reported in the author's own terms.
type Span struct {
	Off, Len int
	Pos      Pos
	Label    string
}

// SpanAt returns the span holding byte off, or false when off is past the end.
func (e *CaseBytes) SpanAt(off int) (Span, bool) {
	for _, s := range e.Spans {
		if off >= s.Off && off < s.Off+s.Len {
			return s, true
		}
	}
	return Span{}, false
}

var (
	intPrim   = regexp.MustCompile(`^([ui])(8|16|32|64|128)(le|be)?$`)
	floatPrim = regexp.MustCompile(`^f(32|64)(le|be)$`)
	decimal   = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// bytesBody is the reader of one block's body, a notation of its own: bare
// hex, and primitives such as `u32le 42` or `utf8 "Ada"`.
type bytesBody struct {
	l   *lexer
	out *CaseBytes
}

// emptyBlock says what a block of each kind holds, for the error on an empty
// one.
var emptyBlock = map[string]string{
	"expect": "the bytes the case encodes to",
	"reject": "the bytes every decoder must reject",
}

func parseBytes(kw string, pos Pos, format string, body token) (*CaseBytes, error) {
	b := &bytesBody{
		l:   &lexer{file: body.pos.File, src: []byte(body.text), line: body.pos.Line, col: body.pos.Col},
		out: &CaseBytes{Pos: pos, Format: format},
	}
	for {
		w, wpos, ok, err := b.item()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if err := b.write(w, wpos); err != nil {
			return nil, err
		}
	}
	if len(b.out.Bytes) == 0 {
		return nil, errorf(pos, "%s %s is empty: write %s", kw, format, emptyBlock[kw])
	}
	return b.out, nil
}

// item reads the next word, skipping whitespace and taking a comment as the
// label of the line it ends. ok is false at the end of the body.
func (b *bytesBody) item() (word string, pos Pos, ok bool, err error) {
	l := b.l
	for l.off < len(l.src) {
		c := l.src[l.off]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			l.advance()
		case c == '/' && l.peekByte(1) == '/':
			line := l.line
			start := l.off
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.advance()
			}
			if n := len(b.out.Spans); n > 0 && b.out.Spans[n-1].Pos.Line == line {
				b.out.Spans[n-1].Label = strings.TrimSpace(string(l.src[start+2 : l.off]))
			}
		case c == '"' || c == '\'':
			return "", l.pos(), false, errorf(l.pos(), "a string here must follow utf8: utf8 \"…\" or utf8 '…'")
		default:
			pos := l.pos()
			return b.word(), pos, true, nil
		}
	}
	return "", Pos{}, false, nil
}

func (b *bytesBody) word() string {
	l := b.l
	start := l.off
	for l.off < len(l.src) {
		c := l.src[l.off]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '"' || c == '\'' || c == '/' && l.peekByte(1) == '/' {
			break
		}
		l.advance()
	}
	return string(l.src[start:l.off])
}

// operand reads the value after a primitive's name.
func (b *bytesBody) operand(prim string, pos Pos) (string, Pos, error) {
	w, wpos, ok, err := b.item()
	if err != nil {
		return "", wpos, err
	}
	if !ok {
		return "", pos, errorf(pos, "%s needs a value after it", prim)
	}
	return w, wpos, nil
}

func (b *bytesBody) write(w string, pos Pos) error {
	switch {
	case w == "utf8":
		s, err := b.text(pos)
		if err != nil {
			return err
		}
		b.emit(pos, []byte(s))
	case intPrim.MatchString(w):
		m := intPrim.FindStringSubmatch(w)
		bits, _ := strconv.Atoi(m[2])
		if (bits == 8) != (m[3] == "") {
			if bits == 8 {
				return errorf(pos, "%s has no byte order: write %s%s", w, m[1], m[2])
			}
			return errorf(pos, "%s needs a byte order: %sle or %sbe", w, w, w)
		}
		v, vpos, err := b.operand(w, pos)
		if err != nil {
			return err
		}
		out, err := encodeInt(v, vpos, m[1] == "i", bits, m[3] == "le")
		if err != nil {
			return err
		}
		b.emit(pos, out)
	case floatPrim.MatchString(w):
		m := floatPrim.FindStringSubmatch(w)
		v, vpos, err := b.operand(w, pos)
		if err != nil {
			return err
		}
		out, err := encodeFloat(v, vpos, m[1] == "32", m[2] == "le")
		if err != nil {
			return err
		}
		b.emit(pos, out)
	default:
		out, err := decodeHex(w, pos)
		if err != nil {
			return err
		}
		b.emit(pos, out)
	}
	return nil
}

// text reads utf8's operand: `"…"` with the escapes of any .serify string, or
// `'…'` taken literally, `”` standing for one quote, so JSON needs no escapes.
func (b *bytesBody) text(pos Pos) (string, error) {
	l := b.l
	for l.off < len(l.src) && (l.src[l.off] == ' ' || l.src[l.off] == '\t') {
		l.advance()
	}
	start := l.pos()
	switch l.peekByte(0) {
	case '"':
		return l.str(start)
	case '\'':
		l.advance()
		var s strings.Builder
		for {
			if l.off >= len(l.src) || l.src[l.off] == '\n' {
				return "", errorf(start, "unterminated string: it must close with ' on the same line")
			}
			c := l.src[l.off]
			l.advance()
			if c == '\'' {
				if l.peekByte(0) != '\'' {
					return s.String(), nil
				}
				l.advance()
			}
			s.WriteByte(c)
		}
	}
	return "", errorf(pos, "utf8 takes a string on the same line: utf8 \"…\" or utf8 '…'")
}

func (b *bytesBody) emit(pos Pos, bytes []byte) {
	sp := &b.out.Spans
	if n := len(*sp); n > 0 && (*sp)[n-1].Pos.Line == pos.Line {
		(*sp)[n-1].Len += len(bytes)
	} else {
		*sp = append(*sp, Span{Off: len(b.out.Bytes), Len: len(bytes), Pos: pos})
	}
	b.out.Bytes = append(b.out.Bytes, bytes...)
}

func decodeHex(w string, pos Pos) ([]byte, error) {
	if len(w)%2 != 0 || strings.IndexFunc(w, func(r rune) bool { return r > 0x7f || !isHexDigit(byte(r)) }) >= 0 {
		return nil, errorf(pos, "%q is neither hex, an even number of hex digits, nor a primitive (u8, i16le, u32be, f64le, utf8, …)", w)
	}
	out := make([]byte, len(w)/2)
	for i := range out {
		out[i] = byte(hexVal(w[2*i])<<4 | hexVal(w[2*i+1]))
	}
	return out, nil
}

func encodeInt(v string, pos Pos, signed bool, bits int, little bool) ([]byte, error) {
	n, ok := parseInt(v)
	if !ok {
		return nil, errorf(pos, "%q is not an integer: write decimal or 0x hex", v)
	}
	lo, hi := new(big.Int), new(big.Int).Lsh(big.NewInt(1), uint(bits))
	if signed {
		hi.Rsh(hi, 1)
		lo.Neg(hi)
	}
	hi.Sub(hi, big.NewInt(1))
	if n.Cmp(lo) < 0 || n.Cmp(hi) > 0 {
		return nil, errorf(pos, "%s does not fit in %d bits (%s..%s)", v, bits, lo, hi)
	}
	if n.Sign() < 0 {
		n.Add(n, new(big.Int).Lsh(big.NewInt(1), uint(bits)))
	}
	out := n.FillBytes(make([]byte, bits/8))
	if little {
		reverse(out)
	}
	return out, nil
}

func parseInt(v string) (*big.Int, bool) {
	neg := strings.HasPrefix(v, "-")
	digits, base := strings.TrimPrefix(v, "-"), 10
	if h, ok := strings.CutPrefix(digits, "0x"); ok {
		digits, base = h, 16
	}
	if digits == "" || strings.ContainsAny(digits, "+-_") {
		return nil, false
	}
	n, ok := new(big.Int).SetString(digits, base)
	if ok && neg {
		n.Neg(n)
	}
	return n, ok
}

func encodeFloat(v string, pos Pos, single, little bool) ([]byte, error) {
	var f float64
	switch v {
	case "nan":
		f = math.NaN()
	case "inf":
		f = math.Inf(1)
	case "-inf":
		f = math.Inf(-1)
	default:
		if !decimal.MatchString(v) {
			return nil, errorf(pos, "%q is not a float: write a decimal, nan, inf or -inf, or a NaN payload as hex", v)
		}
		bits := 64
		if single {
			bits = 32
		}
		var err error
		if f, err = strconv.ParseFloat(v, bits); err != nil {
			return nil, errorf(pos, "%s does not fit in a float%d", v, bits)
		}
	}
	var order binary.AppendByteOrder = binary.BigEndian
	if little {
		order = binary.LittleEndian
	}
	if single {
		return order.AppendUint32(nil, math.Float32bits(float32(f))), nil
	}
	return order.AppendUint64(nil, math.Float64bits(f)), nil
}

func reverse(b []byte) {
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
}
