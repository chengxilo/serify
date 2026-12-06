// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/report"
)

// Cascade skips: recorded when the *reference* could not produce bytes, so every
// worker's round is skipped as a consequence. These are fallout from a failure
// that is already reported elsewhere, not a statement about a worker's coverage,
// so the gaps files do not govern them.
const (
	SkipRefSerializeFailed = "reference serialize failed"
	SkipRefUnsupported     = "reference worker does not support this type/format"
)

func isCascadeSkip(res report.Result) bool {
	return res.Detail == SkipRefSerializeFailed || res.Detail == SkipRefUnsupported ||
		res.Detail == SkipRefProbeFailed ||
		res.Operation == report.OpMatrix
}

// CheckGaps holds every worker's skips to what its gaps file declares.
//
// A SKIP alone does not fail a run, so a renamed type, a dropped registration
// or a typo'd entry would turn green. Here each one is settled:
//
//	declared                 -> GAP, carrying the declared reason
//	undeclared, fault format -> SKIP: the language cannot commit that fault
//	undeclared               -> FAIL (coverage regressed, or the gap was never declared)
//	declared, unused         -> WARN (stale entry, delete it)
//
// A language with no gaps file is expected to cover everything. Case gaps never
// reach this check: Run does not send those cases at all.
func CheckGaps(rep *report.Report, set *conf.CasesSet, gaps map[string]conf.Gaps) {
	faults := map[string]bool{} // "type/format"
	for _, ty := range set.Types {
		for f := range ty.Faults {
			faults[ty.Name+"/"+f] = true
		}
	}

	used := map[string]map[string]bool{} // lang → declared entry → seen
	mark := func(lang, entry string) {
		if used[lang] == nil {
			used[lang] = map[string]bool{}
		}
		used[lang][entry] = true
	}

	var settled []report.Result
	for testID, byLang := range rep.Results {
		typeName, format, _ := conf.ParseTestID(testID)
		for lang, byOp := range byLang {
			for op, res := range byOp {
				if res.Status != report.StatusSkip || isCascadeSkip(res) {
					continue
				}
				g := gaps[lang]
				reason, ok := g.SkipReason(typeName, format, op)
				byKind := false
				if !ok && len(res.Kinds) > 0 {
					reason, ok = g.KindReason(res.Kinds)
					byKind = ok
					// A declared kind is needed even while another kind the
					// skip names is not: it is not stale.
					for _, k := range res.Kinds {
						if _, declared := g.Kinds[k]; declared {
							mark(lang, "kinds: "+k)
						}
					}
				}
				if !ok && faults[typeName+"/"+format] {
					continue
				}
				if !ok {
					res.Status = report.StatusFail
					res.Detail = undeclaredSkip(res, g, typeName, format, op, lang)
					settled = append(settled, res)
					continue
				}
				switch {
				case byKind: // its kinds are marked above
				case g.Types[typeName] != "":
					mark(lang, "types: "+typeName)
				case g.Formats[typeName+"/"+format] != "":
					mark(lang, "formats: "+typeName+"/"+format)
				default:
					mark(lang, "operations: "+op+": "+typeName)
				}
				res.Status = report.StatusGap
				res.Detail = reason
				settled = append(settled, res)
			}
		}
	}
	for _, r := range settled {
		rep.Add(r)
	}

	// Only a language that took part can have a stale entry: one absent from
	// this run says nothing about its file, nor does an entry for a type the
	// run left out.
	tested := map[string]bool{}
	for _, ty := range set.Types {
		tested[ty.Name] = true
	}
	for _, lang := range rep.Languages {
		g, ok := gaps[lang]
		if !ok {
			continue
		}
		var declared []string
		for t := range g.Types {
			if tested[t] {
				declared = append(declared, "types: "+t)
			}
		}
		for f := range g.Formats {
			if typeName, _, _ := strings.Cut(f, "/"); tested[typeName] {
				declared = append(declared, "formats: "+f)
			}
		}
		for k := range g.Kinds {
			declared = append(declared, "kinds: "+k)
		}
		for op, byType := range g.Operations {
			for t := range byType {
				if tested[t] {
					declared = append(declared, "operations: "+op+": "+t)
				}
			}
		}
		slices.Sort(declared)
		for _, entry := range declared {
			if used[lang][entry] {
				continue
			}
			rep.Add(report.Result{
				TestID:    entry,
				Language:  lang,
				Operation: report.OpSerialize,
				Status:    report.StatusWarn,
				Detail:    fmt.Sprintf("stale gap %q in the gaps %s block: nothing was skipped, remove it", entry, lang),
			})
		}
	}
}

func undeclaredSkip(res report.Result, g conf.Gaps, typeName, format, op, lang string) string {
	for _, k := range res.Kinds {
		if _, declared := g.Kinds[k]; !declared {
			return fmt.Sprintf("undeclared skip of %s/%s %s by %s (%s): implement %s, or declare `kind %s: \"…\"` "+
				"in the `gaps %s` block", typeName, format, op, lang, res.Detail, k, k, lang)
		}
	}
	return fmt.Sprintf("undeclared skip of %s/%s %s by %s (%s): declare it with a reason "+
		"in a `gaps %s` block, or this is lost coverage", typeName, format, op, lang, res.Detail, lang)
}

// CheckKnownFailures settles each known failure declared for a kind of
// generated case, which caseRun.add leaves out of the per-case verdicts: when
// the run generated cases of that kind and the language failed none of them as
// expected, the declaration is an XPASS, once.
func CheckKnownFailures(rep *report.Report, known map[string]map[string]string) {
	for _, lang := range rep.Languages {
		var declared []string
		for id := range known[lang] {
			if _, _, name := conf.ParseTestID(id); idl.GeneratedKind(name) {
				declared = append(declared, id)
			}
		}
		slices.Sort(declared)
		for _, id := range declared {
			typeName, format, kindName := conf.ParseTestID(id)
			prefix := conf.TestIDFmt(typeName, format, kindName+"_")
			generated, failed := 0, false
			for _, testID := range rep.TestIDs {
				if !strings.HasPrefix(testID, prefix) {
					continue
				}
				generated++
				for _, res := range rep.Results[testID][lang] {
					failed = failed || res.Status == report.StatusXFail
				}
			}
			if generated == 0 || failed {
				continue
			}
			op := report.OpSerialize
			if kindName == idl.MalformedCases {
				op = report.OpDeserialize
			}
			rep.Add(report.Result{
				TestID:    id,
				Language:  lang,
				Operation: op,
				Status:    report.StatusXPass,
				Detail: fmt.Sprintf("%s, by all %d %s cases of %s/%s: remove it from the known_failures %s block",
					xpassDetail(known[lang][id]), generated, kindName, typeName, format, lang),
			})
		}
	}
}
