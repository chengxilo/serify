// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package report formats and prints test results to the terminal.
package report

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/fatih/color"

	"github.com/chengxilo/serify/internal/cmp"
	"github.com/chengxilo/serify/internal/conf"
)

// Status is the outcome of one result cell.
type Status string

const (
	StatusPass  Status = "PASS"
	StatusFail  Status = "FAIL"
	StatusXFail Status = "XFAIL"
	StatusXPass Status = "XPASS"
	StatusSkip  Status = "SKIP"
	StatusError Status = "ERROR"
	StatusWarn  Status = "WARN"

	// StatusGap is coverage a worker declared it cannot give, with the reason,
	// in a `gaps` block of the suite. It does not fail the run, and it is
	// tallied apart from PASS so a declared gap never reads as coverage.
	StatusGap Status = "GAP"
)

var statuses = []Status{
	StatusPass, StatusFail, StatusXFail, StatusXPass, StatusSkip, StatusError, StatusWarn, StatusGap,
}

// sectionRuleWidth is the width of the "-----" rule under the FAILURES and
// WARNINGS headings.
const sectionRuleWidth = 60

// Operation names for a Result (ser/deser match the worker op names).
const (
	OpSerialize           = "serialize"
	OpDeserialize         = "deserialize"
	OpMatrix              = "matrix"
	OpAuditMutation       = "audit-mutation"
	OpAuditZeroCopy       = "audit-zero-copy"
	OpAuditStability      = "audit-stability"
	OpAuditInputMut       = "audit-input-mutation"
	OpAuditOutputZeroCopy = "audit-output-zero-copy"
	OpAuditDeserStability = "audit-deser-stability"
)

// Result holds the outcome for one (test, language, Operation) combination.
type Result struct {
	TestID    string
	Language  string
	Operation string
	Status    Status
	Detail    string
	// Kinds are what a SKIP's worker named as missing from its library, for
	// the gaps check; they are not part of the records.
	Kinds []string
}

// Report aggregates all results for printing.
type Report struct {
	mu        sync.Mutex
	Languages []string
	TestIDs   []string
	Results   map[string]map[string]map[string]Result // testID → lang → Operation → Result
	Failures  []Result
	Warnings  []Result
	OutputFmt string
}

// New returns an empty report over langs and testIDs, printed as outputFmt
// (table, json or junit).
func New(langs, testIDs []string, outputFmt string) *Report {
	return &Report{
		Languages: langs,
		TestIDs:   testIDs,
		Results:   make(map[string]map[string]map[string]Result),
		OutputFmt: outputFmt,
	}
}

// AddTestIDs adds the ids of cases a run makes as it goes, all of one type and
// format, after the last id of that type and format, or at the end.
func (r *Report) AddTestIDs(typ, format string, ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	prefix := conf.TestIDFmt(typ, format, "")
	at := len(r.TestIDs)
	for i := len(r.TestIDs) - 1; i >= 0; i-- {
		if strings.HasPrefix(r.TestIDs[i], prefix) {
			at = i + 1
			break
		}
	}
	r.TestIDs = slices.Insert(r.TestIDs, at, ids...)
}

// Add records res, replacing any earlier result for the same test, language
// and operation. It is safe for concurrent use.
func (r *Report) Add(res Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Results[res.TestID] == nil {
		r.Results[res.TestID] = make(map[string]map[string]Result)
	}
	if r.Results[res.TestID][res.Language] == nil {
		r.Results[res.TestID][res.Language] = make(map[string]Result)
	}
	r.Results[res.TestID][res.Language][res.Operation] = res
	sameKey := func(o Result) bool {
		return o.TestID == res.TestID && o.Language == res.Language && o.Operation == res.Operation
	}
	switch res.Status {
	case StatusPass, StatusXFail, StatusSkip, StatusGap:
	case StatusFail, StatusError:
		if i := slices.IndexFunc(r.Failures, sameKey); i >= 0 {
			r.Failures[i] = res
		} else {
			r.Failures = append(r.Failures, res)
		}
	case StatusWarn, StatusXPass:
		if i := slices.IndexFunc(r.Warnings, sameKey); i >= 0 {
			r.Warnings[i] = res
		} else {
			r.Warnings = append(r.Warnings, res)
		}
	}
}

