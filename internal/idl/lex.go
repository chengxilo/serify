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
)

type token struct {
	kind     tokKind
	text     string // the identifier, digits or punctuation; a pattern's body with `\/` unescaped
	pos      Pos
	off, end int // byte span in the source
}

func (t token) String() string {
	switch t.kind {
	case tokEOF:
		return "end of file"
	case tokRegex:
		return "a pattern"
	}
	return fmt.Sprintf("%q", t.text)
}

func (t token) is(punct string) bool { return t.kind == tokPunct && t.text == punct }

const punctuation = "{}()<>[],:=|~-+^"

// lex splits a .serify source into tokens. A pattern is the one token whose
// lexing depends on what came before it: `/…/` after `~`, where `//` would
// otherwise start a comment.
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
	}
}

type lexer struct {
	file      string
	src       []byte
	off       int
	line, col int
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
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.advance()
			}
		default:
			return
		}
	}
}

func (l *lexer) next(pattern bool) (token, error) {
	l.skip(pattern)
	start, off := l.pos(), l.off
	tok := func(k tokKind, text string) token {
		return token{kind: k, text: text, pos: start, off: off, end: l.off}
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
		digit := isDigit
		if c == '0' && (l.peekByte(1) == 'x' || l.peekByte(1) == 'X') {
			l.advance()
			l.advance()
			digit = isHexDigit
		}
		for l.off < len(l.src) && digit(l.src[l.off]) {
			l.advance()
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
		if l.peekByte(1) != '.' {
			return token{}, errorf(start, "unexpected %q (a range is written lo..hi)", ".")
		}
		l.advance()
		l.advance()
		return tok(tokPunct, ".."), nil

	case strings.IndexByte(punctuation, c) >= 0:
		l.advance()
		return tok(tokPunct, string(c)), nil

	case c == '"':
		// The grammar has no strings. Reading one anyway lets the parser
		// report what it was for, as with `import "x.serify"`.
		l.advance()
		for l.off < len(l.src) && l.src[l.off] != '"' && l.src[l.off] != '\n' {
			l.advance()
		}
		if l.off < len(l.src) && l.src[l.off] == '"' {
			l.advance()
		}
		return tok(tokString, string(l.src[off:l.off])), nil
	}
	r, _ := utf8.DecodeRune(l.src[l.off:])
	return token{}, errorf(start, "unexpected character %q", r)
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
