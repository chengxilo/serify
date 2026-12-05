// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package idl

import (
	"math/big"
	"regexp"
	"slices"
	"strconv"

	"github.com/chengxilo/serify/internal/kind"
)

var constructors = []string{"list", "option", "map", "set", "bag", "omap"}

// oneParam are the constructors of one type parameter.
var oneParam = map[string]TypeKind{"list": List, "option": Option, "set": Set, "bag": Bag}

// reserved are the words docs/spec/idl.md defines for later stages. They are
// rejected by name rather than reported as unknown, so the message can say the
// construct exists and is not available yet.
var reserved = map[string]string{
	"never": "it is reserved for a later stage",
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

// file is everything one .serify file declares.
type file struct {
	decls         []*Decl
	suites        []*Suite
	formats       []*FormatDecl
	tests         []*Test
	gaps          []*GapsDecl
	knownFailures []*KnownFailuresDecl
}

func parseFile(name string, src []byte) (*file, error) {
	toks, err := lex(name, src)
	if err != nil {
		return nil, err
	}
	p := &parser{src: src, toks: toks}
	f := &file{}
	for p.peek().kind != tokEOF {
		t := p.next()
		if t.kind != tokIdent {
			return nil, errorf(t.pos, "expected a declaration (type, test, format, suite, gaps, known_failures), got %s", t)
		}
		switch t.text {
		case "type":
			d, err := p.decl()
			if err != nil {
				return nil, err
			}
			f.decls = append(f.decls, d)
		case "test":
			tb, err := p.test(t)
			if err != nil {
				return nil, err
			}
			f.tests = append(f.tests, tb)
		case "format":
			n, err := p.formatName()
			if err != nil {
				return nil, err
			}
			f.formats = append(f.formats, &FormatDecl{Pos: t.pos, Name: n})
		case "suite":
			su, err := p.suite(t)
			if err != nil {
				return nil, err
			}
			f.suites = append(f.suites, su)
		case "gaps":
			g, err := p.gaps(t)
			if err != nil {
				return nil, err
			}
			f.gaps = append(f.gaps, g)
		case "known_failures":
			k, err := p.knownFailures(t)
			if err != nil {
				return nil, err
			}
			f.knownFailures = append(f.knownFailures, k)
		case "import":
			return nil, errorf(t.pos, "`import` is not supported: every .serify file in the suite directory is already in scope")
		default:
			return nil, errorf(t.pos, "expected a declaration (type, test, format, suite, gaps, known_failures), got %s", t)
		}
	}
	return f, nil
}

// ident reads an identifier of any case.
func (p *parser) ident(what string) (token, error) {
	t := p.next()
	if t.kind != tokIdent {
		return t, errorf(t.pos, "expected %s, got %s", what, t)
	}
	return t, nil
}

// typeName reads a declared type's name.
func (p *parser) typeName() (token, error) {
	t := p.next()
	if t.kind != tokIdent || !isUpper(t.text[0]) {
		return t, errorf(t.pos, "expected a type name starting with an uppercase letter, got %s", t)
	}
	return t, nil
}

// formatName reads a format's name. Unlike other names it may contain `-`,
// as in `zero-copy`, provided nothing separates the parts.
func (p *parser) formatName() (string, error) {
	t, err := p.ident("a format name")
	if err != nil {
		return "", err
	}
	name, end := t.text, t.end
	for p.peek().is("-") && p.peek().off == end && p.peekAt(1).kind == tokIdent && p.peekAt(1).off == end+1 {
		p.next()
		part := p.next()
		name += "-" + part.text
		end = part.end
	}
	return name, nil
}

// reason reads `: "text"`, the reason a gaps or known_failures line carries.
func (p *parser) reason() (string, error) {
	if _, err := p.expect(":"); err != nil {
		return "", err
	}
	t := p.next()
	if t.kind != tokString {
		return "", errorf(t.pos, "expected the reason, as a quoted string, got %s", t)
	}
	return t.text, nil
}

func (p *parser) suite(kw token) (*Suite, error) {
	if _, err := p.expect("{"); err != nil {
		return nil, err
	}
	su := &Suite{Pos: kw.pos}
	for !p.peek().is("}") {
		key, err := p.ident("a suite setting")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(":"); err != nil {
			return nil, err
		}
		switch key.text {
		case "reference":
			v, err := p.ident("a language")
			if err != nil {
				return nil, err
			}
			su.Reference = v.text
		default:
			return nil, errorf(key.pos, "unknown suite setting %q (settings: reference)", key.text)
		}
		if p.peek().is(",") {
			p.next()
		}
	}
	p.next()
	return su, nil
}

func (p *parser) test(kw token) (*Test, error) {
	name, err := p.typeName()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect("{"); err != nil {
		return nil, err
	}
	tb := &Test{Pos: kw.pos, Type: name.text}
	sawFormats := false
	for !p.peek().is("}") {
		t := p.next()
		switch {
		case t.kind == tokIdent && t.text == "formats":
			if sawFormats {
				return nil, errorf(t.pos, "test %s already has a formats: line", tb.Type)
			}
			sawFormats = true
			if _, err := p.expect(":"); err != nil {
				return nil, err
			}
			for {
				fu, err := p.formatUse()
				if err != nil {
					return nil, err
				}
				tb.Formats = append(tb.Formats, fu)
				if !p.peek().is(",") {
					break
				}
				p.next()
			}
		case t.kind == tokIdent && t.text == "case":
			c, err := p.testCase(t, tb.Cases)
			if err != nil {
				return nil, err
			}
			tb.Cases = append(tb.Cases, c)
		default:
			return nil, errorf(t.pos, "expected `formats:` or `case` in test %s, got %s", tb.Type, t)
		}
	}
	tb.End = p.next().pos
	return tb, nil
}

// formatUse reads `name(oracle[, fault][, one_way])`.
func (p *parser) formatUse() (*FormatUse, error) {
	pos := p.peek().pos
	name, err := p.formatName()
	if err != nil {
		return nil, err
	}
	if !p.peek().is("(") {
		return nil, errorf(p.peek().pos, "format %s needs its oracle: %s(bytes) or %s(semantic)", name, name, name)
	}
	p.next()
	oracle, err := p.ident("an oracle (bytes or semantic)")
	if err != nil {
		return nil, err
	}
	fu := &FormatUse{Pos: pos, Name: name, Oracle: oracle.text}
	for p.peek().is(",") {
		p.next()
		flag, err := p.ident("a format flag")
		if err != nil {
			return nil, err
		}
		switch flag.text {
		case "fault":
			fu.Fault = true
		case "one_way":
			fu.OneWay = true
		default:
			return nil, errorf(flag.pos, "unknown format flag %q (flags: fault, one_way)", flag.text)
		}
	}
	if _, err := p.expect(")"); err != nil {
		return nil, err
	}
	return fu, nil
}

// testCase reads `case name = value` or `case name = base with { … }` and the
// case's expect blocks, or `case name` and the reject blocks of a case with no
// value. earlier are the test's cases before it, the ones a `with` may derive
// from.
func (p *parser) testCase(kw token, earlier []*Case) (*Case, error) {
	name, err := p.ident("a case name")
	if err != nil {
		return nil, err
	}
	c := &Case{Pos: name.pos, Name: name.text, Doc: kw.doc}
	if p.atWord("reject") {
		if c.Rejects, err = p.bytesBlocks(c, "reject"); err != nil {
			return nil, err
		}
		if p.atWord("expect") {
			return nil, errorf(p.peek().pos, "case %s has no value, so it encodes to no bytes: it only rejects them", c.Name)
		}
		return c, nil
	}
	if t := p.peek(); !t.is("=") {
		return nil, errorf(t.pos, "expected `=` and the value of case %s, or `reject <format> { … }` with bytes every decoder must reject, got %s", c.Name, t)
	}
	p.next()
	if c.Value, err = p.value(); err != nil {
		return nil, err
	}
	if p.atWord("with") {
		p.next()
		changes, err := p.value()
		if err != nil {
			return nil, err
		}
		if c.Value, err = derive(c.Value, changes, earlier); err != nil {
			return nil, err
		}
	}
	if c.Expects, err = p.bytesBlocks(c, "expect"); err != nil {
		return nil, err
	}
	if p.atWord("reject") {
		return nil, errorf(p.peek().pos, "case %s has a value, so it rejects no bytes: a case that rejects bytes is written `case name` with no value", c.Name)
	}
	return c, nil
}

func (p *parser) atWord(word string) bool {
	t := p.peek()
	return t.kind == tokIdent && t.text == word
}

// bytesBlocks reads the `kw format { … }` blocks that follow case c, at most
// one per format.
func (p *parser) bytesBlocks(c *Case, kw string) ([]*CaseBytes, error) {
	var blocks []*CaseBytes
	for p.atWord(kw) {
		pos := p.next().pos
		format, err := p.formatName()
		if err != nil {
			return nil, err
		}
		if bytesFor(blocks, format) != nil {
			return nil, errorf(pos, "case %s already %ss bytes in format %s", c.Name, kw, format)
		}
		if _, err := p.expect("{"); err != nil {
			return nil, err
		}
		b, err := parseBytes(kw, pos, format, p.next())
		if err != nil {
			return nil, err
		}
		if _, err := p.expect("}"); err != nil {
			return nil, err
		}
		blocks = append(blocks, b)
	}
	return blocks, nil
}

// derive applies `base with { field: value, … }`: base's value with the named
// fields replaced. Each field must be one base sets, so a typo cannot add a
// field that the loader would then report against the wrong case.
func derive(base, changes *Value, earlier []*Case) (*Value, error) {
	var from *Case
	if base.Kind == VWord && !base.Neg {
		for _, c := range earlier {
			if c.Name == base.Text {
				from = c
			}
		}
	}
	if from == nil {
		return nil, errorf(base.Pos, "`with` derives a case from an earlier case of the same test; %s is not one", describe(base))
	}
	if from.Value == nil {
		return nil, errorf(base.Pos, "case %s has no value to derive from: it only rejects bytes", from.Name)
	}
	if from.Value.Kind != VMap {
		return nil, errorf(base.Pos, "case %s is not a record, so `with` cannot replace its fields", from.Name)
	}
	if changes.Kind != VMap || len(changes.Entries) == 0 {
		return nil, errorf(changes.Pos, "`with` takes the fields to replace: %s with { field: value }", from.Name)
	}
	out := &Value{Pos: from.Value.Pos, Kind: VMap, Entries: slices.Clone(from.Value.Entries)}
	seen := map[string]bool{}
	for _, ch := range changes.Entries {
		if ch.Key.Kind != VWord || ch.Key.Neg {
			return nil, errorf(ch.Key.Pos, "`with` replaces fields by name; %s is not a field name", describe(ch.Key))
		}
		if seen[ch.Key.Text] {
			return nil, errorf(ch.Key.Pos, "field %s is replaced twice", ch.Key.Text)
		}
		seen[ch.Key.Text] = true
		i := slices.IndexFunc(out.Entries, func(e *Entry) bool { return e.Key.Kind == VWord && e.Key.Text == ch.Key.Text })
		if i < 0 {
			return nil, errorf(ch.Key.Pos, "case %s sets no field %s to replace", from.Name, ch.Key.Text)
		}
		out.Entries[i] = ch
	}
	return out, nil
}

// describe names a value literal in a message.
func describe(v *Value) string {
	switch v.Kind {
	case VWord:
		return strconv.Quote(v.Text)
	case VString:
		return "a string"
	case VMap:
		return "a { … } value"
	case VList:
		return "a list"
	case VCall:
		return strconv.Quote(v.Text + "(…)")
	}
	return "a number"
}

func (p *parser) gaps(kw token) (*GapsDecl, error) {
	lang, err := p.ident("a language")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect("{"); err != nil {
		return nil, err
	}
	g := &GapsDecl{Pos: kw.pos, Lang: lang.text}
	for !p.peek().is("}") {
		k, err := p.ident("type, format, case, serialize, deserialize or kind")
		if err != nil {
			return nil, err
		}
		e := &GapEntry{Pos: k.pos, Kind: k.text}
		if k.text == "kind" {
			name, err := p.ident("a kind, as the protocol names it")
			if err != nil {
				return nil, err
			}
			e.Member = name.text
			if e.Reason, err = p.reason(); err != nil {
				return nil, err
			}
			g.Entries = append(g.Entries, e)
			continue
		}
		ty, err := p.typeName()
		if err != nil {
			return nil, err
		}
		e.Type = ty.text
		switch k.text {
		case "type", "serialize", "deserialize":
		case "format", "case":
			if _, err := p.expect("."); err != nil {
				return nil, err
			}
			if k.text == "format" {
				e.Member, err = p.formatName()
			} else {
				var c token
				c, err = p.ident("a case name")
				e.Member = c.text
			}
			if err != nil {
				return nil, err
			}
		default:
			return nil, errorf(k.pos, "unknown gap %q (gaps: type, format, case, serialize, deserialize, kind)", k.text)
		}
		if e.Reason, err = p.reason(); err != nil {
			return nil, err
		}
		g.Entries = append(g.Entries, e)
	}
	p.next()
	return g, nil
}

func (p *parser) knownFailures(kw token) (*KnownFailuresDecl, error) {
	lang, err := p.ident("a language")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect("{"); err != nil {
		return nil, err
	}
	k := &KnownFailuresDecl{Pos: kw.pos, Lang: lang.text}
	for !p.peek().is("}") {
		ty, err := p.typeName()
		if err != nil {
			return nil, err
		}
		e := &KnownFailure{Pos: ty.pos, Type: ty.text}
		if _, err := p.expect("."); err != nil {
			return nil, err
		}
		if e.Format, err = p.formatName(); err != nil {
			return nil, err
		}
		if _, err := p.expect("."); err != nil {
			return nil, err
		}
		c, err := p.ident("a case name")
		if err != nil {
			return nil, err
		}
		e.Case = c.text
		if e.Reason, err = p.reason(); err != nil {
			return nil, err
		}
		k.Entries = append(k.Entries, e)
	}
	p.next()
	return k, nil
}

// value reads a value literal. Its meaning waits for the type it is checked
// against: see conf.decodeValue.
func (p *parser) value() (*Value, error) {
	t := p.peek()
	switch {
	case t.is("{"):
		p.next()
		v := &Value{Pos: t.pos, Kind: VMap}
		for !p.peek().is("}") {
			k, err := p.value()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(":"); err != nil {
				return nil, err
			}
			val, err := p.value()
			if err != nil {
				return nil, err
			}
			v.Entries = append(v.Entries, &Entry{Key: k, Val: val})
			if !p.peek().is(",") {
				break
			}
			p.next()
		}
		if _, err := p.expect("}"); err != nil {
			return nil, err
		}
		return v, nil
	case t.is("["):
		p.next()
		v := &Value{Pos: t.pos, Kind: VList}
		for !p.peek().is("]") {
			item, err := p.value()
			if err != nil {
				return nil, err
			}
			v.Items = append(v.Items, item)
			if !p.peek().is(",") {
				break
			}
			p.next()
		}
		if _, err := p.expect("]"); err != nil {
			return nil, err
		}
		return v, nil
	case t.kind == tokString:
		p.next()
		return &Value{Pos: t.pos, Kind: VString, Str: t.text}, nil
	case t.kind == tokFloat:
		p.next()
		return &Value{Pos: t.pos, Kind: VFloat, Text: t.text}, nil
	case t.is("-") && p.peekAt(1).kind == tokFloat:
		p.next()
		f := p.next()
		return &Value{Pos: t.pos, Kind: VFloat, Text: "-" + f.text}, nil
	case t.is("-") && p.peekAt(1).kind == tokIdent:
		p.next()
		w := p.next()
		return &Value{Pos: t.pos, Kind: VWord, Text: w.text, Neg: true}, nil
	case t.kind == tokInt || t.is("-"):
		start := p.i
		n, err := p.bound()
		if err != nil {
			return nil, err
		}
		v := &Value{Pos: t.pos, Kind: VInt, Int: n}
		if p.i == start+1 {
			v.Text = t.text
		} else if p.i == start+2 && t.is("-") {
			v.Text = "-" + p.toks[start+1].text
		}
		return v, nil
	case t.kind == tokIdent:
		p.next()
		if !p.peek().is("(") {
			return &Value{Pos: t.pos, Kind: VWord, Text: t.text}, nil
		}
		p.next()
		arg, err := p.value()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(")"); err != nil {
			return nil, err
		}
		return &Value{Pos: t.pos, Kind: VCall, Text: t.text, Arg: arg}, nil
	}
	return nil, errorf(t.pos, "expected a value, got %s", t)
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
	case oneParam[t.text] != 0:
		elem, err := p.params(1)
		if err != nil {
			return nil, err
		}
		ty = &Type{Pos: t.pos, Kind: oneParam[t.text], Elem: elem[0]}
	case t.text == "map" || t.text == "omap":
		kv, err := p.params(2)
		if err != nil {
			return nil, err
		}
		k := Map
		if t.text == "omap" {
			k = OMap
		}
		ty = &Type{Pos: t.pos, Kind: k, Key: kv[0], Elem: kv[1]}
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

// ParseValue reads one value literal, as a case writes it after `=`. name is
// where the text came from, for the positions in errors.
func ParseValue(name, src string) (*Value, error) {
	toks, err := lex(name, []byte(src))
	if err != nil {
		return nil, err
	}
	p := &parser{src: []byte(src), toks: toks}
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEOF {
		return nil, errorf(t.pos, "expected the end of the value, got %s", t)
	}
	return v, nil
}
