// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
)

// sampleReport builds a small report: two languages, one case in two formats,
// serialize + deserialize each.
func sampleReport() *Report {
	langs := []string{lang.Go, lang.Rust}
	ids := []string{"user/binary/basic", "user/json/basic"}
	r := New(langs, ids, "table")
	for _, id := range ids {
		for _, lang := range langs {
			for _, op := range []string{OpSerialize, OpDeserialize} {
				r.Add(Result{TestID: id, Language: lang, Operation: op, Status: StatusPass})
			}
		}
	}
	return r
}

// TestRecordsCSVRoundTrip verifies the canonical records survive a CSV
// write/read unchanged — i.e. the CSV is a faithful dump of the run data.
func TestRecordsCSVRoundTrip(t *testing.T) {
	recs, err := sampleReport().Records()
	require.NoError(t, err, "failed to get records from report: %v", err)
	require.Len(t, recs, 8, "expected 8 records, got %d", len(recs))

	var buf bytes.Buffer
	err = WriteCSV(&buf, recs)
	require.NoError(t, err, "WriteCSV: %v", err)
	got, err := ReadCSV(&buf)
	require.NoError(t, err, "ReadCSV: %v", err)
	assert.Equal(t, recs, got, "round-trip mismatch")
}

// TestRecordsSplitFields checks a record is split into type/format/case.
func TestRecordsSplitFields(t *testing.T) {
	recs, _ := sampleReport().Records()
	r0 := recs[0]
	assert.Equal(t, "user", r0.Type, "bad split: %+v", r0)
	assert.Equal(t, "binary", r0.Format, "bad split: %+v", r0)
	assert.Equal(t, "basic", r0.Case, "bad split: %+v", r0)
}

// TestRenderTableFromRecords confirms the table renders from records and shows
// the case id once with both formats.
func TestRenderTableFromRecords(t *testing.T) {
	records, _ := sampleReport().Records()
	var buf bytes.Buffer
	err := RenderTable(&buf, records)
	require.NoError(t, err, "RenderTable: %v", err)
	out := buf.String()
	for _, want := range []string{"case id", "format", "operation", "user/basic", "binary", "json"} {
		assert.Contains(t, out, want, "table missing %q\n%s", want, out)
	}
}

// A case that rejects bytes has only a deserialize round, so the table gives it
// one row and JUnit asks for no serialize result.
func TestRejectCaseHasOneRound(t *testing.T) {
	r := New([]string{lang.Go}, []string{"user/binary/basic", "user/binary/truncated"}, "junit")
	for _, op := range []string{OpSerialize, OpDeserialize} {
		r.Add(Result{TestID: "user/binary/basic", Language: lang.Go, Operation: op, Status: StatusPass})
	}
	r.Add(Result{TestID: "user/binary/truncated", Language: lang.Go, Operation: OpDeserialize, Status: StatusPass})
	assert.Equal(t, []string{OpSerialize, OpDeserialize}, r.rounds("user/binary/basic"))
	assert.Equal(t, []string{OpDeserialize}, r.rounds("user/binary/truncated"))

	recs, err := r.Records()
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, RenderTable(&buf, recs))
	var serialize, deserialize int
	for _, line := range strings.Split(buf.String(), "\n") {
		switch {
		case strings.Contains(line, " deserialize "):
			deserialize++
		case strings.Contains(line, " serialize "):
			serialize++
		}
	}
	assert.Equal(t, 1, serialize, buf.String())
	assert.Equal(t, 2, deserialize, buf.String())
}

// TestUnimplementedTypes pins the detection of a type that no worker
// implements. Such a type produces a column of SKIP, which in the grid reads
// exactly like a healthy run: the suite reports exit 0 having compared nothing
// about it at all.
func TestUnimplementedTypes(t *testing.T) {
	r := New([]string{lang.Go, lang.Rust}, nil, "table")

	// ledger: implemented by go, skipped by rust — a normal partial suite.
	r.Add(Result{TestID: "ledger/binary/deposit", Language: lang.Go, Operation: OpSerialize, Status: StatusPass})
	r.Add(Result{TestID: "ledger/binary/deposit", Language: lang.Rust, Operation: OpSerialize, Status: StatusSkip})

	// telemetry: skipped by everyone.
	r.Add(Result{TestID: "telemetry/binary/nominal", Language: lang.Go, Operation: OpSerialize, Status: StatusSkip})
	r.Add(Result{TestID: "telemetry/binary/nominal", Language: lang.Rust, Operation: OpSerialize, Status: StatusSkip})

	// order: skipped by everyone too, so the result must be name-ordered.
	r.Add(Result{TestID: "order/binary/paid", Language: lang.Go, Operation: OpSerialize, Status: StatusSkip})

	got := r.unimplementedTypes()
	want := []string{"order", "telemetry"}
	require.Equal(t, want, got, "got %v, want %v", got, want)
}

// A type with a FAIL is implemented — it ran and disagreed, which is the
// opposite of untested.
func TestUnimplementedTypes_FailureCounts(t *testing.T) {
	r := New([]string{lang.Go}, nil, "table")
	r.Add(Result{TestID: "wrong/binary/x", Language: lang.Go, Operation: OpSerialize, Status: StatusFail})
	got := r.unimplementedTypes()
	assert.Empty(t, got, "a failing type is implemented, got %v", got)
}

func TestReadCSV_RejectsUnknownStatus(t *testing.T) {
	csv := "test_id,type,format,case,language,operation,status,detail\n" +
		"user/binary/basic,user,binary,basic,go,serialize,MAYBE,\n"
	_, err := ReadCSV(bytes.NewBufferString(csv))
	require.ErrorContains(t, err, `unknown status "MAYBE"`)
}

// A run's generated cases share a row per kind and format, whose cells show the
// worst status among them, and the ids added as a run goes sit with their type
// and format.
func TestGeneratedCasesShareARow(t *testing.T) {
	r := New([]string{lang.Go}, []string{"user/binary/basic", "user/binary/random_1", "user/binary/random_2",
		"zone/binary/basic"}, "table")
	r.AddTestIDs("user", "binary", []string{"user/binary/malformed_1", "user/binary/malformed_2"})
	assert.Equal(t, []string{"user/binary/basic", "user/binary/random_1", "user/binary/random_2",
		"user/binary/malformed_1", "user/binary/malformed_2", "zone/binary/basic"}, r.TestIDs)
	for _, id := range r.TestIDs {
		status := StatusPass
		if id == "user/binary/random_2" {
			status = StatusFail
		}
		r.Add(Result{TestID: id, Language: lang.Go, Operation: OpDeserialize, Status: status})
	}
	recs, err := r.Records()
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, RenderTable(&buf, recs))
	out := buf.String()
	assert.Regexp(t, `user/random_\* \(2\)\s+│ binary\s+│ deserialize\s+│\s+\S*FAIL`, out)
	assert.Regexp(t, `user/malformed_\* \(2\)\s+│ binary\s+│ deserialize\s+│\s+\S*PASS`, out)
	assert.NotContains(t, out, "random_1")
}
