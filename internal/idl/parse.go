// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"math/big"
	"regexp"
	"slices"

	"github.com/chengxilo/serify/internal/kind"
)

var constructors = []string{"list", "option", "map"}

// reserved are the words docs/spec/idl.md defines for later stages. They are
// rejected by name rather than reported as unknown, so the message can say the
// construct exists and is not available yet.
var reserved = map[string]string{
	"int":      "unbounded integers arrive in stage 2; use a fixed-width integer such as int64",
	"float16":  "it arrives in stage 2",
	"bfloat16": "it arrives in stage 2",
	"bits":     "it arrives in stage 2",
	"set":      "it arrives in stage 2",
	"bag":      "it arrives in stage 2",
	"omap":     "it arrives in stage 2",
	"never":    "it is reserved for a later stage",
}

// respelled are spellings from the YAML `fields:` sections the IDL replaced,
// and common names for scalars serify spells differently.
var respelled = map[string]string{
	"optional": "`optional<T>` is spelled `option<T>`",
	"array":    "`array<T,N>` is spelled `list<T>[N]`",
	"enum":     "an enum is a declared sum whose arms carry nothing: `type Status = idle | busy`",
	"sum":      "a sum is a declaration of its own: `type Shape = circle(float64) | dot`",
	"struct":   "a record is a declaration of its own: `type Point = { x: int32, y: int32 }`",
	"float":    "did you mean float32?",
	"double":   "did you mean float64?",
	"boolean":  "did you mean bool?",
}

// preludeHints answer a lowercase name for a type the prelude declares
// (docs/spec/idl.md § Prelude). They are hints, not keywords: `time` and `date`
// stay free as arm names.
var preludeHints = map[string]string{
	"any":       "a self-describing value is the prelude's Dyn",
	"dyn":       "a self-describing value is the prelude's Dyn",
	"decimal":   "the prelude declares Decimal and ScaledDecimal",
	"instant":   "the prelude declares Instant",
	"timestamp": "the prelude declares Instant",
	"duration":  "the prelude declares Duration",
	"date":      "the prelude declares Date",
	"time":      "the prelude declares TimeOfDay",
	"datetime":  "the prelude declares LocalDateTime and OffsetDateTime",
	"zoned":     "the prelude declares OffsetDateTime",
	"ref":       "a shared reference is an index into a node list (docs/spec/idl.md § Reach)",
}

// preludeTypes are the prelude's declarations. A suite may not declare them,
// and until stage 3 provides them a reference to one says what it is.
var preludeTypes = []string{
	"Instant", "Duration", "Date", "TimeOfDay", "LocalDateTime", "OffsetDateTime",
	"Decimal", "ScaledDecimal", "Dyn", "DynTagged",
}

func isTypeWord(s string) bool {
	_, r := reserved[s]
	_, o := respelled[s]
	return r || o || slices.Contains(kind.Scalars, s) || slices.Contains(constructors, s)
}

type parser struct {
	src  []byte
	toks []token
	i    int
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) peekAt(n int) token {
	if p.i+n < len(p.toks) {
		return p.toks[p.i+n]
	}
	return p.toks[len(p.toks)-1]
}

func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

func (p *parser) expect(punct string) (token, error) {
	t := p.next()
	if !t.is(punct) {
		return t, errorf(t.pos, "expected %q, got %s", punct, t)
	}
	return t, nil
}

func parseFile(file string, src []byte) ([]*Decl, error) {
	toks, err := lex(file, src)
	if err != nil {
		return nil, err
	}
	p := &parser{src: src, toks: toks}
	var decls []*Decl
	for p.peek().kind != tokEOF {
		t := p.next()
		switch {
		case t.kind == tokIdent && t.text == "type":
			d, err := p.decl()
			if err != nil {
				return nil, err
			}
			decls = append(decls, d)
		case t.kind == tokIdent && t.text == "import":
			return nil, errorf(t.pos, "`import` is not supported: every .serify file in the suite directory is already in scope")
		default:
			return nil, errorf(t.pos, "expected a `type` declaration, got %s", t)
		}
	}
	return decls, nil
}

