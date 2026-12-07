// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
	"github.com/chengxilo/serify/internal/worker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stub builds a shell worker that answers ping, then handles every other op
// with arms, a list of `case` arms over $op (with $id holding the request id).
func stub(arms string) string {
	return `#!/bin/sh
while read line; do
  op=$(echo "$line" | sed 's/.*"op":"\([^"]*\)".*/\1/')
  id=$(echo "$line" | sed 's/.*"id":"\([^"]*\)".*/\1/')
  case "$op" in
    ping) echo '{"op":"ping","protocol_version":3,"domains":{},"status":"OK"}' ;;
    exit) exit 0 ;;
` + arms + `
  esac
done
`
}

// okWorker serializes to serHex and deserializes to deserData, so a test can
// make two workers disagree on bytes while agreeing on the decoded value.
// deserData must already carry shell-escaped quotes (e.g. `{\"x\":1}`).
func okWorker(serHex, deserData string) string {
	return stub(fmt.Sprintf(`    bind) echo '{"op":"bind","status":"OK"}' ;;
    serialize) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"%s\"}" ;;
    deserialize) echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":%s}" ;;`, serHex, deserData))
}

var (
	healthyWorker = okWorker("deadbeef", `{\"x\":1}`)
	hangingWorker = stub(`    bind) echo '{"op":"bind","status":"OK"}' ;;
    *) sleep 60 ;;`)
	// A healthy worker that declares it does not implement the type. It still
	// answers ping: startup names no type, so there is nothing to skip.
	skippingWorker = stub(`    bind) echo '{"op":"bind","status":"SKIPPED","reason":"type not registered"}' ;;`)
	// Answers the startup ping, then dies on the per-type bind: the shape of a
	// worker that crashes partway through a run.
	dyingWorker = stub(`    bind) exit 1 ;;`)
)

func startStubWorker(t *testing.T, lang, script string, timeout time.Duration) *worker.Worker {
	t.Helper()
	w, err := worker.Start(context.Background(), worker.StartInfo{Dir: t.TempDir(), RunCmd: testutil.StubCommand(t, script),
		Language: lang, StartupTimeout: 5 * time.Second, Timeout: timeout})
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Stop() })
	return w
}

func testRoot() conf.FieldType {
	return conf.FieldType{Base: "struct", Fields: []conf.Field{{Name: "x", Type: conf.FieldType{Base: "uint32"}}}}
}

func testCasesSet() *conf.Suite {
	return &conf.Suite{
		ReferenceLanguage: "ref",
		Types: []*conf.TypeTest{{
			Name:    "thing",
			Formats: []string{"binary"},
			Oracles: map[string]string{"binary": conf.OracleBytes},
			Root:    testRoot(),
			Cases:   []conf.TestCase{{Name: "basic", Data: map[string]any{"x": 1}}},
		}},
	}
}

func newTestReport(set *conf.Suite, langs []string) *report.Report {
	return report.New(langs, set.TestIDs())
}

func TestRunSuite(t *testing.T) {
	tests := map[string]struct {
		other   string
		ref     string
		oracle  string
		timeout int
		ser     report.Status
		deser   report.Status
		success bool
	}{
		"happy path": {healthyWorker, healthyWorker, conf.OracleBytes, 5, report.StatusPass, report.StatusPass, true},
		// The hung worker is killed after the timeout; its deserialize round
		// must fail fast as a dead worker, not hang again.
		"hung worker": {hangingWorker, healthyWorker, conf.OracleBytes, 1, report.StatusError, report.StatusError, false},
		// A worker that declares it does not implement a type is not a failure:
		// the channel an honest worker uses to say "my SDK has no code for these
		// bytes" instead of hand-rolling the wire format.
		"declared skip": {skippingWorker, healthyWorker, conf.OracleBytes, 5, report.StatusSkip, report.StatusSkip, true},
		// A worker that dies during bind must not read as SKIP: that would make
		// a crashed worker produce an all-green run.
		"dead worker": {dyingWorker, healthyWorker, conf.OracleBytes, 5, report.StatusError, report.StatusError, false},
		// Different bytes that decode to the same value fail under the bytes
		// oracle and pass under the semantic one.
		"bytes oracle, byte divergence":    {okWorker("bbbb", `{\"x\":1}`), okWorker("aaaa", `{\"x\":1}`), conf.OracleBytes, 5, report.StatusFail, report.StatusPass, false},
		"semantic oracle, byte divergence": {okWorker("bbbb", `{\"x\":1}`), okWorker("aaaa", `{\"x\":1}`), conf.OracleSemantic, 5, report.StatusPass, report.StatusPass, true},
		// The reference decodes the candidate's bytes to a different value.
		"semantic oracle, value mismatch": {okWorker("bbbb", `{\"x\":1}`), okWorker("aaaa", `{\"x\":2}`), conf.OracleSemantic, 5, report.StatusFail, report.StatusPass, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			workers := map[string]*worker.Worker{
				"ref":   startStubWorker(t, "ref", tc.ref, time.Duration(tc.timeout)*time.Second),
				"other": startStubWorker(t, "other", tc.other, time.Duration(tc.timeout)*time.Second),
			}
			set := testCasesSet()
			set.Types[0].Oracles = map[string]string{"binary": tc.oracle}
			rep := newTestReport(set, []string{"ref", "other"})
			require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{}))

			got := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]
			assert.Equal(t, report.StatusPass, got["ref"][report.OpSerialize].Status, "ref serialize: %s", got["ref"][report.OpSerialize].Detail)
			assert.Equal(t, tc.ser, got["other"][report.OpSerialize].Status, "serialize: %s", got["other"][report.OpSerialize].Detail)
			assert.Equal(t, tc.deser, got["other"][report.OpDeserialize].Status, "deserialize: %s", got["other"][report.OpDeserialize].Detail)
			assert.Equal(t, tc.success, rep.Success())
		})
	}
}

