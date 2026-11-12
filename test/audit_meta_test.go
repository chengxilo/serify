// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Meta-test: drive deliberately-broken audit workers through the real `serify`
// CLI with --audit and assert it reports the expected warnings. Each format
// injects a different unsafe behaviour:
//
//	clean            – correct round-trip (no warnings)
//	mutating         – serializer mutates input struct → audit-mutation WARN
//	value-mutating   – value receiver mutates shared payload backing (Go only)
//	zero-copy        – deserializer aliases input buffer → audit-zero-copy WARN
//	list-zero-copy   – deserializer aliases tags via unsafe string
//	unstable         – serializer appends counter → audit-stability WARN
//	deser-unstable   – deserializer produces different result on repeat
//	input-mutating   – deserializer modifies input buffer
//	output-zero-copy – serializer returns buffer aliasing model fields
//
// Warnings do NOT cause a non-zero exit — the CLI must exit 0.
//
// All nine workers are driven, and every language is asserted independently
// so a failure in one library cannot mask another.
//
// The `audit_model` type is the same idea one layer up: the same faults over
// the same byte layout, registered through each binding's **model** path rather
// than at the FieldMap boundary. See auditModelWarnings below and "Audit on the
// model path" in AGENTS.md.

package test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/testutil"
)

// auditGaps lists, per format, the languages that could commit the fault but
// whose library cannot express it yet. Each is declared, with its reason, in
// a gaps block in test/cases/audit/cases/.serify, and reads GAP.
var auditGaps = map[string][]string{
	"zero-copy":        {lang.CSharp, lang.Java, lang.Python},
	"output-zero-copy": {lang.CSharp, lang.Java},
}

// auditSkipped lists, per format, the languages that cannot commit the fault
// at all: an Elixir term is immutable, a PHP string is a value, and a decoded
// string is a copy in Node, Java, C# and Python. Their workers do not register
// the format, and since every format here is a `fault: true` format, that
// skip needs no declaration.
var auditSkipped = map[string][]string{
	"value-mutating":   {lang.Elixir, lang.PHP},
	"zero-copy":        {lang.Elixir, lang.PHP},
	"list-zero-copy":   {lang.CSharp, lang.Elixir, lang.Java, lang.Node, lang.PHP, lang.Python},
	"output-zero-copy": {lang.Elixir, lang.PHP},
}

// auditWarnings is the expected warning grid: per (format, audit op), the
// languages whose worker must raise it. A language that registers the format
// but is absent from warn must produce no row for that op — its runtime forbids
// the unsafe behaviour outright, so the check correctly stays silent. Those
// carry a `why`, because a silent check and a broken check look identical from
// the outside and the difference is worth writing down.
var auditWarnings = []struct {
	format string
	op     string
	detail string
	warn   []string
	why    string
}{
	{
		format: "mutating",
		op:     report.OpAuditMutation,
		detail: "mutated fields: value",
		warn:   []string{lang.Go, lang.Cpp, lang.CSharp, lang.Java, lang.Node, lang.PHP, lang.Python, lang.Rust},
		why:    "elixir: every BEAM term is immutable, so a serializer cannot mutate the model it was handed",
	},
	{
		// Mutating the model also changes what the second serialize call sees.
		// Go's worker marshals before mutating, so its repeat call is unaffected.
		format: "mutating",
		op:     report.OpAuditStability,
		detail: "serializer produced different output on repeat call",
		warn:   []string{lang.Cpp, lang.CSharp, lang.Java, lang.Node, lang.PHP, lang.Python, lang.Rust},
		why:    "go: marshals before mutating; elixir: cannot mutate at all",
	},
	{
		// The payload's bytes edited in place rather than a field reassigned:
		// caught only if the snapshot taken before the call copies them. Go
		// does it through a value receiver, Rust and Python through a model
		// that opts in to a mutable buffer, the rest by writing into the array
		// the FieldMap hands back.
		format: "value-mutating",
		op:     report.OpAuditMutation,
		detail: "mutated fields: payload",
		warn:   []string{lang.Go, lang.Rust, lang.Python, lang.Node, lang.Cpp, lang.CSharp, lang.Java},
	},
	{
		format: "value-mutating",
		op:     report.OpAuditStability,
		detail: "serializer produced different output on repeat call",
		warn:   []string{lang.Go, lang.Node, lang.Cpp, lang.CSharp, lang.Java},
		why: "rust, python: the model owns a copy of the payload, rebuilt from the untouched " +
			"FieldMap for the repeat call",
	},
	{
		format: "zero-copy",
		op:     report.OpAuditZeroCopy,
		detail: "zero-copy fields: payload",
		warn:   []string{lang.Go, lang.Rust, lang.Node, lang.Cpp},
	},
	{
		format: "list-zero-copy",
		op:     report.OpAuditZeroCopy,
		detail: "zero-copy fields: tags",
		warn:   []string{lang.Go, lang.Rust, lang.Cpp},
	},
	{
		format: "unstable",
		op:     report.OpAuditStability,
		detail: "serializer produced different output on repeat call",
		warn:   lang.All,
	},
	{
		format: "input-mutating",
		op:     report.OpAuditInputMut,
		detail: "deserializer modified input buffer",
		warn:   []string{lang.Go, lang.Rust, lang.Cpp, lang.CSharp, lang.Java, lang.Node},
		why: "elixir (immutable binaries), php (copy-on-write strings) and python (immutable bytes) " +
			"hand the deserializer a value it cannot write through, so it mutates a private copy",
	},
	{
		format: "output-zero-copy",
		op:     report.OpAuditOutputZeroCopy,
		detail: "output aliases model fields: payload",
		warn:   []string{lang.Go, lang.Rust, lang.Python, lang.Node, lang.Cpp},
	},
	{
		format: "deser-unstable",
		op:     report.OpAuditDeserStability,
		detail: "deserializer produced different result on repeat call",
		warn:   lang.All,
	},
}

