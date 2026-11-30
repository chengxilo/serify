// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package conf

import (
	"fmt"
	"slices"
	"strings"

	"github.com/iancoleman/strcase"

	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/lang"
)

// Gaps is what one language's worker declares it cannot cover, in a `gaps`
// block, each entry with its reason. Every other skip that worker reports
// fails the run, so a dropped registration or a renamed type surfaces instead
// of turning green. Keys are wire names:
//
//	Types:      type → reason; every format, both directions
//	Formats:    "type/format" → reason; both directions
//	Operations: serialize|deserialize → type → reason
//	Cases:      "type/case" → reason; every format. The case is never sent to
//	            the worker: it is for a value the language cannot represent.
//	Kinds:      kind → reason; every type that holds the kind, when the
//	            worker's library answers bind naming it as one it lacks
type Gaps struct {
	Types      map[string]string
	Formats    map[string]string
	Operations map[string]map[string]string
	Cases      map[string]string
	Kinds      map[string]string
}

// SkipReason returns the declared reason a worker may skip one direction of a
// (type, format), and whether there is one.
func (g Gaps) SkipReason(typeName, format, op string) (string, bool) {
	if r, ok := g.Types[typeName]; ok {
		return r, true
	}
	if r, ok := g.Formats[typeName+"/"+format]; ok {
		return r, true
	}
	r, ok := g.Operations[op][typeName]
	return r, ok
}

// KindReason returns the declared reasons a worker's library may lack kinds,
// and whether every one of them is declared.
func (g Gaps) KindReason(kinds []string) (string, bool) {
	reasons := make([]string, len(kinds))
	for i, k := range kinds {
		r, ok := g.Kinds[k]
		if !ok {
			return "", false
		}
		reasons[i] = k + ": " + r
	}
	return strings.Join(reasons, "; "), true
}

// CaseReason returns the declared reason a case is not sent to the worker.
func (g Gaps) CaseReason(typeName, caseName string) (string, bool) {
	r, ok := g.Cases[typeName+"/"+caseName]
	return r, ok
}

// gapsOf collects each language's `gaps` block, keyed as test ids are: the
// tested type's wire name, then the format or case. A kind entry must name a
// kind one of types holds.
func gapsOf(s *idl.Schema, types []*CasesFile) (map[string]Gaps, error) {
	var held []string
	for _, ty := range types {
		held = append(held, KindsIn(ty.Schema)...)
	}
	slices.Sort(held)
	held = slices.Compact(held)
	out := map[string]Gaps{}
	for _, d := range s.Gaps {
		if !slices.Contains(lang.All, d.Lang) {
			return nil, fmt.Errorf("%s: gaps %s: not a language (languages: %s)", d.Pos, d.Lang, strings.Join(lang.All, ", "))
		}
		g := Gaps{
			Types:      map[string]string{},
			Formats:    map[string]string{},
			Operations: map[string]map[string]string{},
			Cases:      map[string]string{},
			Kinds:      map[string]string{},
		}
		for _, e := range d.Entries {
			t := strcase.ToSnake(e.Type)
			switch e.Kind {
			case "kind":
				if !slices.Contains(held, e.Member) {
					return nil, fmt.Errorf("%s: gaps %s: no tested type holds kind %s (they hold %s)",
						e.Pos, d.Lang, e.Member, strings.Join(held, ", "))
				}
				g.Kinds[e.Member] = e.Reason
			case "type":
				g.Types[t] = e.Reason
			case "format":
				g.Formats[t+"/"+e.Member] = e.Reason
			case "case":
				g.Cases[t+"/"+e.Member] = e.Reason
			default:
				if g.Operations[e.Kind] == nil {
					g.Operations[e.Kind] = map[string]string{}
				}
				g.Operations[e.Kind][t] = e.Reason
			}
		}
		out[d.Lang] = g
	}
	return out, nil
}

// knownFailuresOf collects each language's `known_failures` block as test id →
// reason.
func knownFailuresOf(s *idl.Schema) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, d := range s.KnownFailures {
		if !slices.Contains(lang.All, d.Lang) {
			return nil, fmt.Errorf("%s: known_failures %s: not a language (languages: %s)",
				d.Pos, d.Lang, strings.Join(lang.All, ", "))
		}
		if out[d.Lang] == nil {
			out[d.Lang] = map[string]string{}
		}
		for _, e := range d.Entries {
			out[d.Lang][TestIDFmt(strcase.ToSnake(e.Type), e.Format, e.Case)] = e.Reason
		}
	}
	return out, nil
}

// CheckReference rejects gaps declared for the reference language: every other
// worker is compared against it, so it must cover every case. It runs once the
// reference is settled, after --ref.
func CheckReference(set *CasesSet) error {
	if g, ok := set.Gaps[set.ReferenceLanguage]; ok && !g.empty() {
		return fmt.Errorf("gaps %s: %s is the reference language and must cover every case, "+
			"since every other worker is compared against it", set.ReferenceLanguage, set.ReferenceLanguage)
	}
	return nil
}

func (g Gaps) empty() bool {
	return len(g.Types) == 0 && len(g.Formats) == 0 && len(g.Operations) == 0 && len(g.Cases) == 0 &&
		len(g.Kinds) == 0
}
