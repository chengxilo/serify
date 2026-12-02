// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/worker"
)

// CheckDomains checks every case value against the domain each worker's
// library reported in ping, before any case runs. A value a library cannot hold
// stops the run unless the suite declares its case a gap for that language;
// a case gap whose values the library can hold stops it too, as a stale entry.
func CheckDomains(set *conf.CasesSet, workers map[string]*worker.Worker, gaps map[string]conf.Gaps) error {
	var problems []string
	unheld := map[string][]string{} // lang → the cases it cannot hold, as gap entries name them
	for _, lang := range slices.Sorted(maps.Keys(workers)) {
		w, g := workers[lang], gaps[lang]
		for _, ty := range set.Types {
			if _, gapped := g.Types[ty.Name]; gapped {
				continue
			}
			for _, tc := range ty.Cases {
				if tc.Rejecting() {
					continue
				}
				entry := ty.TypeName + "." + tc.Name
				where, why := conf.OutsideDomain(ty.Root, tc.Data, w.Domains)
				_, gapped := g.CaseReason(ty.Name, tc.Name)
				switch {
				case why != nil && !gapped:
					problems = append(problems, fmt.Sprintf("%s cannot hold case %s: at %s, %v (%s)",
						lang, entry, where, why, domainsText(w.Domains)))
					unheld[lang] = append(unheld[lang], entry)
				case why == nil && gapped:
					problems = append(problems, fmt.Sprintf("gaps %s: case %s: %s holds every value of this case (%s); remove the entry",
						lang, entry, lang, domainsText(w.Domains)))
				}
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	msg := strings.Join(problems, "\n")
	if len(unheld) > 0 {
		msg += "\n\nResolve a case a language cannot hold one of three ways:\n" +
			"  1. narrow the type so the value is no longer valid (float64[finite], say)\n" +
			"  2. change the representation in that language's library so it holds the value\n" +
			"  3. accept the gap, with a reason the case is never sent there:"
		for _, lang := range slices.Sorted(maps.Keys(unheld)) {
			msg += "\n\n     gaps " + lang + " {\n"
			for _, entry := range unheld[lang] {
				msg += fmt.Sprintf("       case %s: \"<why %s cannot hold it>\"\n", entry, lang)
			}
			msg += "     }"
		}
	}
	return errors.New(msg)
}

// domainsText names what a library reported it can hold, as types.
func domainsText(d conf.Domains) string {
	if len(d) == 0 {
		return "its library holds every value of every type"
	}
	parts := make([]string, 0, len(d))
	for _, scalar := range slices.Sorted(maps.Keys(d)) {
		parts = append(parts, scalar+d[scalar].Src)
	}
	return "its library holds only " + strings.Join(parts, ", ")
}
