// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package orch drives the test rounds across all workers concurrently.
package orch

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/chengxilo/serify/internal/cmp"
	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/kind"
	"github.com/chengxilo/serify/internal/mutate"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/worker"
)

// Options controls orchestration behaviour.
type Options struct {
	FullMatrix bool
	TimeoutSec int
	KnownFails map[string]map[string]string // lang → testID → reason
	// Gaps is each language's declared coverage gaps. Run consults only the
	// case gaps, which it does not send; CheckGaps settles the rest afterwards.
	Gaps  map[string]conf.Gaps
	Audit bool
	// Oracle is the comparison strategy for the format currently under test
	// (conf.OracleBytes or conf.OracleSemantic). RunSuite sets it per format
	// before calling Run.
	Oracle string
	// OneWay is whether that format's output cannot be read back (a hash):
	// RunSuite sets it per format too, and its cases are only serialized.
	OneWay bool
	// Malformed is the most byte strings one change away from the reference's
	// encodings that each (type, format) is probed with; none when 0. Seed picks
	// them, and Notes, when set, is told what each (type, format) came to.
	Malformed int
	Seed      uint64
	Notes     io.Writer
}

// RunSuite tests every type in the set against the workers, across each of the
// type's serialization formats. For each (type, format) it binds the workers to
// that schema and format, then runs that type's cases (ids namespaced as
// "type/format/case") via Run. Workers that cannot bind a (type, format)
// combination are marked SKIP for it.
func RunSuite(
	ctx context.Context,
	set *conf.CasesSet,
	workers map[string]*worker.Worker,
	rep *report.Report,
	opts Options,
) error {
	if err := CheckDomains(set, workers, opts.Gaps); err != nil {
		return err
	}
	var firstErr error
	for _, ty := range set.Types {
		for _, format := range ty.Formats {
			if err := ctx.Err(); err != nil {
				return err
			}
			fmtOpts := opts
			fmtOpts.Oracle = ty.Oracles[format]
			fmtOpts.OneWay = ty.OneWay[format]
			if ty.Faults[format] {
				fmtOpts.Malformed = 0
			}
			// The error is already recorded as ERROR rows, so the other
			// (type, format) pairs still run.
			if err := runTypeFormat(ctx, set, ty, format, workers, rep, fmtOpts); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// runTypeFormat binds all workers to one (type, format) and runs its cases.
func runTypeFormat(
	ctx context.Context,
	set *conf.CasesSet,
	ty *conf.CasesFile,
	format string,
	workers map[string]*worker.Worker,
	rep *report.Report,
	opts Options,
) error {
	sub := make(map[string]*worker.Worker, len(workers))
	for lang, w := range workers {
		var unsupported *worker.UnsupportedKindsError
		err := w.Bind(ctx, ty.Root, ty.Name, format, opts.TimeoutSec, opts.Audit)
		switch {
		case err == nil:
			sub[lang] = w
		case errors.As(err, &unsupported):
			for _, tc := range namespacedCases(ty, format) {
				for _, op := range rounds(tc, ty.OneWay[format]) {
					rep.Add(report.Result{TestID: tc.Name, Language: lang, Operation: op,
						Status: report.StatusSkip, Detail: err.Error(), Kinds: unsupported.Kinds})
				}
			}
		case errors.Is(err, worker.ErrTypeNotSupported):
			markType(rep, lang, ty, format, report.StatusSkip, err.Error())
		default:
			// A crash, timeout or malformed bind response. Reporting it as SKIP
			// would hide a dead worker behind a zero exit code.
			markType(rep, lang, ty, format, report.StatusError, err.Error())
		}
	}
	if sub[set.ReferenceLanguage] == nil {
		for lang := range workers {
			if _, ok := sub[lang]; ok {
				markType(rep, lang, ty, format, report.StatusSkip, SkipRefUnsupported)
			}
		}
		return nil
	}

	cf := &conf.CasesFile{
		Name:              ty.Name,
		Formats:           []string{format},
		ReferenceLanguage: set.ReferenceLanguage,
		Root:              ty.Root,
		Cases:             namespacedCases(ty, format),
	}
	if err := Run(ctx, cf, sub, rep, opts); err != nil {
		return fmt.Errorf("type %s (%s): %w", ty.Name, format, err)
	}
	return nil
}

// namespacedCases returns the cases that run in format, each id prefixed with
// the type and format for global uniqueness.
func namespacedCases(ty *conf.CasesFile, format string) []conf.TestCase {
	var out []conf.TestCase
	for _, tc := range ty.Cases {
		if tc.RunsIn(format) {
			tc.Name = conf.TestIDFmt(ty.Name, format, tc.Name)
			out = append(out, tc)
		}
	}
	return out
}

// markType records one status for every round of every case of a (type,
// format) for one language.
func markType(rep *report.Report, lang string, ty *conf.CasesFile, format string, status report.Status, reason string) {
	for _, tc := range namespacedCases(ty, format) {
		addRounds(rep, tc, ty.OneWay[format], lang, status, reason)
	}
}

// rounds are the operations a case runs: a case that rejects bytes is only
// decoded, and a case in a one-way format only encoded.
func rounds(tc conf.TestCase, oneWay bool) []string {
	switch {
	case tc.Rejecting():
		return []string{report.OpDeserialize}
	case oneWay:
		return []string{report.OpSerialize}
	}
	return []string{report.OpSerialize, report.OpDeserialize}
}

// addRounds records one status for every round of a namespaced case.
func addRounds(rep *report.Report, tc conf.TestCase, oneWay bool, lang string, status report.Status, detail string) {
	for _, op := range rounds(tc, oneWay) {
		rep.Add(report.Result{TestID: tc.Name, Language: lang, Operation: op, Status: status, Detail: detail})
	}
}

// Run executes all test rounds and populates rep.
func Run(
	ctx context.Context,
	cases *conf.CasesFile,
	workers map[string]*worker.Worker,
	rep *report.Report,
	opts Options,
) error {
	if opts.Oracle != conf.OracleBytes && opts.Oracle != conf.OracleSemantic {
		return fmt.Errorf("unknown oracle %q (oracles: %s, %s)", opts.Oracle, conf.OracleBytes, conf.OracleSemantic)
	}
	r := &runner{
		workers: workers,
		rep:     rep,
		opts:    opts,
		refLang: cases.ReferenceLanguage,
	}
	r.root = cases.Root
	r.record = cases.Root.Base == kind.Struct
	r.fieldNames = make([]string, len(cases.Root.Fields))
	r.floatFields = make(map[string]bool)
	for i, f := range cases.Root.Fields {
		r.fieldNames[i] = f.Name
		if f.Type.Base == kind.Float32 || f.Type.Base == kind.Float64 {
			r.floatFields[f.Name] = true
		}
	}
	allLangs := OrderedLangs(workers, r.refLang)

	var firstErr error
	for _, tc := range cases.Cases {
		langs := withoutCaseGaps(rep, tc, opts.OneWay, allLangs, opts.Gaps)
		_, format, _ := conf.ParseTestID(tc.Name)
		if tc.Rejecting() {
			c := &caseRun{runner: r, testID: tc.Name, langs: langs, source: tc.Source}
			if err := c.reject(ctx, tc.Rejects[format]); err != nil {
				return err
			}
			continue
		}
		encoded, err := encodeCase(tc, cases.Root)
		if err != nil {
			err = fmt.Errorf("test case %s: %w", tc.Name, err)
			if firstErr == nil {
				firstErr = err
			}
			for _, lang := range langs {
				addRounds(rep, tc, opts.OneWay, lang, report.StatusError, err.Error())
			}
			continue
		}
		c := &caseRun{runner: r, testID: tc.Name, encoded: encoded, langs: langs, want: tc.Expects[format],
			source: tc.Source}
		if err := c.run(ctx); err != nil {
			return err
		}
	}
	if opts.Malformed > 0 && !opts.OneWay {
		if len(cases.Formats) != 1 {
			return fmt.Errorf("probing %s needs the one format its cases run in, got %v", cases.Name, cases.Formats)
		}
		if err := r.probe(ctx, cases.Name, cases.Formats[0], allLangs); err != nil {
			return err
		}
	}
	return firstErr
}

// runner holds what every case of one (type, format) shares.
type runner struct {
	workers map[string]*worker.Worker
	rep     *report.Report
	opts    Options
	refLang string
	// record is whether the type under test is a record, compared field by
	// field. fieldNames orders that comparison. floatFields carry their value as
	// IEEE-754 hex on the wire, where DataDiff treats any two NaN encodings as
	// equal (see cmp.DataDiff).
	root        conf.FieldType
	record      bool
	fieldNames  []string
	floatFields map[string]bool
	// bases are the bytes every worker decoded for each case, kept when
	// Options.Malformed asks for probes of them.
	bases []mutate.Base
}

func (r *runner) dataDiff(expected, got any) string {
	expected, got = canonical(expected, r.root), canonical(got, r.root)
	if !r.record {
		return cmp.ValueDiff(expected, got)
	}
	fields, ok := got.(map[string]any)
	if !ok {
		return fmt.Sprintf("  expected a record, got %v", got)
	}
	return cmp.DataDiff(expected.(map[string]any), fields, r.fieldNames, r.floatFields)
}

// caseRun is one case's rounds across the languages that run it.
type caseRun struct {
	*runner
	testID  string
	encoded any
	langs   []string
	// want is the case's own bytes for this format, or nil. They replace the
	// reference's bytes as the input every worker decodes and, under the bytes
	// oracle, as the output every worker, the reference included, must match.
	want *idl.CaseBytes
	// source is a generated case as a suite would write it, shown with each of
	// its failures so that it can be kept.
	source string
}

// judgesReference reports whether the reference's serialize output is judged
// against something, rather than passing whenever it answers OK.
func (c *caseRun) judgesReference() bool {
	return c.want != nil && c.opts.Oracle == conf.OracleBytes
}

func (c *caseRun) add(lang, op string, status report.Status, detail string) {
	// A known failure declared for a kind of generated case expects some of
	// its cases to fail, not each: CheckKnownFailures settles it once.
	_, _, name := conf.ParseTestID(c.testID)
	if _, generated := conf.Generated(name); generated && status == report.StatusXPass {
		status, detail = report.StatusPass, ""
	}
	if c.source != "" && (status == report.StatusFail || status == report.StatusError) {
		detail += "\n  to keep this case, add it to the suite's test block:\n" + indent(c.source, "    ")
	}
	c.rep.Add(report.Result{TestID: c.testID, Language: lang, Operation: op, Status: status, Detail: detail})
}

func (c *caseRun) run(ctx context.Context) error {
	hexes, err := c.serialize(ctx)
	if err != nil {
		return err
	}
	c.judgeSerialized(ctx, hexes)
	if c.opts.OneWay {
		return nil
	}
	input, ok := hexes[c.refLang]
	if c.want != nil {
		input, ok = hex.EncodeToString(c.want.Bytes), true
	}
	if !ok {
		c.skipDeserialize()
		return nil
	}
	if c.opts.Malformed > 0 {
		b, err := hex.DecodeString(input)
		if err != nil {
			return fmt.Errorf("%s: the reference's bytes: %w", c.testID, err)
		}
		_, _, name := conf.ParseTestID(c.testID)
		c.bases = append(c.bases, mutate.Base{Case: name, Bytes: b})
	}
	if err := c.deserialize(ctx, input); err != nil {
		return err
	}
	if c.opts.FullMatrix {
		return c.matrix(ctx, hexes)
	}
	return nil
}

// serialize asks every worker to serialize the case and returns the bytes of
// each that answered OK. It records every result it can already settle: the
// reference's, and any worker that did not answer OK. The rest are settled by
// judgeSerialized, which needs the reference's bytes.
func (c *caseRun) serialize(ctx context.Context) (map[string]string, error) {
	hexes := make(map[string]string, len(c.langs))
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	for _, lang := range c.langs {
		g.Go(func() error {
			resp, err := c.workers[lang].Send(gctx, proto.NewSerializeRequest(c.testID, c.encoded), c.opts.TimeoutSec)
			if gctx.Err() != nil {
				return gctx.Err()
			}
			if c.opts.Audit && err == nil && resp.Audit != nil {
				c.recordSerializeAudit(lang, resp.Audit)
			}
			if err == nil && resp.Status == proto.StatusOK {
				mu.Lock()
				hexes[lang] = resp.Hex
				mu.Unlock()
				if lang != c.refLang || c.judgesReference() {
					return nil
				}
			}
			status, detail := resolveResult(lang, c.testID, resp, err, c.opts.KnownFails)
			c.add(lang, report.OpSerialize, status, detail)
			return nil
		})
	}
	return hexes, g.Wait()
}

// judgeSerialized settles every non-reference worker that serialized OK, by the
// format's oracle. A known failure is settled here too, since only the
// comparison can say whether it held.
func (c *caseRun) judgeSerialized(ctx context.Context, hexes map[string]string) {
	if c.judgesReference() {
		c.judgeAgainstCaseBytes(hexes)
		return
	}
	refHex, refOK := hexes[c.refLang]
	for _, lang := range c.langs {
		hex, ok := hexes[lang]
		if lang == c.refLang || !ok {
			continue
		}
		if !refOK {
			c.add(lang, report.OpSerialize, report.StatusPass, "")
			continue
		}
		var diff string
		switch c.opts.Oracle {
		case conf.OracleSemantic:
			diff = c.semanticSerializeDiff(ctx, lang, hex)
		case conf.OracleBytes:
			diff = cmp.HexDiff(refHex, hex)
		}
		reason, known := knownFailure(c.opts.KnownFails, lang, c.testID)
		status, detail := verdict(diff, reason, known)
		c.add(lang, report.OpSerialize, status, detail)
	}
}

// judgeAgainstCaseBytes settles every worker that serialized OK, the reference
// included, by the case's own bytes.
func (c *caseRun) judgeAgainstCaseBytes(hexes map[string]string) {
	want := hex.EncodeToString(c.want.Bytes)
	var agreed string
	for _, lang := range c.langs {
		if h, ok := hexes[lang]; ok {
			agreed = h
		}
	}
	for _, h := range hexes {
		if h != agreed {
			agreed = ""
		}
	}
	for _, lang := range c.langs {
		h, ok := hexes[lang]
		if !ok {
			continue
		}
		diff := ""
		if d := cmp.HexDiff(want, h); d != "" {
			diff = "vs case bytes: " + c.located(h) + "\n" + d
			if agreed != "" && len(hexes) > 1 {
				diff = fmt.Sprintf("all %d workers that serialized produce these bytes, which differ from the case bytes: check the case bytes first\n%s", len(hexes), diff)
			}
		}
		reason, known := knownFailure(c.opts.KnownFails, lang, c.testID)
		status, detail := verdict(diff, reason, known)
		c.add(lang, report.OpSerialize, status, detail)
	}
}

// located names the line of the expect block where got first departs from the
// case bytes, by its comment when it has one.
func (c *caseRun) located(gotHex string) string {
	got, _ := hex.DecodeString(gotHex)
	want := c.want.Bytes
	off := min(len(want), len(got))
	for i := range off {
		if want[i] != got[i] {
			off = i
			break
		}
	}
	span, ok := c.want.SpanAt(off)
	if !ok {
		return fmt.Sprintf("%d bytes past the end of the expect block at %s", len(got)-len(want), c.want.Pos)
	}
	where := fmt.Sprintf("offset %d, in the line at %s", off, span.Pos)
	if span.Label != "" {
		where += " (" + span.Label + ")"
	}
	return where
}

// semanticSerializeDiff asks the reference worker to deserialize a candidate's
// bytes and diffs the decoded value against the expected case data, so map
// entry order and other wire freedom do not fail. A non-empty return means the
// candidate's output did not conform.
func (c *caseRun) semanticSerializeDiff(ctx context.Context, srcLang, srcHex string) string {
	req := proto.NewDeserializeRequest(fmt.Sprintf("%s/semantic-%s", c.testID, srcLang), srcHex)
	resp, err := c.workers[c.refLang].Send(ctx, req, c.opts.TimeoutSec)
	if err != nil {
		return fmt.Sprintf("reference could not deserialize %s output: %v", srcLang, err)
	}
	if resp.Status != proto.StatusOK {
		return fmt.Sprintf("reference could not deserialize %s output: %s %s", srcLang, resp.Status, resp.Error)
	}
	return c.dataDiff(c.encoded, resp.Data)
}

func (c *caseRun) skipDeserialize() {
	for _, lang := range c.langs {
		c.add(lang, report.OpDeserialize, report.StatusSkip, SkipRefSerializeFailed)
	}
}

// deserialize asks every worker to deserialize the reference's bytes and
// compares the decoded data against the case.
func (c *caseRun) deserialize(ctx context.Context, refHex string) error {
	g, gctx := errgroup.WithContext(ctx)
	for _, lang := range c.langs {
		g.Go(func() error {
			resp, err := c.workers[lang].Send(gctx, proto.NewDeserializeRequest(c.testID, refHex), c.opts.TimeoutSec)
			if gctx.Err() != nil {
				return gctx.Err()
			}
			status, detail := c.judgeDecoded(lang, resp, err)
			if status == report.StatusFail && c.want != nil {
				detail = "decoding the case bytes: " + detail
			}
			c.add(lang, report.OpDeserialize, status, detail)
			if c.opts.Audit && err == nil && resp.Audit != nil {
				c.recordDeserializeAudit(lang, resp.Audit)
			}
			return nil
		})
	}
	return g.Wait()
}

// judgeDecoded settles lang's answer to decoding the case's bytes by the value
// it decoded them to. resolveResult alone would call a known failure that
// answered OK an XPASS before anything was compared.
func (c *caseRun) judgeDecoded(lang string, resp *proto.Response, err error) (report.Status, string) {
	if err == nil && resp.Status == proto.StatusOK {
		reason, known := knownFailure(c.opts.KnownFails, lang, c.testID)
		return verdict(c.dataDiff(c.encoded, resp.Data), reason, known)
	}
	return resolveResult(lang, c.testID, resp, err, c.opts.KnownFails)
}

// reject has every worker decode bytes that every decoder must reject. The
// verdicts wait for every answer: when all the workers accept the bytes, the
// bytes themselves are the likelier mistake.
func (c *caseRun) reject(ctx context.Context, bad *idl.CaseBytes) error {
	answers, err := c.decodeAll(ctx, bad.Bytes)
	if err != nil {
		return err
	}
	accepted := 0
	for _, a := range answers {
		if a.err == nil && a.resp.Status == proto.StatusOK {
			accepted++
		}
	}
	for _, lang := range c.langs {
		a := answers[lang]
		status, detail := c.refusal(lang, a.resp, a.err, "the bytes at "+bad.Pos.String())
		if status == report.StatusFail && accepted == len(answers) && accepted > 1 {
			detail = fmt.Sprintf("all %d workers accept these bytes: check that they are malformed first\n%s", accepted, detail)
		}
		c.add(lang, report.OpDeserialize, status, detail)
	}
	return nil
}

// refusal judges one worker's answer to bytes it must reject, which what names.
// Answering ERROR is rejecting them, whatever the error says; the detail of a
// PASS keeps it, so the report shows each decoder's reason. Exiting or hanging
// instead of answering fails like accepting them does.
func (c *caseRun) refusal(lang string, resp *proto.Response, err error, what string) (report.Status, string) {
	reason, known := knownFailure(c.opts.KnownFails, lang, c.testID)
	switch {
	case errors.Is(err, worker.ErrExited):
		return verdict(fmt.Sprintf("exited instead of rejecting %s: "+
			"a decoder must return an error, not crash the worker%s", what, c.workers[lang].OutputTail()), reason, known)
	case errors.Is(err, worker.ErrTimeout):
		return verdict(fmt.Sprintf("did not answer within %ds instead of rejecting %s",
			c.opts.TimeoutSec, what), reason, known)
	case err != nil:
		return report.StatusError, err.Error()
	}
	switch resp.Status {
	case proto.StatusError:
		if known {
			return report.StatusXPass, xpassDetail(reason)
		}
		return report.StatusPass, "rejected: " + resp.Error
	case proto.StatusOK:
		data, _ := json.Marshal(resp.Data)
		return verdict(fmt.Sprintf("accepted %s, which every decoder must reject, and decoded them to %s",
			what, data), reason, known)
	case proto.StatusSkipped:
		return report.StatusSkip, resp.Reason
	}
	return report.StatusError, fmt.Sprintf("unexpected status %q", resp.Status)
}

// matrix has every worker deserialize every other worker's bytes.
func (c *caseRun) matrix(ctx context.Context, hexes map[string]string) error {
	g, gctx := errgroup.WithContext(ctx)
	for _, srcLang := range c.langs {
		for _, dstLang := range c.langs {
			pair := fmt.Sprintf("%s→%s", srcLang, dstLang)
			srcHex, ok := hexes[srcLang]
			if !ok {
				c.add(pair, report.OpMatrix, report.StatusSkip, "source serialize failed")
				continue
			}
			g.Go(func() error {
				req := proto.NewDeserializeRequest(fmt.Sprintf("%s/matrix-%s", c.testID, pair), srcHex)
				resp, err := c.workers[dstLang].Send(gctx, req, c.opts.TimeoutSec)
				if gctx.Err() != nil {
					return gctx.Err()
				}
				status, detail := c.judgeDecoded(dstLang, resp, err)
				c.add(pair, report.OpMatrix, status, detail)
				return nil
			})
		}
	}
	return g.Wait()
}

func (c *caseRun) recordSerializeAudit(lang string, a *proto.AuditReport) {
	if len(a.Mutations) > 0 {
		c.warn(lang, report.OpAuditMutation, "mutated fields: "+strings.Join(a.Mutations, ", "))
	}
	switch {
	case a.StableError != "":
		c.warn(lang, report.OpAuditStability, "serializer failed on repeat call: "+a.StableError)
	case a.Stable != nil && !*a.Stable:
		c.warn(lang, report.OpAuditStability, "serializer produced different output on repeat call")
	}
	if len(a.OutputZeroCopyFields) > 0 {
		c.warn(lang, report.OpAuditOutputZeroCopy,
			"output aliases model fields: "+strings.Join(a.OutputZeroCopyFields, ", "))
	}
}

func (c *caseRun) recordDeserializeAudit(lang string, a *proto.AuditReport) {
	if len(a.ZeroCopyFields) > 0 {
		c.warn(lang, report.OpAuditZeroCopy, "zero-copy fields: "+strings.Join(a.ZeroCopyFields, ", "))
	}
	if a.InputMutated {
		c.warn(lang, report.OpAuditInputMut, "deserializer modified input buffer")
	}
	switch {
	case a.DeserStableError != "":
		c.warn(lang, report.OpAuditDeserStability, "deserializer failed on repeat call: "+a.DeserStableError)
	case a.DeserStable != nil && !*a.DeserStable:
		c.warn(lang, report.OpAuditDeserStability, "deserializer produced different result on repeat call")
	}
}

func (c *caseRun) warn(lang, op, detail string) {
	c.add(lang, op, report.StatusWarn, detail)
}

// withoutCaseGaps records GAP for every language that declared this case a gap
// and returns the languages that run it. The reference can declare no gaps
// (conf.CheckReference), so it is always among them.
func withoutCaseGaps(rep *report.Report, tc conf.TestCase, oneWay bool, langs []string, gaps map[string]conf.Gaps) []string {
	typeName, _, caseName := conf.ParseTestID(tc.Name)
	active := make([]string, 0, len(langs))
	for _, lang := range langs {
		reason, ok := gaps[lang].CaseReason(typeName, caseName)
		if !ok {
			active = append(active, lang)
			continue
		}
		addRounds(rep, tc, oneWay, lang, report.StatusGap, reason)
	}
	return active
}

// verdict turns one comparison outcome into a status, honouring known failures.
// diff is empty when the bytes (or decoded data) matched.
//
// A known failure can only be settled here, after the comparison: the response
// status alone would report a byte mismatch as OK.
func verdict(diff, reason string, known bool) (report.Status, string) {
	switch {
	case diff != "" && known:
		return report.StatusXFail, reason
	case diff != "":
		return report.StatusFail, diff
	case known:
		return report.StatusXPass, xpassDetail(reason)
	default:
		return report.StatusPass, ""
	}
}

// knownFailure returns why lang is expected to fail testID: declared for the
// test itself or, for a case the run generated, for every case of its kind.
func knownFailure(known map[string]map[string]string, lang, testID string) (string, bool) {
	if reason, ok := known[lang][testID]; ok {
		return reason, true
	}
	typeName, format, name := conf.ParseTestID(testID)
	prefix, ok := conf.Generated(name)
	if !ok {
		return "", false
	}
	reason, ok := known[lang][conf.TestIDFmt(typeName, format, strings.TrimSuffix(prefix, "_"))]
	return reason, ok
}

func xpassDetail(reason string) string {
	return fmt.Sprintf("expected to fail (%s) but passed", reason)
}

func resolveResult(
	lang, testID string,
	resp *proto.Response,
	err error,
	knownFails map[string]map[string]string,
) (report.Status, string) {
	if err != nil {
		return report.StatusError, err.Error()
	}

	switch resp.Status {
	case proto.StatusOK:
		// The reference worker has nothing to compare against, so its verdict is
		// settled here; every other worker is judged by verdict() afterwards.
		if reason, ok := knownFailure(knownFails, lang, testID); ok {
			return report.StatusXPass, xpassDetail(reason)
		}
		return report.StatusPass, ""
	case proto.StatusSkipped:
		return report.StatusSkip, resp.Reason
	case proto.StatusError:
		if reason, ok := knownFailure(knownFails, lang, testID); ok {
			return report.StatusXFail, reason
		}
		return report.StatusFail, fmt.Sprintf("Status: %s\nError: %q", resp.Status, resp.Error)
	default:
		return report.StatusError, fmt.Sprintf("unexpected status %q", resp.Status)
	}
}

// encodeCase encodes a case's data to wire form, then normalizes it through a
// JSON round-trip so comparisons against worker responses (which arrive via
// json.Unmarshal → map[string]any) use identical Go types on both sides.
func encodeCase(tc conf.TestCase, root conf.FieldType) (any, error) {
	encoded, err := proto.EncodeData(tc.Data, root)
	if err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	b, err := json.Marshal(encoded)
	if err != nil {
		return nil, fmt.Errorf("normalize: %w", err)
	}
	var normalized any
	if err := json.Unmarshal(b, &normalized); err != nil {
		return nil, fmt.Errorf("normalize: %w", err)
	}
	return normalized, nil
}

// OrderedLangs returns the worker languages with refLang first and the rest
// sorted alphabetically, so report ordering is deterministic across runs.
func OrderedLangs(workers map[string]*worker.Worker, refLang string) []string {
	langs := []string{refLang}
	for _, lang := range slices.Sorted(maps.Keys(workers)) {
		if lang != refLang {
			langs = append(langs, lang)
		}
	}
	return langs
}