// A one-way format's cases are serialized and judged by their bytes, and never
// deserialized: a worker that crashes on deserialize is never asked to.
func TestRunSuite_OneWay(t *testing.T) {
	crashOnDecode := func(serHex string) string {
		return stub(fmt.Sprintf(`    bind) echo '{"op":"bind","status":"OK"}' ;;
    serialize) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"%s\"}" ;;
    deserialize) exit 1 ;;`, serHex))
	}
	workers := map[string]*worker.Worker{
		"ref":   startStubWorker(t, "ref", crashOnDecode("deadbeef"), 5*time.Second),
		"other": startStubWorker(t, "other", crashOnDecode("deadbeee"), 5*time.Second),
	}
	set := testCasesSet()
	set.Types[0].OneWay = map[string]bool{"binary": true}
	set.Types[0].Cases[0].Expects = map[string]*idl.CaseBytes{"binary": {Bytes: []byte{0xde, 0xad, 0xbe, 0xef}}}
	rep := newTestReport(set, []string{"ref", "other"})
	require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{FullMatrix: true}))

	got := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]
	assert.Equal(t, report.StatusPass, got["ref"][report.OpSerialize].Status, got["ref"][report.OpSerialize].Detail)
	assert.Equal(t, report.StatusFail, got["other"][report.OpSerialize].Status, "judged against the case bytes")
	for _, lang := range []string{"ref", "other"} {
		assert.Equal(t, []string{report.OpSerialize}, slices.Sorted(maps.Keys(got[lang])), "%s has a serialize round only", lang)
	}
}

// A known failure that decodes to the wrong value is an XFAIL in every matrix
// cell it decodes, not an XPASS: the value is compared before the verdict.
func TestRunSuite_MatrixKnownFailure(t *testing.T) {
	workers := map[string]*worker.Worker{
		"ref":   startStubWorker(t, "ref", okWorker("aaaa", `{\"x\":1}`), 5*time.Second),
		"other": startStubWorker(t, "other", okWorker("aaaa", `{\"x\":2}`), 5*time.Second),
	}
	set := testCasesSet()
	set.KnownFails = map[string]map[string]string{"other": {"thing/binary/basic": "decodes x wrong"}}
	rep := newTestReport(set, []string{"ref", "other"})
	require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{FullMatrix: true}))

	got := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]
	for _, pair := range []string{"ref→other", "other→other"} {
		assert.Equal(t, report.StatusXFail, got[pair][report.OpMatrix].Status, "%s: %s", pair, got[pair][report.OpMatrix].Detail)
	}
	assert.Equal(t, report.StatusPass, got["other→ref"][report.OpMatrix].Status)
}

// A worker whose library lacks a kind is a skip that carries the kind, which a
// kind gap then settles.
func TestRunSuite_UnsupportedKind(t *testing.T) {
	workers := map[string]*worker.Worker{
		"ref":   startStubWorker(t, "ref", healthyWorker, 5*time.Second),
		"other": startStubWorker(t, "other", stub(`    bind) echo '{"op":"bind","status":"UNSUPPORTED","kinds":["uint32"]}' ;;`), 5*time.Second),
	}
	set := testCasesSet()
	rep := newTestReport(set, []string{"ref", "other"})
	require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{}))

	got := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]["other"]
	for _, op := range []string{report.OpSerialize, report.OpDeserialize} {
		assert.Equal(t, report.StatusSkip, got[op].Status, got[op].Detail)
		assert.Equal(t, []string{"uint32"}, got[op].Kinds)
		assert.Contains(t, got[op].Detail, "does not implement uint32")
	}
	set.Gaps = map[string]conf.Gaps{"other": {Kinds: map[string]string{"uint32": "no 32-bit integers"}}}
	CheckGaps(rep, set)
	assert.Equal(t, report.StatusGap, rep.Results[conf.TestIDFmt("thing", "binary", "basic")]["other"][report.OpSerialize].Status)
	assert.True(t, rep.Success())
}

