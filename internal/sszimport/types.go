// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package sszimport

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// shapeKind is what an SSZ type is once its aliases are seen through.
type shapeKind int

const (
	shapeUint shapeKind = iota
	shapeBool
	shapeBytes // ByteVector, ByteList
	shapeBits  // Bitvector, Bitlist
	shapeList  // Vector, List
	shapeContainer
)

// shape is an SSZ type with its aliases resolved: what a value of it is read as.
type shape struct {
	kind      shapeKind
	bits      int      // shapeUint: 8 … 256
	fixed     bool     // shapeBytes, shapeBits, shapeList: a Vector (exactly n) rather than a List (at most n)
	n         *big.Int // shapeBytes, shapeBits, shapeList: the length or the limit
	elem      *shape   // shapeList
	container string   // shapeContainer
}

var (
	bytesN = regexp.MustCompile(`^Bytes(\d+)$`)
	uintN  = regexp.MustCompile(`^uint(8|16|32|64|128|256)$`)
)

// splitType splits "List[Root, LIMIT]" into "List" and its arguments.
func splitType(expr string) (name string, args []string, err error) {
	expr = strings.TrimSpace(expr)
	open := strings.IndexByte(expr, '[')
	if open < 0 {
		return expr, nil, nil
	}
	if !strings.HasSuffix(expr, "]") {
		return "", nil, fmt.Errorf("type %q has no closing ]", expr)
	}
	depth, start := 0, open+1
	for i := open + 1; i < len(expr)-1; i++ {
		switch expr[i] {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(expr[start:i]))
				start = i + 1
			}
		}
	}
	args = append(args, strings.TrimSpace(expr[start:len(expr)-1]))
	return expr[:open], args, nil
}

func (s *Spec) arity(name string, args []string, want int) error {
	if len(args) != want {
		return fmt.Errorf("%s takes %d parameters, got %d", name, want, len(args))
	}
	return nil
}

// serifyType writes an SSZ type expression as a serify type, naming custom
// types and containers as the specs do. deps receives each name it uses.
//
//nolint:gocognit,cyclop // one branch per SSZ type constructor
func (s *Spec) serifyType(expr string, deps map[string]bool) (string, error) {
	name, args, err := splitType(expr)
	if err != nil {
		return "", err
	}
	bound := func(i int) (string, error) {
		v, err := s.Eval(args[i])
		if err != nil {
			return "", err
		}
		return v.String(), nil
	}
	switch {
	case name == "uint256":
		return "int[0..2^256-1]", nil
	case uintN.MatchString(name):
		return name, nil
	case name == "byte":
		return "uint8", nil
	case name == "boolean":
		return "bool", nil
	case bytesN.MatchString(name):
		return "bytes[" + bytesN.FindStringSubmatch(name)[1] + "]", nil
	case name == "ByteVector", name == "ByteList", name == "Bitvector", name == "Bitlist":
		if err := s.arity(name, args, 1); err != nil {
			return "", err
		}
		n, err := bound(0)
		if err != nil {
			return "", err
		}
		base := map[string]string{"ByteVector": "bytes[", "ByteList": "bytes[..", "Bitvector": "bits[", "Bitlist": "bits[.."}[name]
		return base + n + "]", nil
	case name == "Vector", name == "List":
		if err := s.arity(name, args, 2); err != nil {
			return "", err
		}
		n, err := bound(1)
		if err != nil {
			return "", err
		}
		limit := n
		if name == "List" {
			limit = ".." + n
		}
		if args[0] == "byte" {
			return "bytes[" + limit + "]", nil
		}
		elem, err := s.serifyType(args[0], deps)
		if err != nil {
			return "", err
		}
		return "list<" + elem + ">[" + limit + "]", nil
	case args != nil:
		return "", fmt.Errorf("unknown SSZ type constructor %s", name)
	}
	_, alias := s.Aliases[name]
	_, container := s.Containers[name]
	if !alias && !container {
		return "", fmt.Errorf("unknown SSZ type %s: not a basic type, a custom type or a container in the specs", name)
	}
	deps[name] = true
	return name, nil
}

// resolve reads an SSZ type expression down to its shape.
//
//nolint:gocognit,cyclop // one branch per SSZ type constructor
func (s *Spec) resolve(expr string) (*shape, error) {
	name, args, err := splitType(expr)
	if err != nil {
		return nil, err
	}
	switch {
	case uintN.MatchString(name):
		var bits int
		fmt.Sscan(uintN.FindStringSubmatch(name)[1], &bits) //nolint:errcheck // the pattern admits digits only
		return &shape{kind: shapeUint, bits: bits}, nil
	case name == "byte":
		return &shape{kind: shapeUint, bits: 8}, nil
	case name == "boolean":
		return &shape{kind: shapeBool}, nil
	case bytesN.MatchString(name):
		n, _ := new(big.Int).SetString(bytesN.FindStringSubmatch(name)[1], 10)
		return &shape{kind: shapeBytes, fixed: true, n: n}, nil
	case name == "ByteVector", name == "ByteList", name == "Bitvector", name == "Bitlist":
		if err := s.arity(name, args, 1); err != nil {
			return nil, err
		}
		n, err := s.Eval(args[0])
		if err != nil {
			return nil, err
		}
		k := shapeBytes
		if strings.HasPrefix(name, "Bit") {
			k = shapeBits
		}
		return &shape{kind: k, fixed: name == "ByteVector" || name == "Bitvector", n: n}, nil
	case name == "Vector", name == "List":
		if err := s.arity(name, args, 2); err != nil {
			return nil, err
		}
		n, err := s.Eval(args[1])
		if err != nil {
			return nil, err
		}
		if args[0] == "byte" {
			return &shape{kind: shapeBytes, fixed: name == "Vector", n: n}, nil
		}
		elem, err := s.resolve(args[0])
		if err != nil {
			return nil, err
		}
		return &shape{kind: shapeList, fixed: name == "Vector", n: n, elem: elem}, nil
	case args != nil:
		return nil, fmt.Errorf("unknown SSZ type constructor %s", name)
	}
	if target, ok := s.Aliases[name]; ok {
		return s.resolve(target)
	}
	if _, ok := s.Containers[name]; ok {
		return &shape{kind: shapeContainer, container: name}, nil
	}
	return nil, fmt.Errorf("unknown SSZ type %s", name)
}