// auditModelGaps and auditModelSkipped are the twins for the `audit_model`
// type: only Go, Rust, Node and C++ can hand back a model that views the input
// buffer instead of copying it.
var auditModelGaps = map[string][]string{
	"zero-copy": {lang.CSharp, lang.Java, lang.Python},
}

var auditModelSkipped = map[string][]string{
	"zero-copy":      {lang.Elixir, lang.PHP},
	"value-mutating": {lang.Elixir},
}

// auditModelWarnings is the expected grid for the model path. Every binding
// retains the model instance a call used and re-derives the FieldMap at each
// probe point; one that regresses to a pure conversion goes silent here and the
// `warn` assertion fails. `why` covers a language whose silence is legitimate,
// exactly as it does for auditWarnings.
var auditModelWarnings = []struct {
	format string
	op     string
	detail string
	warn   []string
	why    string
}{
	{
		// The subject: a serializer that scribbles on the object it was handed.
		format: "mutating",
		op:     report.OpAuditMutation,
		detail: "mutated fields: value",
		// Rust writes through a `Cell` in its model: a serializer holding `&M`
		// can mutate it only where the type opts in to interior mutability.
		warn: []string{
			lang.Cpp, lang.CSharp, lang.Go, lang.Java,
			lang.Node, lang.PHP, lang.Python, lang.Rust,
		},
		why: "elixir: every BEAM term is immutable, so a serializer cannot mutate the struct it was handed — its silence is about the runtime, not about audit",
	},
	{
		// The positive control: this fault is visible in the returned bytes, so
		// it does not depend on the model surviving the call. Every language
		// reporting it is what makes a silence elsewhere meaningful.
		format: "unstable",
		op:     report.OpAuditStability,
		detail: "serializer produced different output on repeat call",
		warn:   lang.All,
	},
	{
		// The deserialize half: a model that views the input buffer rather than
		// copying it. Node's model holds a `subarray`, C++'s a BytesView.
		// Node's went unreported until the probe was encoded before the buffer
		// was restored.
		format: "zero-copy",
		op:     report.OpAuditZeroCopy,
		detail: "zero-copy fields: payload",
		warn:   []string{lang.Go, lang.Rust, lang.Node, lang.Cpp},
	},
	{
		// The payload edited in place through the model. Python, Node, Java and
		// C# once kept a baseline that shared the model's arrays, so it changed
		// with the model and the edit went unreported.
		format: "value-mutating",
		op:     report.OpAuditMutation,
		detail: "mutated fields: payload",
		warn: []string{
			lang.Cpp, lang.CSharp, lang.Go, lang.Java,
			lang.Node, lang.PHP, lang.Python, lang.Rust,
		},
		why: "elixir: every BEAM term is immutable",
	},
}

