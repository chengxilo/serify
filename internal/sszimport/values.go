// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package sszimport

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"gopkg.in/yaml.v3"
)

// writeValue writes a vector's value, as value.yaml holds it, as serify case
// data of the type sh. The spellings differ only for bytes, which both write
// as 0x hex but serify writes empty as [], and bits, which a vector writes as
// SSZ's own packed hex and serify as a string of 0 and 1.
//
//nolint:gocognit,cyclop // one branch per shape
func (s *Spec) writeValue(b *strings.Builder, sh *shape, n *yaml.Node) error {
	switch sh.kind {
	case shapeUint:
		v, ok := new(big.Int).SetString(scalar(n), 10)
		if !ok || v.Sign() < 0 || v.BitLen() > sh.bits {
			return fmt.Errorf("line %d: %q is not a uint%d", n.Line, scalar(n), sh.bits)
		}
		b.WriteString(v.String())
	case shapeBool:
		switch scalar(n) {
		case "true", "false":
			b.WriteString(scalar(n))
		default:
			return fmt.Errorf("line %d: %q is not a boolean", n.Line, scalar(n))
		}
	case shapeBytes:
		raw, err := hexValue(n)
		if err != nil {
			return err
		}
		if err := checkLen(n, sh, big.NewInt(int64(len(raw))), "bytes"); err != nil {
			return err
		}
		if len(raw) == 0 {
			b.WriteString("[]")
		} else {
			b.WriteString("0x" + hex.EncodeToString(raw))
		}
	case shapeBits:
		raw, err := hexValue(n)
		if err != nil {
			return err
		}
		bits, err := unpackBits(raw, sh)
		if err != nil {
			return fmt.Errorf("line %d: %w", n.Line, err)
		}
		if err := checkLen(n, sh, big.NewInt(int64(len(bits))), "bits"); err != nil {
			return err
		}
		b.WriteString(`"` + bits + `"`)
	case shapeList:
		if n.Kind != yaml.SequenceNode {
			return fmt.Errorf("line %d: expected a list", n.Line)
		}
		if err := checkLen(n, sh, big.NewInt(int64(len(n.Content))), "elements"); err != nil {
			return err
		}
		b.WriteString("[")
		for i, item := range n.Content {
			if i > 0 {
				b.WriteString(", ")
			}
			if err := s.writeValue(b, sh.elem, item); err != nil {
				return err
			}
		}
		b.WriteString("]")
	case shapeContainer:
		return s.writeContainer(b, sh.container, n)
	}
	return nil
}

func (s *Spec) writeContainer(b *strings.Builder, name string, n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected the fields of %s", n.Line, name)
	}
	byName := map[string]*yaml.Node{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		byName[n.Content[i].Value] = n.Content[i+1]
	}
	fields := s.Containers[name]
	if len(byName) != len(fields) {
		return fmt.Errorf("line %d: %s has %d fields, the value %d", n.Line, name, len(fields), len(byName))
	}
	b.WriteString("{ ")
	for i, f := range fields {
		v, ok := byName[f.Name]
		if !ok {
			return fmt.Errorf("line %d: the value has no field %s.%s", n.Line, name, f.Name)
		}
		sh, err := s.resolve(f.Type)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", name, f.Name, err)
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(f.Name + ": ")
		if err := s.writeValue(b, sh, v); err != nil {
			return fmt.Errorf("%s.%s: %w", name, f.Name, err)
		}
	}
	b.WriteString(" }")
	return nil
}

func scalar(n *yaml.Node) string {
	if n.Kind != yaml.ScalarNode {
		return fmt.Sprintf("<a %s>", map[yaml.Kind]string{yaml.SequenceNode: "list", yaml.MappingNode: "mapping"}[n.Kind])
	}
	return n.Value
}

func hexValue(n *yaml.Node) ([]byte, error) {
	digits, ok := strings.CutPrefix(scalar(n), "0x")
	if !ok {
		return nil, fmt.Errorf("line %d: %q is not 0x-prefixed hex", n.Line, scalar(n))
	}
	raw, err := hex.DecodeString(digits)
	if err != nil {
		return nil, fmt.Errorf("line %d: %w", n.Line, err)
	}
	return raw, nil
}

func checkLen(n *yaml.Node, sh *shape, got *big.Int, unit string) error {
	if sh.fixed && got.Cmp(sh.n) != 0 || !sh.fixed && got.Cmp(sh.n) > 0 {
		want := "exactly "
		if !sh.fixed {
			want = "at most "
		}
		return fmt.Errorf("line %d: %s %s, the type takes %s%s", n.Line, got, unit, want, sh.n)
	}
	return nil
}

// unpackBits reads SSZ's packing of bits, least significant bit first: a
// Bitvector its n bits, a Bitlist those below its highest set bit, which marks
// its length.
func unpackBits(raw []byte, sh *shape) (string, error) {
	var count int
	if sh.fixed {
		count = int(sh.n.Int64())
		if len(raw) != (count+7)/8 {
			return "", fmt.Errorf("a Bitvector[%d] is %d bytes, got %d", count, (count+7)/8, len(raw))
		}
	} else {
		if len(raw) == 0 || raw[len(raw)-1] == 0 {
			return "", fmt.Errorf("a Bitlist's last byte holds its delimiter bit, so it is never zero")
		}
		last := raw[len(raw)-1]
		top := 7
		for last>>top == 0 {
			top--
		}
		count = (len(raw)-1)*8 + top
	}
	var b strings.Builder
	for i := range count {
		b.WriteByte('0' + raw[i/8]>>(i%8)&1)
	}
	return b.String(), nil
}
