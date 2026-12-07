// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/worker"
)

// probeDecoder answers serialize with 0103 for x = 3 and 0102 otherwise, and
// deserialize with arms, a list of `case` arms over $hex.
func probeDecoder(arms string) string {
	return stub(`    bind) echo '{"op":"bind","status":"OK"}' ;;
    serialize)
      case "$line" in
        *'"x":3'*) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"0103\"}" ;;
        *) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"0102\"}" ;;
      esac ;;
    deserialize)
      hex=$(echo "$line" | sed 's/.*"hex":"\([0-9a-f]*\)".*/\1/')
      ok() { echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":{\"x\":$1}}"; }
      bad() { echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"ERROR\",\"error\":\"bad bytes $hex\"}"; }
      case "$hex" in
` + arms + `
      esac ;;`)
}

var (
	// The reference accepts 0102 and 0103, which it writes back unchanged, and
	// 0100, which it writes back as 0102.
	probeRef = probeDecoder(`        0102|0100) ok 1 ;;
        0103) ok 3 ;;
        *) bad ;;`)
	lenientDecoder = probeDecoder(`        *) ok 1 ;;`)
	pickyDecoder   = probeDecoder(`        0102) ok 1 ;;
        *) bad ;;`)
)

// probeIDs returns the test ids of the run's probes, in order.
func probeIDs(t *testing.T, rep *report.Report) []string {
	t.Helper()
	var ids []string
	for _, id := range rep.TestIDs {
		if _, _, name := conf.ParseTestID(id); strings.HasPrefix(name, conf.MalformedPrefix) {
			ids = append(ids, id)
		}
	}
	require.NotEmpty(t, ids)
	return ids
}

func TestProbe(t *testing.T) {
	workers := map[string]*worker.Worker{
		"ref":     startStubWorker(t, "ref", probeRef, 5*time.Second),
		"strict":  startStubWorker(t, "strict", probeRef, 5*time.Second),
		"lenient": startStubWorker(t, "lenient", lenientDecoder, 5*time.Second),
		"picky":   startStubWorker(t, "picky", pickyDecoder, 5*time.Second),
	}
	set := testCasesSet()
	langs := OrderedLangs(workers, "ref")
	rep := newTestReport(set, langs)
	require.NoError(t, RunSuite(context.Background(), set, workers, rep,
		Options{Malformed: 1000, Seed: 1}))

	probes := probeIDs(t, rep)
	count := func(lang string, status report.Status) []report.Result {
		var out []report.Result
		for _, id := range probes {
			if r := rep.Results[id][lang][report.OpDeserialize]; r.Status == status {
				out = append(out, r)
			}
		}
		return out
	}

	assert.Len(t, count("strict", report.StatusPass), len(probes), "a decoder that agrees with the reference passes every probe")

	warns := count("ref", report.StatusWarn)
	require.Len(t, warns, 1, "the reference accepts one byte string it writes back otherwise")
	assert.Contains(t, warns[0].Detail, "writes the value back as other bytes, 0102")

	lenientFails := count("lenient", report.StatusFail)
	assert.Len(t, lenientFails, len(probes)-1, "only the bytes the reference writes back otherwise may decode to x = 1")
	var rejected, differs int
	for _, r := range lenientFails {
		switch {
		case strings.Contains(r.Detail, "which every decoder must reject"):
			rejected++
			assert.Contains(t, r.Detail, "the reference rejects them: bad bytes")
			assert.Contains(t, r.Detail, "to keep this case")
			assert.Regexp(t, `case malformed_\d+\n\s+reject binary \{\n\s+[0-9a-f]+\n\s+\}`, r.Detail)
		case strings.Contains(r.Detail, "to another value"):
			differs++
		}
	}
	assert.Equal(t, len(probes)-2, rejected)
	assert.Equal(t, 1, differs, "0103 decodes to x = 3, not 1")

	picky := count("picky", report.StatusFail)
	require.Len(t, picky, 1, "the picky decoder wrongly rejects 0103, and rightly the bytes written back otherwise")
	assert.Contains(t, picky[0].Detail, "which the reference accepts and writes back unchanged")
	assert.Regexp(t, `case malformed_\d+ = \{ x: 3 \}\n\s+expect binary \{\n\s+0103\n`, picky[0].Detail)
	assert.False(t, rep.Success())
}

// The same seed probes with the same byte strings; a format that cannot be
// read back is not probed.
func TestProbe_RepeatableAndReadBackOnly(t *testing.T) {
	run := func(seed uint64, oneWay bool) *report.Report {
		workers := map[string]*worker.Worker{"ref": startStubWorker(t, "ref", probeRef, 5*time.Second)}
		set := testCasesSet()
		set.Types[0].OneWay = map[string]bool{"binary": oneWay}
		rep := newTestReport(set, []string{"ref"})
		require.NoError(t, RunSuite(context.Background(), set, workers, rep,
			Options{Malformed: 5, Seed: seed}))
		return rep
	}
	details := func(rep *report.Report) []string {
		var out []string
		for _, id := range rep.TestIDs {
			out = append(out, id+" "+rep.Results[id]["ref"][report.OpDeserialize].Detail)
		}
		return out
	}
	first := run(3, false)
	assert.Len(t, first.TestIDs, 1+5)
	assert.Equal(t, details(first), details(run(3, false)))
	assert.Len(t, run(3, true).TestIDs, 1)
}