func TestAuditWarningsAreReported(t *testing.T) {
	requireWorkers(t, audit.langs...)

	csv := filepath.Join(t.TempDir(), "out.csv")
	out, code := testutil.RunSerify(t, audit.runArgs(lang.Go, audit.CasePath(), "--csv", csv, "--audit")...)

	require.Equal(t, 0, code, "serify exit = %d, want 0 (audit warnings are advisory)\n%s", code, out)

	grid := readResultGrid(t, csv)

	// Control group: the clean format must be silent in every language.
	for _, lang := range audit.langs {
		assertNoAuditRow(t, grid, "audit/clean/basic", lang)
	}

	// A declined format reads GAP when declared, SKIP when the language cannot
	// commit the fault, and carries no audit rows either way.
	assertDeclined(t, grid, "audit", auditGaps, report.StatusGap)
	assertDeclined(t, grid, "audit", auditSkipped, report.StatusSkip)

	for _, exp := range auditWarnings {
		id := "audit/" + exp.format + "/basic"
		for _, lang := range audit.langs {
			switch {
			case slices.Contains(exp.warn, lang):
				testutil.AssertCell(t, grid, id, lang, exp.op, report.StatusWarn, ptr(exp.detail))
			case slices.Contains(auditGaps[exp.format], lang), slices.Contains(auditSkipped[exp.format], lang):
				// Already asserted above.
			default:
				assertNoAuditOp(t, grid, id, lang, exp.op, exp.why)
			}
		}
	}

	// The same grid one layer up, on the model path.
	t.Run("model path", func(t *testing.T) {
		// Control group: a model worker that does nothing wrong is silent.
		for _, lang := range audit.langs {
			assertNoAuditRow(t, grid, "audit_model/clean/basic", lang)
		}

		assertDeclined(t, grid, "audit_model", auditModelGaps, report.StatusGap)
		assertDeclined(t, grid, "audit_model", auditModelSkipped, report.StatusSkip)

		for _, exp := range auditModelWarnings {
			id := "audit_model/" + exp.format + "/basic"
			for _, lang := range audit.langs {
				switch {
				case slices.Contains(exp.warn, lang):
					testutil.AssertCell(t, grid, id, lang, exp.op, report.StatusWarn, ptr(exp.detail))
				case slices.Contains(auditModelGaps[exp.format], lang),
					slices.Contains(auditModelSkipped[exp.format], lang):
					// Already asserted above.
				default:
					assertNoAuditOp(t, grid, id, lang, exp.op, exp.why)
				}
			}
		}
	})
}

// assertNoAuditOp checks that one audit op did not fire, quoting why the
// language cannot exhibit the fault so a future failure reads as a change in
// behaviour rather than an unexplained gap.
func assertNoAuditOp(t *testing.T, grid resultGrid, id, lang, op, why string) {
	t.Helper()
	if rec, ok := grid[id][lang][op]; ok {
		assert.Fail(t, "unexpected audit row",
			"[%s / %s / %s] unexpected audit row: %s %s (expected silence — %s)",
			id, lang, op, rec.Status, rec.Detail, why)
	}
}

// assertDeclined checks that each listed language reads status in both
// directions of its format, with no audit row.
func assertDeclined(t *testing.T, grid resultGrid, typ string, declined map[string][]string, status report.Status) {
	t.Helper()
	for format, langs := range declined {
		id := typ + "/" + format + "/basic"
		for _, lang := range langs {
			testutil.AssertCell(t, grid, id, lang, report.OpSerialize, status, nil)
			testutil.AssertCell(t, grid, id, lang, report.OpDeserialize, status, nil)
			assertNoAuditRow(t, grid, id, lang)
		}
	}
}

func assertNoAuditRow(t *testing.T, grid resultGrid, id, lang string) {
	t.Helper()
	auditOps := []string{
		report.OpAuditMutation, report.OpAuditZeroCopy,
		report.OpAuditStability, report.OpAuditInputMut,
		report.OpAuditOutputZeroCopy, report.OpAuditDeserStability,
	}
	byOp, ok := grid[id][lang]
	if ok {
		for _, op := range auditOps {
			if rec, exists := byOp[op]; exists {
				assert.Fail(t, "unexpected audit row",
					"[%s / %s / %s] unexpected audit row: %s %s", id, lang, op, rec.Status, rec.Detail)
			}
		}
	}
}