func TestRunSuite_CancelledContextReturnsPromptly(t *testing.T) {
	workers := map[string]*worker.Worker{
		"ref": startStubWorker(t, "ref", hangingWorker, 30*time.Second),
	}
	set := testCasesSet()
	rep := newTestReport(set, []string{"ref"})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		done <- RunSuite(ctx, set, workers, rep, Options{})
	}()

	select {
	case err := <-done:
		// Bind/Send observe the cancelled context instead of waiting out the
		// 30s timeout.
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(10 * time.Second):
		t.Fatal("RunSuite did not return promptly with a cancelled context")
	}
}

// decodesOnly serializes to serHex and decodes the case's value only from the
// bytes in want, so a test can tell which bytes it was given.
func decodesOnly(serHex, want string) string {
	return stub(fmt.Sprintf(`    bind) echo '{"op":"bind","status":"OK"}' ;;
    serialize) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"%s\"}" ;;
    deserialize) case "$line" in
        *'"hex":"%s"'*) echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":{\"x\":1}}" ;;
        *) echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":{\"x\":9}}" ;;
      esac ;;`, serHex, want))
}

func TestRunSuite_CaseBytes(t *testing.T) {
	type cell struct{ ser, deser report.Status }
	tests := map[string]struct {
		ref, other string
		oracle     string
		want       string
		cells      map[string]cell
		detail     string
	}{
		// The reference is judged too: the case bytes, not its output, are what
		// every worker must produce.
		"bytes oracle, reference wrong": {
			ref: decodesOnly("bbbb", "cafe"), other: decodesOnly("cafe", "cafe"),
			oracle: conf.OracleBytes, want: "cafe",
			cells:  map[string]cell{"ref": {report.StatusFail, report.StatusPass}, "other": {report.StatusPass, report.StatusPass}},
			detail: "vs case bytes: offset 0",
		},
		"bytes oracle, every worker agrees on other bytes": {
			ref: decodesOnly("bbbb", "cafe"), other: decodesOnly("bbbb", "cafe"),
			oracle: conf.OracleBytes, want: "cafe",
			cells:  map[string]cell{"ref": {report.StatusFail, report.StatusPass}, "other": {report.StatusFail, report.StatusPass}},
			detail: "check the case bytes first",
		},
		// Under the semantic oracle the case bytes only change what is decoded.
		"semantic oracle, decodes the case bytes": {
			ref: decodesOnly("bbbb", "bbbb"), other: decodesOnly("cafe", "cafe"),
			oracle: conf.OracleSemantic, want: "cafe",
			cells:  map[string]cell{"ref": {report.StatusPass, report.StatusFail}, "other": {report.StatusFail, report.StatusPass}},
			detail: "decoding the case bytes",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			workers := map[string]*worker.Worker{
				"ref":   startStubWorker(t, "ref", tc.ref, 5*time.Second),
				"other": startStubWorker(t, "other", tc.other, 5*time.Second),
			}
			set := testCasesSet()
			set.Types[0].Oracles = map[string]string{"binary": tc.oracle}
			raw, err := hex.DecodeString(tc.want)
			require.NoError(t, err)
			set.Types[0].Cases[0].Expects = map[string]*idl.CaseBytes{"binary": {
				Format: "binary", Bytes: raw, Spans: []idl.Span{{Off: 0, Len: len(raw), Label: "x"}},
			}}
			rep := newTestReport(set, []string{"ref", "other"})
			require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{}))

			got := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]
			var details []string
			for lang, want := range tc.cells {
				ser, deser := got[lang][report.OpSerialize], got[lang][report.OpDeserialize]
				assert.Equal(t, want.ser, ser.Status, "%s serialize: %s", lang, ser.Detail)
				assert.Equal(t, want.deser, deser.Status, "%s deserialize: %s", lang, deser.Detail)
				details = append(details, ser.Detail, deser.Detail)
			}
			assert.Contains(t, strings.Join(details, "\n"), tc.detail)
		})
	}
}