// Print writes the report to stdout in its output format.
func (r *Report) Print() error {
	switch r.OutputFmt {
	case "table":
		return r.printTable()
	case "json":
		return r.printJSON()
	case "junit":
		return r.printJUnit()
	}
	return fmt.Errorf("unknown output format %q (formats: table, json, junit)", r.OutputFmt)
}

var (
	passColor  = color.New(color.FgGreen, color.Bold)
	failColor  = color.New(color.FgRed, color.Bold)
	xfailColor = color.New(color.FgYellow)
	xpassColor = color.New(color.FgYellow, color.Bold)
	skipColor  = color.New(color.FgCyan)
	gapColor   = color.New(color.FgBlue)
	errColor   = color.New(color.FgMagenta, color.Bold)
	warnColor  = color.New(color.FgYellow)
)

func statusColored(s Status) string {
	switch s {
	case StatusPass:
		return passColor.Sprint(StatusPass)
	case StatusFail:
		return failColor.Sprint(StatusFail)
	case StatusXFail:
		return xfailColor.Sprint(StatusXFail)
	case StatusXPass:
		return xpassColor.Sprint(StatusXPass)
	case StatusSkip:
		return skipColor.Sprint(StatusSkip)
	case StatusGap:
		return gapColor.Sprint(StatusGap)
	case StatusWarn:
		return warnColor.Sprint(StatusWarn)
	case StatusError:
		return errColor.Sprint(StatusError)
	}
	panic(fmt.Sprintf("statusColored: unknown status %q", s))
}

//nolint:gocognit // prints the failure and warning sections, then tallies every status
func (r *Report) printTable() error {
	records, err := r.Records()
	if err != nil {
		return err
	}
	if err := RenderTable(os.Stdout, records); err != nil {
		return err
	}

	if len(r.Failures) > 0 {
		fmt.Println()
		fmt.Println(failColor.Sprint("FAILURES:"))
		fmt.Println(strings.Repeat("-", sectionRuleWidth))
		for _, f := range r.Failures {
			fmt.Printf("[%s / %s / %s]\n", f.TestID, f.Language, f.Operation)
			if f.Detail != "" {
				fmt.Print(cmp.ColorizeDiff("  "+f.Detail,
					failColor.Sprint("-"), failColor.Sprint("+")))
			}
			fmt.Println()
		}
	}

	if len(r.Warnings) > 0 {
		fmt.Println()
		fmt.Println(warnColor.Sprint("WARNINGS:"))
		fmt.Println(strings.Repeat("-", sectionRuleWidth))
		for _, w := range r.Warnings {
			fmt.Printf("[%s / %s / %s]\n", w.TestID, w.Language, w.Operation)
			if w.Detail != "" {
				fmt.Print(cmp.ColorizeDiff("  "+w.Detail,
					warnColor.Sprint("-"), warnColor.Sprint("+")))
			}
			fmt.Println()
		}
	}

	if gaps := r.gapLines(); len(gaps) > 0 {
		fmt.Println()
		fmt.Println(gapColor.Sprint("GAPS (declared in gaps blocks, not compared):"))
		fmt.Println(strings.Repeat("-", sectionRuleWidth))
		for _, g := range gaps {
			fmt.Println(g)
		}
	}

	if unimplemented := r.unimplementedTypes(); len(unimplemented) > 0 {
		fmt.Println()
		fmt.Println(warnColor.Sprintf(
			"No worker implements: %s", strings.Join(unimplemented, ", ")))
		fmt.Println("  Every result for these is SKIP, which in the grid above reads the same as a")
		fmt.Println("  healthy run — nothing about them was actually compared.")
	}

	var pass, fail, xfail, xpass, skip, gap, warn int
	for _, byLang := range r.Results {
		for _, byOperation := range byLang {
			for _, res := range byOperation {
				switch res.Status {
				case StatusPass:
					pass++
				case StatusFail, StatusError:
					fail++
				case StatusXFail:
					xfail++
				case StatusXPass:
					xpass++
				case StatusSkip:
					skip++
				case StatusGap:
					gap++
				case StatusWarn:
					warn++
				}
			}
		}
	}
	exitStr := "(exit code 0)"
	if fail > 0 {
		exitStr = "(exit code 1)"
	}

	fmt.Printf("%v  %v  %v  %v  %v  %v  %v  %s\n",
		failColor.Sprintf("FAIL: %d", fail),
		xfailColor.Sprintf("XFAIL: %d", xfail),
		xpassColor.Sprintf("XPASS: %d", xpass),
		skipColor.Sprintf("SKIPPED: %d", skip),
		gapColor.Sprintf("GAP: %d", gap),
		warnColor.Sprintf("WARN: %d", warn),
		passColor.Sprintf("PASSED: %d", pass),
		exitStr,
	)
	return nil
}

