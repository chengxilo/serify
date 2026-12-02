// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package sszimport

import (
	"fmt"
	"math/big"
	"strings"
	"unicode"
)

// Eval evaluates an integer expression as the specs write constants and type
// bounds: integers, constants, + - * // **, parentheses, and a type applied as
// a cast (uint64(2**11), Epoch(0)), which leaves its argument as it is.
func (s *Spec) Eval(expr string) (*big.Int, error) {
	toks, err := tokenize(expr)
	if err != nil {
		return nil, err
	}
	p := &exprParser{spec: s, toks: toks}
	v, err := p.sum()
	if err != nil {
		return nil, err
	}
	if p.i != len(p.toks) {
		return nil, fmt.Errorf("unexpected %q in %q", p.toks[p.i], expr)
	}
	return v, nil
}

func tokenize(expr string) ([]string, error) {
	var toks []string
	r := []rune(expr)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case unicode.IsDigit(c) || unicode.IsLetter(c) || c == '_':
			j := i
			for j < len(r) && (unicode.IsDigit(r[j]) || unicode.IsLetter(r[j]) || r[j] == '_') {
				j++
			}
			toks = append(toks, string(r[i:j]))
			i = j
		case strings.HasPrefix(string(r[i:]), "**"), strings.HasPrefix(string(r[i:]), "//"):
			toks = append(toks, string(r[i:i+2]))
			i += 2
		case strings.ContainsRune("+-*()", c):
			toks = append(toks, string(c))
			i++
		default:
			return nil, fmt.Errorf("unexpected %q in %q", c, expr)
		}
	}
	return toks, nil
}

type exprParser struct {
	spec *Spec
	toks []string
	i    int
}

func (p *exprParser) peek() string {
	if p.i < len(p.toks) {
		return p.toks[p.i]
	}
	return ""
}

func (p *exprParser) sum() (*big.Int, error) {
	v, err := p.product()
	if err != nil {
		return nil, err
	}
	for op := p.peek(); op == "+" || op == "-"; op = p.peek() {
		p.i++
		w, err := p.product()
		if err != nil {
			return nil, err
		}
		if op == "+" {
			v = new(big.Int).Add(v, w)
		} else {
			v = new(big.Int).Sub(v, w)
		}
	}
	return v, nil
}

func (p *exprParser) product() (*big.Int, error) {
	v, err := p.power()
	if err != nil {
		return nil, err
	}
	for op := p.peek(); op == "*" || op == "//"; op = p.peek() {
		p.i++
		w, err := p.power()
		if err != nil {
			return nil, err
		}
		if op == "*" {
			v = new(big.Int).Mul(v, w)
		} else {
			if w.Sign() == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			v = new(big.Int).Div(v, w)
		}
	}
	return v, nil
}

func (p *exprParser) power() (*big.Int, error) {
	v, err := p.atom()
	if err != nil {
		return nil, err
	}
	if p.peek() != "**" {
		return v, nil
	}
	p.i++
	e, err := p.power()
	if err != nil {
		return nil, err
	}
	if e.Sign() < 0 || !e.IsInt64() || e.Int64() > 4096 {
		return nil, fmt.Errorf("exponent %s is out of range", e)
	}
	return new(big.Int).Exp(v, e, nil), nil
}

func (p *exprParser) atom() (*big.Int, error) {
	t := p.peek()
	p.i++
	switch {
	case t == "":
		return nil, fmt.Errorf("expression ends early")
	case t == "(":
		v, err := p.sum()
		if err != nil {
			return nil, err
		}
		if p.peek() != ")" {
			return nil, fmt.Errorf("missing )")
		}
		p.i++
		return v, nil
	case unicode.IsDigit(rune(t[0])):
		v, ok := new(big.Int).SetString(strings.ReplaceAll(t, "_", ""), 0)
		if !ok {
			return nil, fmt.Errorf("bad integer %q", t)
		}
		return v, nil
	case p.peek() == "(":
		return p.atom() // a cast: the parenthesized argument is the value
	case unicode.IsLetter(rune(t[0])) || t[0] == '_':
		return p.spec.Value(t)
	}
	return nil, fmt.Errorf("unexpected %q", t)
}
