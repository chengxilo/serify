// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type tokKind int

const (
	tokEOF tokKind = iota
	tokIdent
	tokInt
	tokPunct
	tokRegex
	tokString
	tokFloat
	// tokBlock is the raw body of an `expect format { … }` block, which has a
	// notation of its own (see expect.go).
	tokBlock
)

type token struct {
	kind     tokKind
	text     string // the identifier, digits or punctuation; a pattern's body with `\/` unescaped; a string's value
	pos      Pos
	off, end int    // byte span in the source
	doc      string // the `///` lines just above the token
}

func (t token) String() string {
	switch t.kind {
	case tokEOF:
		return "end of file"
	case tokRegex:
		return "a pattern"
	case tokBlock:
		return "a block of bytes"
	}
	return fmt.Sprintf("%q", t.text)
}

func (t token) is(punct string) bool { return t.kind == tokPunct && t.text == punct }

const punctuation = "{}()<>[],:=|~-+^"

// lex splits a .serify source into tokens. Two tokens depend on what came
// before them: a pattern, `/…/` after `~`, where `//` would otherwise start a
// comment; and the body of an expect or reject block, whose bare hex such as
// `2a000000` is no token of the language.
func lex(file string, src []byte) ([]token, error) {
	l := &lexer{file: file, src: src, line: 1, col: 1}
	var toks []token
	afterTilde := false
	for {
		t, err := l.next(afterTilde)
		if err != nil {
			return nil, err
		}
		toks = append(toks, t)
		if t.kind == tokEOF {
			return toks, nil
		}
		afterTilde = t.is("~")
		if kw, ok := opensBytes(toks); ok {
			b, err := l.block(kw)
			if err != nil {
				return nil, err
			}
			toks = append(toks, b)
		}
	}
}

// opensBytes reports whether toks end in `expect <format name> {` or
// `reject <format name> {`, and which of the two.
func opensBytes(toks []token) (string, bool) {
	n := len(toks)
	if n < 3 || !toks[n-1].is("{") {
		return "", false
	}
	j := n - 2
	if toks[j].kind != tokIdent {
		return "", false
	}
	for j >= 3 && toks[j-1].is("-") && toks[j-1].end == toks[j].off && toks[j-2].kind == tokIdent && toks[j-2].end == toks[j-1].off {
		j -= 2
	}
	if j < 1 || toks[j-1].kind != tokIdent || (toks[j-1].text != "expect" && toks[j-1].text != "reject") {
		return "", false
	}
	return toks[j-1].text, true
}

// block reads the body of a kw block up to its closing `}`, which is left for
// the next token. A `}` inside a string or a comment does not close it.
func (l *lexer) block(kw string) (token, error) {
	start, off := l.pos(), l.off
	for l.off < len(l.src) {
		switch c := l.src[l.off]; {
		case c == '}':
			return token{kind: tokBlock, text: string(l.src[off:l.off]), pos: start, off: off, end: l.off}, nil
		case c == '/' && l.peekByte(1) == '/':
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.advance()
			}
		case c == '"' || c == '\'':
			l.advance()
			for l.off < len(l.src) && l.src[l.off] != c && l.src[l.off] != '\n' {
				if c == '"' && l.src[l.off] == '\\' && l.off+1 < len(l.src) {
					l.advance()
				}
				l.advance()
			}
			if l.off < len(l.src) && l.src[l.off] == c {
				l.advance()
			}
		default:
			l.advance()
		}
	}
	return token{}, errorf(start, "unterminated %s block: it must close with }", kw)
}

type lexer struct {
	file      string
	src       []byte
	off       int
	line, col int
	doc       []string
}

func (l *lexer) pos() Pos { return Pos{File: l.file, Line: l.line, Col: l.col} }

func (l *lexer) peekByte(ahead int) byte {
	if l.off+ahead < len(l.src) {
		return l.src[l.off+ahead]
	}
	return 0
}

func (l *lexer) advance() {
	c := l.src[l.off]
	l.off++
	switch {
	case c == '\n':
		l.line++
		l.col = 1
	case c&0xC0 != 0x80: // count runes, not UTF-8 continuation bytes
		l.col++
	}
}

// skip passes whitespace and, unless a pattern is due, `//` comments. A pattern
// is not allowed to begin with a slash, so an empty `//` there is an error
// rather than a comment.
func (l *lexer) skip(pattern bool) {
	for l.off < len(l.src) {
		c := l.src[l.off]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			l.advance()
		case !pattern && c == '/' && l.peekByte(1) == '/':
			start := l.off
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.advance()
			}
			line := string(l.src[start:l.off])
			if strings.HasPrefix(line, "///") && !strings.HasPrefix(line, "////") {
				l.doc = append(l.doc, strings.TrimPrefix(strings.TrimPrefix(line, "///"), " "))
			}
		default:
			return
		}
	}
}

