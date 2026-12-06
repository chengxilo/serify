// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/mutate"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/worker"
)

// SkipRefProbeFailed is the cascade skip of the workers a probe cannot judge,
// because the reference gave no verdict on its bytes.
const SkipRefProbeFailed = "the reference gave no verdict on these bytes"

// probe sends every worker byte strings one change away from the bases, the
// bytes decoded for the (type, format)'s cases, and holds each to the
// reference's verdict on them: bytes it rejects every decoder must reject, and
// bytes it accepts and writes back unchanged every decoder must accept and
// decode to the same value.
func (r *runner) probe(ctx context.Context, typeName, format string, langs []string) error {
	if len(r.bases) == 0 {
		return fmt.Errorf("%s/%s: no case decoded, so --malformed has no bytes to change: "+
			"add values with --random, or leave the type out with --type", typeName, format)
	}
	plan := mutate.NewPlan(r.bases, r.opts.Malformed, r.opts.Seed, typeName+"/"+format)
	ids := make([]string, len(plan.Probes))
	for i := range plan.Probes {
		ids[i] = conf.TestIDFmt(typeName, format, fmt.Sprintf("%s%d", conf.MalformedPrefix, i+1))
	}
	r.rep.AddTestIDs(typeName, format, ids)
	if r.opts.Notes != nil {
		sampled := ""
		if plan.Tried < plan.Total {
			sampled = ", a sample: raise --malformed to try more"
		}
		if _, err := fmt.Fprintf(r.opts.Notes, "  %s/%s: %d probes from %d of the %d changes to %d encoding(s)%s\n",
			typeName, format, len(plan.Probes), plan.Tried, plan.Total, plan.Bases, sampled); err != nil {
			return err
		}
	}
	for i, p := range plan.Probes {
		c := &caseRun{runner: r, testID: ids[i], langs: langs}
		if err := c.probe(ctx, format, p); err != nil {
			return err
		}
	}
	return nil
}

type answer struct {
	resp *proto.Response
	err  error
}

// decodeAll asks every worker to deserialize b.
func (c *caseRun) decodeAll(ctx context.Context, b []byte) (map[string]answer, error) {
	answers := make(map[string]answer, len(c.langs))
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	for _, lang := range c.langs {
		g.Go(func() error {
			resp, err := c.workers[lang].Send(gctx, proto.NewDeserializeRequest(c.testID, hex.EncodeToString(b)),
				c.opts.TimeoutSec)
			if gctx.Err() != nil {
				return gctx.Err()
			}
			mu.Lock()
			answers[lang] = answer{resp, err}
			mu.Unlock()
			return nil
		})
	}
	return answers, g.Wait()
}

func (c *caseRun) probe(ctx context.Context, format string, p mutate.Probe) error {
	b := p.Bytes()
	answers, err := c.decodeAll(ctx, b)
	if err != nil {
		return err
	}
	what := p.String()
	ref := answers[c.refLang]
	switch {
	case ref.err != nil || (ref.resp.Status != proto.StatusOK && ref.resp.Status != proto.StatusError):
		status, detail := c.refusal(c.refLang, ref.resp, ref.err, what)
		c.add(c.refLang, report.OpDeserialize, status, detail)
		for _, lang := range c.others() {
			c.add(lang, report.OpDeserialize, report.StatusSkip, SkipRefProbeFailed)
		}

	case ref.resp.Status == proto.StatusError:
		c.add(c.refLang, report.OpDeserialize, report.StatusPass, "rejected: "+ref.resp.Error)
		c.source = rejectSource(c.testID, p, ref.resp.Error, format, b)
		for _, lang := range c.others() {
			a := answers[lang]
			status, detail := c.refusal(lang, a.resp, a.err, what)
			if status == report.StatusFail {
				detail += "\n  the reference rejects them: " + ref.resp.Error
			}
			c.add(lang, report.OpDeserialize, status, detail)
		}

	default:
		canonical, err := c.judgeAccepted(ctx, b, ref.resp.Data, what)
		if err != nil {
			return err
		}
		if canonical {
			lit, err := proto.Literal(ref.resp.Data, c.root)
			if err != nil {
				return fmt.Errorf("%s: the reference's value: %w", c.testID, err)
			}
			c.source = acceptSource(c.testID, p, lit, format, b)
		}
		for _, lang := range c.others() {
			c.judgeAcceptor(lang, answers[lang], ref.resp.Data, what, canonical)
		}
	}
	return nil
}

func (c *caseRun) others() []string {
	out := make([]string, 0, len(c.langs)-1)
	for _, l := range c.langs {
		if l != c.refLang {
			out = append(out, l)
		}
	}
	return out
}