func (p *parser) decl() (*Decl, error) {
	name := p.next()
	if name.kind != tokIdent || !isUpper(name.text[0]) {
		return nil, errorf(name.pos, "expected a type name starting with an uppercase letter, got %s", name)
	}
	if slices.Contains(preludeTypes, name.text) {
		return nil, errorf(name.pos, "%s is the name of a prelude type (docs/spec/idl.md § Prelude); choose another", name.text)
	}
	if p.peek().is("<") {
		return nil, errorf(p.peek().pos, "generic types are reserved and not supported yet")
	}
	if _, err := p.expect("="); err != nil {
		return nil, err
	}
	d := &Decl{Pos: name.pos, Name: name.text}
	t, after := p.peek(), p.peekAt(1)
	var err error
	switch {
	case t.is("{"):
		d.Fields, err = p.record()
	case t.is("|"):
		p.next()
		d.Arms, err = p.sum()
	case t.is("("):
		err = errorf(t.pos, "tuples are reserved and not supported yet; declare a record")
	case t.kind == tokIdent && t.text == "open" && (after.is("{") || after.kind == tokIdent):
		err = errorf(t.pos, "open records and sums are reserved and not supported yet")
	case startsSum(t, after):
		d.Arms, err = p.sum()
	default:
		d.Alias, err = p.typ()
		if err == nil && p.peek().is("|") {
			err = errorf(t.pos, "a sum's arms are named in lowercase; %s is a type", t.text)
		}
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

// startsSum tells `type X = paid | …` from `type X = uint8[…]`. A lowercase
// word that is not a type is an arm. One that is a type still starts a sum when
// an arm's `(` or `|` follows it, so `bool(bool)` can be the arm of a sum.
func startsSum(t, after token) bool {
	if t.kind != tokIdent || !isLower(t.text[0]) {
		return false
	}
	return !isTypeWord(t.text) || after.is("(") || after.is("|")
}

func (p *parser) record() ([]*Field, error) {
	open, err := p.expect("{")
	if err != nil {
		return nil, err
	}
	var fields []*Field
	for !p.peek().is("}") {
		name := p.next()
		if name.kind != tokIdent || !isLower(name.text[0]) {
			return nil, errorf(name.pos, "expected a field name starting with a lowercase letter, got %s", name)
		}
		if _, err := p.expect(":"); err != nil {
			return nil, err
		}
		t, err := p.typ()
		if err != nil {
			return nil, err
		}
		if p.peek().is("=") {
			return nil, errorf(p.peek().pos, "field defaults are reserved and not supported yet")
		}
		fields = append(fields, &Field{Pos: name.pos, Name: name.text, Type: t})
		if p.peek().is(",") {
			p.next()
			continue
		}
		if !p.peek().is("}") {
			return nil, errorf(p.peek().pos, "expected \",\" or \"}\" after field %s, got %s", name.text, p.peek())
		}
	}
	p.next()
	if len(fields) == 0 {
		return nil, errorf(open.pos, "an empty record is not supported yet: not every worker library accepts an empty schema")
	}
	return fields, nil
}

func (p *parser) sum() ([]*Arm, error) {
	var arms []*Arm
	for {
		name := p.next()
		if name.kind != tokIdent || !isLower(name.text[0]) {
			return nil, errorf(name.pos, "expected an arm name starting with a lowercase letter, got %s", name)
		}
		a := &Arm{Pos: name.pos, Name: name.text}
		if p.peek().is("(") {
			p.next()
			t, err := p.typ()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(")"); err != nil {
				return nil, err
			}
			a.Payload = t
		}
		arms = append(arms, a)
		if !p.peek().is("|") {
			return arms, nil
		}
		p.next()
	}
}

func (p *parser) typ() (*Type, error) {
	t := p.next()
	var ty *Type
	switch {
	case t.is("("):
		return nil, errorf(t.pos, "tuples are reserved and not supported yet; declare a record")
	case t.kind != tokIdent:
		return nil, errorf(t.pos, "expected a type, got %s", t)
	case slices.Contains(kind.Scalars, t.text):
		ty = &Type{Pos: t.pos, Kind: Scalar, Scalar: t.text}
	case t.text == "list" || t.text == "option":
		elem, err := p.params(1)
		if err != nil {
			return nil, err
		}
		k := List
		if t.text == "option" {
			k = Option
		}
		ty = &Type{Pos: t.pos, Kind: k, Elem: elem[0]}
	case t.text == "map":
		kv, err := p.params(2)
		if err != nil {
			return nil, err
		}
		ty = &Type{Pos: t.pos, Kind: Map, Key: kv[0], Elem: kv[1]}
	case reserved[t.text] != "":
		return nil, errorf(t.pos, "`%s` is not supported yet: %s", t.text, reserved[t.text])
	case respelled[t.text] != "":
		return nil, errorf(t.pos, "unknown type %q: %s", t.text, respelled[t.text])
	case isUpper(t.text[0]):
		ty = &Type{Pos: t.pos, Kind: Named, Name: t.text}
	case preludeHints[t.text] != "":
		return nil, errorf(t.pos, "unknown type %q: %s, which is not available yet (stage 3)", t.text, preludeHints[t.text])
	default:
		return nil, errorf(t.pos, "unknown type %q (a declared type's name starts with an uppercase letter)", t.text)
	}
	if p.peek().is("[") || p.peek().is("~") {
		r, err := p.refinement()
		if err != nil {
			return nil, err
		}
		ty.Refine = r
	}
	return ty, nil
}

// params reads `<T>` or `<K, V>`.
func (p *parser) params(n int) ([]*Type, error) {
	if _, err := p.expect("<"); err != nil {
		return nil, err
	}
	out := make([]*Type, 0, n)
	for i := range n {
		if i > 0 {
			if _, err := p.expect(","); err != nil {
				return nil, err
			}
		}
		t, err := p.typ()
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if _, err := p.expect(">"); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *parser) refinement() (*Refinement, error) {
	first := p.peek()
	r := &Refinement{Pos: first.pos}
	end := first.off
	if first.is("[") {
		p.next()
		if p.peek().is("]") {
			return nil, errorf(p.peek().pos, "an empty refinement [] constrains nothing")
		}
		for {
			if err := p.refineItem(r); err != nil {
				return nil, err
			}
			if !p.peek().is(",") {
				break
			}
			p.next()
		}
		closing, err := p.expect("]")
		if err != nil {
			return nil, err
		}
		end = closing.end
	}
	if p.peek().is("~") {
		p.next()
		pt := p.next()
		if _, err := regexp.Compile(pt.text); err != nil {
			return nil, errorf(pt.pos, "bad pattern: %v", err)
		}
		// A refinement constrains the whole value, so the pattern must match
		// all of it rather than any substring.
		r.Pattern = regexp.MustCompile(`^(?:` + pt.text + `)$`)
		end = pt.end
	}
	r.Src = string(p.src[first.off:end])
	return r, nil
}

func (p *parser) refineItem(r *Refinement) error {
	t := p.peek()
	switch {
	case t.kind == tokIdent && t.text == "finite":
		p.next()
		r.Finite = true
		return nil
	case t.kind == tokIdent && t.text == "nfc":
		return errorf(t.pos, "the `nfc` refinement is reserved and not supported yet")
	case t.is(".."):
		p.next()
		hi, err := p.bound()
		if err != nil {
			return err
		}
		r.Ranges = append(r.Ranges, Range{Hi: hi})
		return nil
	}
	lo, err := p.bound()
	if err != nil {
		return err
	}
	if !p.peek().is("..") {
		r.Ranges = append(r.Ranges, Range{Lo: lo, Hi: lo})
		return nil
	}
	p.next()
	if p.peek().is(",") || p.peek().is("]") {
		r.Ranges = append(r.Ranges, Range{Lo: lo})
		return nil
	}
	hi, err := p.bound()
	if err != nil {
		return err
	}
	r.Ranges = append(r.Ranges, Range{Lo: lo, Hi: hi})
	return nil
}

// maxExponent keeps `2^e` to sizes a bound can meaningfully have.
const maxExponent = 1024

// bound reads `[-] n [^ e] [(+|-) m]`, enough to write 2^64-1 or -2^63 without
// spelling out twenty digits. The sign binds to the power: -2^63+1 is
// (-(2^63))+1.
func (p *parser) bound() (*big.Int, error) {
	neg := false
	if p.peek().is("-") {
		p.next()
		neg = true
	}
	n, err := p.integer()
	if err != nil {
		return nil, err
	}
	if p.peek().is("^") {
		caret := p.next()
		e, err := p.integer()
		if err != nil {
			return nil, err
		}
		if !e.IsInt64() || e.Int64() > maxExponent {
			return nil, errorf(caret.pos, "exponent %s is larger than %d", e, maxExponent)
		}
		n.Exp(n, e, nil)
	}
	if neg {
		n.Neg(n)
	}
	if t := p.peek(); t.is("+") || t.is("-") {
		p.next()
		m, err := p.integer()
		if err != nil {
			return nil, err
		}
		if t.is("+") {
			n.Add(n, m)
		} else {
			n.Sub(n, m)
		}
	}
	return n, nil
}

func (p *parser) integer() (*big.Int, error) {
	t := p.next()
	if t.kind != tokInt {
		return nil, errorf(t.pos, "expected a number, got %s", t)
	}
	// Explicit bases: SetString's base 0 would read a leading 0 as octal.
	text, base := t.text, 10
	if len(text) > 2 && (text[1] == 'x' || text[1] == 'X') {
		text, base = text[2:], 16
	}
	n, ok := new(big.Int).SetString(text, base)
	if !ok {
		return nil, errorf(t.pos, "malformed number %q", t.text)
	}
	return n, nil
}