func (l *lexer) next(pattern bool) (token, error) {
	l.skip(pattern)
	start, off := l.pos(), l.off
	doc := strings.Join(l.doc, "\n")
	l.doc = nil
	tok := func(k tokKind, text string) token {
		return token{kind: k, text: text, pos: start, off: off, end: l.off, doc: doc}
	}
	if l.off >= len(l.src) {
		return tok(tokEOF, ""), nil
	}
	if pattern {
		return l.pattern(start, off)
	}

	c := l.src[l.off]
	switch {
	case isLetter(c) || c == '_':
		for l.off < len(l.src) && (isLetter(l.src[l.off]) || isDigit(l.src[l.off]) || l.src[l.off] == '_') {
			l.advance()
		}
		return tok(tokIdent, string(l.src[off:l.off])), nil

	case isDigit(c):
		digit, hex := isDigit, false
		if c == '0' && (l.peekByte(1) == 'x' || l.peekByte(1) == 'X') {
			l.advance()
			l.advance()
			digit, hex = isHexDigit, true
		}
		for l.off < len(l.src) && digit(l.src[l.off]) {
			l.advance()
		}
		if !hex && l.fraction() {
			text := string(l.src[off:l.off])
			if l.off < len(l.src) && (isLetter(l.src[l.off]) || l.src[l.off] == '_') {
				return token{}, errorf(start, "malformed number %q", text+string(l.src[l.off]))
			}
			return tok(tokFloat, text), nil
		}
		for l.off < len(l.src) && (isLetter(l.src[l.off]) || isDigit(l.src[l.off]) || l.src[l.off] == '_') {
			digit = nil
			l.advance()
		}
		text := string(l.src[off:l.off])
		if digit == nil || strings.EqualFold(text, "0x") {
			return token{}, errorf(start, "malformed number %q", text)
		}
		return tok(tokInt, text), nil

	case c == '.':
		l.advance()
		if l.off < len(l.src) && l.src[l.off] == '.' {
			l.advance()
			return tok(tokPunct, ".."), nil
		}
		return tok(tokPunct, "."), nil

	case strings.IndexByte(punctuation, c) >= 0:
		l.advance()
		return tok(tokPunct, string(c)), nil

	case c == '"':
		text, err := l.str(start)
		if err != nil {
			return token{}, err
		}
		return tok(tokString, text), nil
	}
	r, _ := utf8.DecodeRune(l.src[l.off:])
	return token{}, errorf(start, "unexpected character %q", r)
}

// fraction reads the `.5` and `e-3` of a decimal float after its integer
// digits, and reports whether there was one. `0..9` is a range, not a float.
func (l *lexer) fraction() bool {
	found := false
	if l.peekByte(0) == '.' && isDigit(l.peekByte(1)) {
		l.advance()
		for l.off < len(l.src) && isDigit(l.src[l.off]) {
			l.advance()
		}
		found = true
	}
	if c := l.peekByte(0); c == 'e' || c == 'E' {
		n := 1
		if s := l.peekByte(1); s == '+' || s == '-' {
			n = 2
		}
		if isDigit(l.peekByte(n)) {
			for range n {
				l.advance()
			}
			for l.off < len(l.src) && isDigit(l.src[l.off]) {
				l.advance()
			}
			found = true
		}
	}
	return found
}

// str reads a double-quoted string on one line, decoding \" \\ \n \t \r and
// \u{hex}.
func (l *lexer) str(start Pos) (string, error) {
	l.advance()
	var b strings.Builder
	for {
		if l.off >= len(l.src) || l.src[l.off] == '\n' {
			return "", errorf(start, "unterminated string: it must close with \" on the same line")
		}
		c := l.src[l.off]
		if c == '"' {
			l.advance()
			return b.String(), nil
		}
		if c != '\\' {
			r, n := utf8.DecodeRune(l.src[l.off:])
			b.WriteRune(r)
			for range n {
				l.advance()
			}
			continue
		}
		esc := l.pos()
		l.advance()
		if l.off >= len(l.src) {
			return "", errorf(esc, "unterminated string")
		}
		e := l.src[l.off]
		l.advance()
		switch e {
		case '"', '\\':
			b.WriteByte(e)
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'u':
			if l.peekByte(0) != '{' {
				return "", errorf(esc, "a \\u escape is written \\u{hex}")
			}
			l.advance()
			h := l.off
			for l.off < len(l.src) && isHexDigit(l.src[l.off]) {
				l.advance()
			}
			hex := string(l.src[h:l.off])
			if l.peekByte(0) != '}' || hex == "" || len(hex) > 6 {
				return "", errorf(esc, "a \\u escape is written \\u{hex}, with 1 to 6 hex digits")
			}
			l.advance()
			var r rune
			for _, d := range hex {
				r = r*16 + rune(hexVal(byte(d)))
			}
			if !utf8.ValidRune(r) {
				return "", errorf(esc, "\\u{%s} is not a Unicode scalar value", hex)
			}
			b.WriteRune(r)
		default:
			return "", errorf(esc, "unknown escape \\%c (escapes: \\\" \\\\ \\n \\t \\r \\u{hex})", e)
		}
	}
}

func hexVal(c byte) int {
	switch {
	case isDigit(c):
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}

// pattern reads `/…/`. A `\/` inside stands for a slash; every other escape is
// left for the regular-expression syntax itself.
func (l *lexer) pattern(start Pos, off int) (token, error) {
	if l.src[l.off] != '/' {
		return token{}, errorf(start, "expected a /pattern/ after ~")
	}
	l.advance()
	var b strings.Builder
	for {
		if l.off >= len(l.src) || l.src[l.off] == '\n' {
			return token{}, errorf(start, "unterminated pattern: it must close with / on the same line")
		}
		c := l.src[l.off]
		if c == '\\' && l.peekByte(1) == '/' {
			b.WriteByte('/')
			l.advance()
			l.advance()
			continue
		}
		l.advance()
		if c == '/' {
			return token{kind: tokRegex, text: b.String(), pos: start, off: off, end: l.off}, nil
		}
		b.WriteByte(c)
	}
}

func isLetter(c byte) bool   { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isUpper(c byte) bool    { return c >= 'A' && c <= 'Z' }
func isLower(c byte) bool    { return c >= 'a' && c <= 'z' }
func isDigit(c byte) bool    { return c >= '0' && c <= '9' }
func isHexDigit(c byte) bool { return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