// A known failure declared for the malformed kind covers every probe a worker
// fails; one that no probe needed is a single XPASS, not one per probe.
func TestProbe_KnownFailureOfTheKind(t *testing.T) {
	workers := map[string]*worker.Worker{
		"ref":     startStubWorker(t, "ref", probeRef, 5*time.Second),
		"strict":  startStubWorker(t, "strict", probeRef, 5*time.Second),
		"lenient": startStubWorker(t, "lenient", lenientDecoder, 5*time.Second),
	}
	set := testCasesSet()
	langs := OrderedLangs(workers, "ref")
	rep := newTestReport(set, langs)
	set.KnownFails = map[string]map[string]string{
		"strict":  {"thing/binary/malformed": "was lenient once"},
		"lenient": {"thing/binary/malformed": "accepts anything"},
	}
	require.NoError(t, RunSuite(context.Background(), set, workers, rep,
		Options{Malformed: 1000, Seed: 1}))
	CheckKnownFailures(rep, set)

	statuses := map[string]map[report.Status]int{}
	for _, id := range probeIDs(t, rep) {
		for _, lang := range []string{"strict", "lenient"} {
			if statuses[lang] == nil {
				statuses[lang] = map[report.Status]int{}
			}
			statuses[lang][rep.Results[id][lang][report.OpDeserialize].Status]++
		}
	}
	assert.Equal(t, []report.Status{report.StatusPass}, slices.Collect(maps.Keys(statuses["strict"])))
	assert.Equal(t, 1, statuses["lenient"][report.StatusPass], "the bytes the reference writes back otherwise")
	assert.Positive(t, statuses["lenient"][report.StatusXFail])
	assert.Len(t, statuses["lenient"], 2)

	require.Len(t, rep.Warnings, 2, "the reference's WARN, and strict's declaration")
	xpass := rep.Warnings[1]
	assert.Equal(t, report.StatusXPass, xpass.Status)
	assert.Equal(t, "thing/binary/malformed", xpass.TestID)
	assert.Equal(t, "strict", xpass.Language)
	assert.Contains(t, xpass.Detail, "expected to fail (was lenient once) but passed, by all")
	assert.True(t, rep.Success())
}

// A worker that dies on a probe fails that probe and errors on every later one,
// while the others are judged as usual. Each worker decodes the probes in
// order, so a run of the same seed dies on the same probe.
func TestProbe_WorkerDiesOnAProbe(t *testing.T) {
	crashing := probeDecoder(`        0103) exit 3 ;;
        0102|0100) ok 1 ;;
        *) bad ;;`)
	run := func() *report.Report {
		workers := map[string]*worker.Worker{
			"ref":      startStubWorker(t, "ref", probeRef, 5*time.Second),
			"strict":   startStubWorker(t, "strict", probeRef, 5*time.Second),
			"crashing": startStubWorker(t, "crashing", crashing, 5*time.Second),
		}
		set := testCasesSet()
		rep := newTestReport(set, OrderedLangs(workers, "ref"))
		require.NoError(t, RunSuite(context.Background(), set, workers, rep,
			Options{Malformed: 1000, Seed: 1}))
		return rep
	}
	verdicts := func(rep *report.Report, lang string) []report.Result {
		var out []report.Result
		for _, id := range probeIDs(t, rep) {
			out = append(out, rep.Results[id][lang][report.OpDeserialize])
		}
		return out
	}

	rep := run()
	died := -1
	for i, r := range verdicts(rep, "crashing") {
		switch {
		case died < 0 && r.Status == report.StatusFail:
			died = i
			assert.Contains(t, r.Detail, "exited on case basic's bytes")
		case died < 0:
			assert.Equal(t, report.StatusPass, r.Status, r.Detail)
		default:
			assert.Equal(t, report.StatusError, r.Status)
			assert.Contains(t, r.Detail, "worker is dead")
		}
	}
	require.GreaterOrEqual(t, died, 0, "the crashing worker exits on 0103")
	for _, r := range verdicts(rep, "strict") {
		assert.Equal(t, report.StatusPass, r.Status, r.Detail)
	}

	status := func(rs []report.Result) []report.Status {
		var out []report.Status
		for _, r := range rs {
			out = append(out, r.Status)
		}
		return out
	}
	assert.Equal(t, status(verdicts(rep, "crashing")), status(verdicts(run(), "crashing")))
}
