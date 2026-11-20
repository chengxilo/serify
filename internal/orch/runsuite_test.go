// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/report"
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
    ping) echo '{"op":"ping","protocol_version":2,"status":"OK"}' ;;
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

func startStubWorker(t *testing.T, lang, script string) *worker.Worker {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stub.sh")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	w, err := worker.Start(context.Background(), worker.StartInfo{Dir: t.TempDir(), RunCmd: path, Language: lang}, 5)
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Stop() })
	return w
}

func testSchema() []conf.Field {
	return []conf.Field{{Name: "x", Type: conf.FieldType{Base: "uint32"}}}
}

func testCasesSet() *conf.CasesSet {
	return &conf.CasesSet{
		ReferenceLanguage: "ref",
		Types: []*conf.CasesFile{{
			Name:    "thing",
			Formats: []string{"binary"},
			Oracles: map[string]string{"binary": conf.OracleBytes},
			Schema:  testSchema(),
			Cases:   []conf.TestCase{{Name: "basic", Data: map[string]any{"x": 1}}},
		}},
	}
}

func newTestReport(set *conf.CasesSet, langs []string) *report.Report {
	return report.New(langs, set.TestIDs(), "table")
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
				"ref":   startStubWorker(t, "ref", tc.ref),
				"other": startStubWorker(t, "other", tc.other),
			}
			set := testCasesSet()
			set.Types[0].Oracles = map[string]string{"binary": tc.oracle}
			rep := newTestReport(set, []string{"ref", "other"})
			require.NoError(t, RunSuite(context.Background(), set, workers, rep, Options{TimeoutSec: tc.timeout}))

			got := rep.Results[conf.TestIDFmt("thing", "binary", "basic")]
			assert.Equal(t, report.StatusPass, got["ref"][report.OpSerialize].Status, "ref serialize: %s", got["ref"][report.OpSerialize].Detail)
			assert.Equal(t, tc.ser, got["other"][report.OpSerialize].Status, "serialize: %s", got["other"][report.OpSerialize].Detail)
			assert.Equal(t, tc.deser, got["other"][report.OpDeserialize].Status, "deserialize: %s", got["other"][report.OpDeserialize].Detail)
			assert.Equal(t, tc.success, rep.Success())
		})
	}
}

func TestRunSuite_CancelledContextReturnsPromptly(t *testing.T) {
	workers := map[string]*worker.Worker{
		"ref": startStubWorker(t, "ref", hangingWorker),
	}
	set := testCasesSet()
	rep := newTestReport(set, []string{"ref"})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		done <- RunSuite(ctx, set, workers, rep, Options{TimeoutSec: 30})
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