// judgeAccepted settles the reference on bytes it accepted. Under the bytes
// oracle it must write the value back as the same bytes: one value with two
// encodings is a decoder that should have rejected one, and other workers that
// reject them are right to.
func (c *caseRun) judgeAccepted(ctx context.Context, b []byte, data any, what string) (bool, error) {
	if c.opts.Oracle != conf.OracleBytes {
		c.add(c.refLang, report.OpDeserialize, report.StatusPass, "")
		return true, nil
	}
	resp, err := c.workers[c.refLang].Send(ctx, proto.NewSerializeRequest(c.testID, data), c.opts.TimeoutSec)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	switch {
	case err != nil:
		c.add(c.refLang, report.OpDeserialize, report.StatusError,
			fmt.Sprintf("accepted %s, then failed writing the value back: %v", what, err))
	case resp.Status != proto.StatusOK:
		c.add(c.refLang, report.OpDeserialize, report.StatusWarn,
			fmt.Sprintf("accepted %s, then could not write the value back (%s: %s): "+
				"a decoder of a format compared by its bytes should reject them", what, resp.Status, resp.Error))
	case resp.Hex != hex.EncodeToString(b):
		c.add(c.refLang, report.OpDeserialize, report.StatusWarn,
			fmt.Sprintf("accepted %s, and writes the value back as other bytes, %s: "+
				"a decoder of a format compared by its bytes should reject them", what, resp.Hex))
	default:
		c.add(c.refLang, report.OpDeserialize, report.StatusPass, "")
		return true, nil
	}
	return false, nil
}

// judgeAcceptor holds a worker to bytes the reference accepted: it must decode
// them to the reference's value. When the reference wrote them back otherwise,
// rejecting them is right too.
func (c *caseRun) judgeAcceptor(lang string, a answer, want any, what string, canonical bool) {
	reason, known := knownFailure(c.opts.KnownFails, lang, c.testID)
	var status report.Status
	var detail string
	switch {
	case errors.Is(a.err, worker.ErrExited):
		status, detail = verdict(fmt.Sprintf("exited on %s, which the reference accepts%s",
			what, c.workers[lang].OutputTail()), reason, known)
	case errors.Is(a.err, worker.ErrTimeout):
		status, detail = verdict(fmt.Sprintf("did not answer within %ds on %s, which the reference accepts",
			c.opts.TimeoutSec, what), reason, known)
	case a.err != nil:
		status, detail = report.StatusError, a.err.Error()
	case a.resp.Status == proto.StatusSkipped:
		status, detail = report.StatusSkip, a.resp.Reason
	case a.resp.Status == proto.StatusError && !canonical:
		status, detail = report.StatusPass, "rejected: "+a.resp.Error
	case a.resp.Status == proto.StatusError:
		status, detail = verdict(fmt.Sprintf("rejected %s, which the reference accepts and writes back unchanged: %s",
			what, a.resp.Error), reason, known)
	case a.resp.Status == proto.StatusOK:
		diff := c.dataDiff(want, a.resp.Data)
		if diff != "" {
			diff = fmt.Sprintf("decoded %s, which the reference accepts, to another value:\n%s", what, diff)
		}
		status, detail = verdict(diff, reason, known)
	default:
		status, detail = report.StatusError, fmt.Sprintf("unexpected status %q", a.resp.Status)
	}
	c.add(lang, report.OpDeserialize, status, detail)
}

// rejectSource writes a probe the reference rejects as a case that rejects its
// bytes.
func rejectSource(testID string, p mutate.Probe, reason, format string, b []byte) string {
	_, _, name := conf.ParseTestID(testID)
	var s strings.Builder
	fmt.Fprintf(&s, "// %s; the reference rejects them: %s\n", p, oneLine(reason))
	fmt.Fprintf(&s, "case %s\n", name)
	writeBytes(&s, "  reject "+format, b)
	return s.String()
}

// acceptSource writes a probe the reference accepts as a case of the value it
// decodes the bytes to, pinned to those bytes.
func acceptSource(testID string, p mutate.Probe, literal, format string, b []byte) string {
	_, _, name := conf.ParseTestID(testID)
	var s strings.Builder
	fmt.Fprintf(&s, "// %s; the reference accepts them\n", p)
	fmt.Fprintf(&s, "case %s = %s\n", name, literal)
	writeBytes(&s, "  expect "+format, b)
	return s.String()
}

func writeBytes(s *strings.Builder, block string, b []byte) {
	s.WriteString(block + " {\n")
	digits := hex.EncodeToString(b)
	for len(digits) > 0 {
		line := digits[:min(64, len(digits))]
		digits = digits[len(line):]
		s.WriteString("    " + line + "\n")
	}
	s.WriteString("  }\n")
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func indent(s, prefix string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n") + "\n"
}