// onBadBytes is a healthy worker except for the bytes 01, which its decoder
// answers with answer, a shell command.
func onBadBytes(answer string) string {
	return stub(fmt.Sprintf(`    bind) echo '{"op":"bind","status":"OK"}' ;;
    serialize) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"deadbeef\"}" ;;
    deserialize) case "$line" in
        *'"hex":"01"'*) %s ;;
        *) echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":{\"x\":1}}" ;;
      esac ;;`, answer))
}

const (
	rejects = `echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"ERROR\",\"error\":\"truncated\"}"`
	accepts = `echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":{\"x\":7}}"`
	crashes = `echo 'panic: bad length' >&2; exit 2`
	hangs   = `sleep 60`
)

func TestRunSuite_RejectCase(t *testing.T) {
	tests := map[string]struct {
		ref, other string
		timeout    int
		known      bool
		ref1, got  report.Status // the reference's verdict and the other worker's
		detail     string        // in the other worker's detail
		// next is the other worker's serialize of the case after, and its detail.
		next       report.Status
		nextDetail string
	}{
		"every worker rejects": {
			ref: onBadBytes(rejects), other: onBadBytes(rejects),
			ref1: report.StatusPass, got: report.StatusPass, detail: "rejected: truncated", next: report.StatusPass,
		},
		"a worker accepts": {
			ref: onBadBytes(rejects), other: onBadBytes(accepts),
			ref1: report.StatusPass, got: report.StatusFail,
			detail: `accepted the bytes at t.serify:3:5, which every decoder must reject, and decoded them to {"x":7}`,
			next:   report.StatusPass,
		},
		"every worker accepts": {
			ref: onBadBytes(accepts), other: onBadBytes(accepts),
			ref1: report.StatusFail, got: report.StatusFail,
			detail: "all 2 workers accept these bytes: check that they are malformed first", next: report.StatusPass,
		},
		// A crash ends the worker's run, and what it missed says why.
		"a worker crashes": {
			ref: onBadBytes(rejects), other: onBadBytes(crashes),
			ref1: report.StatusPass, got: report.StatusFail,
			detail: "exited instead of rejecting the bytes at t.serify:3:5: a decoder must return an error, " +
				"not crash the worker; its last output:\n  panic: bad length",
			next: report.StatusError, nextDetail: "worker is dead: worker exited while answering thing/binary/truncated",
		},
		"a worker hangs": {
			ref: onBadBytes(rejects), other: onBadBytes(hangs), timeout: 1,
			ref1: report.StatusPass, got: report.StatusFail, detail: "did not answer within 1s instead of rejecting",
			next: report.StatusError, nextDetail: "worker is dead: timeout after 1s while answering thing/binary/truncated",
		},
		"a known lenient decoder": {
			ref: onBadBytes(rejects), other: onBadBytes(accepts), known: true,
			ref1: report.StatusPass, got: report.StatusXFail, detail: "lenient", next: report.StatusPass,
		},
		"a known failure that rejects": {
			ref: onBadBytes(rejects), other: onBadBytes(rejects), known: true,
			ref1: report.StatusPass, got: report.StatusXPass, detail: "expected to fail (lenient) but passed", next: report.StatusPass,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			workers := map[string]*worker.Worker{
				"ref":   startStubWorker(t, "ref", tc.ref, time.Duration(cmp.Or(tc.timeout, 5))*time.Second),
				"other": startStubWorker(t, "other", tc.other, time.Duration(cmp.Or(tc.timeout, 5))*time.Second),
			}
			set := testCasesSet()
			truncated := conf.TestCase{Name: "truncated", Rejects: map[string]*idl.CaseBytes{"binary": {
				Pos: idl.Pos{File: "t.serify", Line: 3, Col: 5}, Format: "binary", Bytes: []byte{0x01},
			}}}
			set.Types[0].Cases = append([]conf.TestCase{truncated}, set.Types[0].Cases...)
			if tc.known {
				set.KnownFails = map[string]map[string]string{"other": {"thing/binary/truncated": "lenient"}}
			}
			rep := newTestReport(set, []string{"ref", "other"})
			require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{}))

			got := rep.Results[conf.TestIDFmt("thing", "binary", "truncated")]
			assert.NotContains(t, got["ref"], report.OpSerialize, "a case that rejects bytes is never serialized")
			ref, other := got["ref"][report.OpDeserialize], got["other"][report.OpDeserialize]
			assert.Equal(t, tc.ref1, ref.Status, "ref: %s", ref.Detail)
			assert.Equal(t, tc.got, other.Status, "other: %s", other.Detail)
			assert.Contains(t, other.Detail, tc.detail)

			next := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]["other"][report.OpSerialize]
			assert.Equal(t, tc.next, next.Status, "the next case: %s", next.Detail)
			assert.Contains(t, next.Detail, tc.nextDetail)
		})
	}
}