// gapLines lists each declared gap once per language, type and reason, in
// language then type order: one gap usually covers many cells.
func (r *Report) gapLines() []string {
	type key struct{ lang, typ, reason string }
	seen := map[key]bool{}
	var keys []key
	for testID, byLang := range r.Results {
		typ, _, _ := strings.Cut(testID, "/")
		for lang, byOperation := range byLang {
			for _, res := range byOperation {
				k := key{lang, typ, res.Detail}
				if res.Status == StatusGap && !seen[k] {
					seen[k] = true
					keys = append(keys, k)
				}
			}
		}
	}
	slices.SortFunc(keys, func(a, b key) int {
		return strings.Compare(a.lang+"\x00"+a.typ+"\x00"+a.reason, b.lang+"\x00"+b.typ+"\x00"+b.reason)
	})
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = fmt.Sprintf("[%s / %s] %s", k.lang, k.typ, k.reason)
	}
	return out
}

// unimplementedTypes returns the types for which every worker skipped every
// case, in name order. A type nobody implements produces a column of SKIP, which
// looks exactly like a healthy run in the grid: the run reports exit 0 having
// compared nothing at all about it.
func (r *Report) unimplementedTypes() []string {
	seen := make(map[string]bool)
	live := make(map[string]bool)
	for testID, byLang := range r.Results {
		typ, _, _ := strings.Cut(testID, "/")
		seen[typ] = true
		for _, byOperation := range byLang {
			for _, res := range byOperation {
				if res.Status != StatusSkip {
					live[typ] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for typ := range seen {
		if !live[typ] {
			out = append(out, typ)
		}
	}
	slices.Sort(out)
	return out
}

// Success reports whether the run recorded no FAIL or ERROR.
func (r *Report) Success() bool {
	return len(r.Failures) == 0
}

type junitSuites struct {
	XMLName xml.Name     `xml:"testsuites"`
	Suites  []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name      string     `xml:"name,attr"`
	Classname string     `xml:"classname,attr"`
	Failure   *junitFail `xml:"failure,omitempty"`
	Skipped   *junitSkip `xml:"skipped,omitempty"`
}

type junitFail struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

type junitSkip struct{}

// rounds returns the rounds that any language has a result for in testID: a
// case that rejects bytes has no serialize round.
func (r *Report) rounds(testID string) []string {
	present := map[string]bool{}
	for _, byOp := range r.Results[testID] {
		for op := range byOp {
			present[op] = true
		}
	}
	return roundsOf(present)
}

func (r *Report) printJSON() error {
	records, err := r.Records()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(records)
}

func (r *Report) printJUnit() error {
	suites := junitSuites{}
	for _, lang := range r.Languages {
		suite := junitSuite{Name: lang}
		for _, tid := range r.TestIDs {
			ops := r.rounds(tid)
			if len(ops) == 0 {
				return fmt.Errorf("no result for %s", tid)
			}
			for _, op := range ops {
				res, ok := r.Results[tid][lang][op]
				if !ok {
					return fmt.Errorf("no %s result for %s in %s", op, tid, lang)
				}
				suite.Tests++
				tc := junitCase{Name: tid + "/" + op, Classname: lang}
				switch res.Status {
				case StatusFail, StatusError:
					suite.Failures++
					tc.Failure = &junitFail{Message: string(res.Status), Text: res.Detail}
				case StatusSkip, StatusXFail, StatusGap:
					tc.Skipped = &junitSkip{}
				case StatusPass, StatusXPass, StatusWarn:
				}
				suite.Cases = append(suite.Cases, tc)
			}
		}
		suites.Suites = append(suites.Suites, suite)
	}
	out, err := xml.MarshalIndent(suites, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(xml.Header + string(out))
	return nil
}
