// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chengxilo/serify/internal/builder"
	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/gen"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/orch"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/worker"
)

func newRunCmd() *cobra.Command {
	var opts runOpts

	cmd := &cobra.Command{
		Use:   "run <worker-dir> [<worker-dir>...]",
		Short: "Run serialization conformance tests",
		Long: `Run cross-language serialization/deserialization conformance tests.

Each worker-dir is a worker directory. The language is auto-detected from marker
files (go.mod, Cargo.toml, etc.). An optional worker.yaml can override the
default build and run commands.

The report goes to stdout in the --output format; build output and progress go
to stderr, so ` + "`--output json > results.json`" + ` holds only the JSON.

--random N adds N random values of each type to its cases, drawn from the type
and every refinement on it, and inside what each worker's library can hold. The
reference's output for them is what every other worker is held to.

--malformed N probes each type, in each format that is read back, with up to N
byte strings one change away from the bytes its cases decode from: a bit
flipped, a byte set to 00 or ff, a 4-byte word set to 0, ffffffff, the length or
one past it, the bytes cut short, a byte removed, or a 00 byte added. Bytes the
reference rejects every decoder must reject; bytes it accepts and writes back
unchanged every decoder must decode to the same value.

Neither writes a file: --seed repeats a run's cases, and each failure of one
shows it as a suite would write it, to keep. The first random value that fails
for each type, format, worker and operation is shrunk: serify looks for the
simplest value that still fails the same way, trying at most --shrink of them,
and shows it with the failure.

Examples:
  serify run --ref rust --cases examples/appdata/cases go rust
  serify run --ref rust --full-matrix --output json go rust
  serify run --ref rust --audit --csv out.csv go rust
  serify run --ref rust --random 200 --malformed 20000 --seed 7 go rust`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTests(cmd.Context(), args, opts)
		},
	}

	f := cmd.Flags()
	f.StringVar(&opts.casesFile, "cases", "cases", "Path to the suite directory: the .serify files declaring its types and tests")
	f.StringVar(&opts.refLang, "ref", "", "Reference language to compare against (overrides the suite block's reference)")
	f.BoolVar(&opts.fullMatrix, "full-matrix", false, "Run N×N cross-language deserialization matrix")
	f.BoolVar(&opts.buildOnly, "build-only", false, "Build workers but do not run tests")
	f.BoolVar(&opts.noBuild, "no-build", false, "Skip build step")
	f.IntVar(&opts.timeoutSec, "timeout", 10, "Per-request worker timeout in seconds")
	f.IntVar(&opts.startupTimeoutSec, "startup-timeout", 60,
		"Timeout in seconds for a worker's start-up ping (separate from --timeout: a cold runtime start is not a slow response)")
	f.StringVar(&opts.outputFmt, "output", "table", "Output format: table | json | junit")
	f.StringVar(&opts.csvPath, "csv", "", "Also write the full results to this CSV file")
	f.StringSliceVar(&opts.types, "type", nil, "Test only these types, as the suite declares them (repeatable)")
	f.IntVar(&opts.random, "random", 0, "Random values to add to each type's cases")
	f.IntVar(&opts.malformed, "malformed", 0,
		"The most byte strings one change away from its encodings to probe each type and format with")
	f.Uint64Var(&opts.seed, "seed", 1, "The seed --random and --malformed draw from")
	f.IntVar(&opts.shrink, "shrink", 1000, "The most simpler values tried to shrink a failing random value; none when 0")
	f.IntVar(&opts.maxLen, "max-len", 16,
		"The longest string, bytes, bits, list or map --random draws, where the type allows shorter")
	f.BoolVar(
		&opts.audit,
		"audit",
		false,
		"Enable unsafe-behavior auditing (mutation, stability, output-ZC, zero-copy, input-mutation, deser-stability)",
	)

	return cmd
}

type runOpts struct {
	casesFile         string
	refLang           string
	fullMatrix        bool
	buildOnly         bool
	noBuild           bool
	timeoutSec        int
	startupTimeoutSec int
	outputFmt         string
	csvPath           string
	audit             bool
	types             []string
	random            int
	malformed         int
	seed              uint64
	maxLen            int
	shrink            int
}

func (o runOpts) validate() error {
	switch o.outputFmt {
	case "table", "json", "junit":
	default:
		return fmt.Errorf("--output must be table, json, or junit (got %q)", o.outputFmt)
	}
	if o.timeoutSec <= 0 {
		return fmt.Errorf("--timeout must be > 0 (got %d)", o.timeoutSec)
	}
	if o.startupTimeoutSec <= 0 {
		return fmt.Errorf("--startup-timeout must be > 0 (got %d)", o.startupTimeoutSec)
	}
	if o.buildOnly && o.noBuild {
		return errors.New("--build-only and --no-build are mutually exclusive")
	}
	if o.random < 0 || o.malformed < 0 || o.maxLen < 0 || o.shrink < 0 {
		return fmt.Errorf("--random, --malformed, --max-len and --shrink must not be negative (got %d, %d, %d, %d)",
			o.random, o.malformed, o.maxLen, o.shrink)
	}
	return nil
}

// runTests writes the report to stdout and everything else, build output
// included, to stderr: stdout must parse as the --output format.
func runTests(ctx context.Context, workerDirs []string, opts runOpts) error {
	if err := opts.validate(); err != nil {
		return err
	}

	set, err := conf.LoadSuite(opts.casesFile)
	if err != nil {
		return fmt.Errorf("load cases: %w", err)
	}
	if opts.refLang != "" {
		set.ReferenceLanguage = opts.refLang
	}
	if set.ReferenceLanguage == "" && !opts.buildOnly {
		return fmt.Errorf("no reference language: pass --ref, or write `suite { reference: <lang> }` in %s/%s",
			opts.casesFile, idl.SuiteFile)
	}
	if err := conf.CheckReference(set); err != nil {
		return err
	}
	if err := keepTypes(set, opts.types); err != nil {
		return err
	}

	workerInfos, err := detectAndBuild(ctx, workerDirs, opts.noBuild)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr)

	if opts.buildOnly {
		fmt.Fprintln(os.Stderr, "Build complete (--build-only).")
		return nil
	}

	workers, err := startWorkers(ctx, workerInfos, opts.startupTimeoutSec)
	if err != nil {
		return err
	}
	defer func() {
		for _, w := range workers {
			_ = w.Stop()
		}
	}()

	if _, ok := workers[set.ReferenceLanguage]; !ok {
		return fmt.Errorf("reference language %q not among provided workers (%s)",
			set.ReferenceLanguage, joinLangs(workers))
	}
	var random *gen.Random
	if opts.random > 0 {
		random, err = gen.AddRandom(set, gen.Options{Count: opts.random, Seed: opts.seed, MaxLen: opts.maxLen,
			Domains: workerDomains(workers)})
		if err != nil {
			return err
		}
	}
	if err := set.Prune(); err != nil {
		return fmt.Errorf("%s: %w", opts.casesFile, err)
	}

	langs := orch.OrderedLangs(workers, set.ReferenceLanguage)
	testIDs := set.TestIDs()
	rep := report.New(langs, testIDs, opts.outputFmt)

	fmt.Fprintln(os.Stderr, "Suite:")
	for _, ty := range set.Types {
		fmt.Fprintf(os.Stderr, "  %-10s formats: %-22s cases: %d\n",
			ty.Name, strings.Join(ty.Formats, ", "), len(ty.Cases))
	}
	fmt.Fprintf(os.Stderr, "\nRunning %d checks (type × format × case) across %d languages: %s\n\n",
		len(testIDs), len(workers), strings.Join(langs, ", "))

	if err := orch.RunSuite(ctx, set, workers, rep, orch.Options{
		FullMatrix: opts.fullMatrix,
		TimeoutSec: opts.timeoutSec,
		KnownFails: set.KnownFails,
		Gaps:       set.Gaps,
		Audit:      opts.audit,
		Malformed:  opts.malformed,
		Seed:       opts.seed,
		Notes:      os.Stderr,
	}); err != nil {
		return err
	}
	orch.CheckGaps(rep, set, set.Gaps)
	orch.CheckKnownFailures(rep, set.KnownFails)
	if random != nil && opts.shrink > 0 {
		shrinkFailures(ctx, set, workers, rep, random, opts)
	}

	if err := rep.Print(); err != nil {
		return fmt.Errorf("print report: %w", err)
	}

	if opts.csvPath != "" {
		records, err := rep.Records()
		if err != nil {
			return fmt.Errorf("write csv: %w", err)
		}
		if err := writeCSVFile(opts.csvPath, records); err != nil {
			return fmt.Errorf("write csv: %w", err)
		}
		fmt.Fprintf(os.Stderr, "Wrote results to %s\n", opts.csvPath)
	}

	if !rep.Success() {
		return errors.New("test failed")
	}
	return nil
}

func detectAndBuild(ctx context.Context, workerDirs []string, noBuild bool) ([]*builder.WorkerInfo, error) {
	infos := make([]*builder.WorkerInfo, 0, len(workerDirs))
	// Results are keyed by language everywhere downstream, so a second worker of
	// the same language would overwrite the first with nothing to say so.
	seenLang := make(map[string]string, len(workerDirs))
	fmt.Fprintln(os.Stderr, "Detecting workers...")
	for _, dir := range workerDirs {
		info, err := builder.Detect(dir)
		if err != nil {
			return nil, fmt.Errorf("detect worker in %s: %w", dir, err)
		}
		if prev, dup := seenLang[info.Language]; dup {
			return nil, fmt.Errorf(
				"two %s workers given (%s and %s): results are reported per language, "+
					"so only one worker per language can run at a time", info.Language, prev, dir)
		}
		seenLang[info.Language] = dir
		fmt.Fprintf(os.Stderr, "  %-30s → %-8s", dir, info.Language)
		infos = append(infos, info)

		if noBuild {
			fmt.Fprintln(os.Stderr, "  (no-build)")
			continue
		}
		if err := builder.Build(ctx, info); err != nil {
			fmt.Fprintln(os.Stderr, "  build: FAILED")
			return nil, err
		}
		fmt.Fprintln(os.Stderr, "  build: ok")
	}
	return infos, nil
}

// startWorkers launches every worker and completes its ping handshake, bounded
// by --startup-timeout rather than --timeout.
//
// The two measure different things: --timeout is a property of the worker's
// code, while coming up is a property of its runtime (`dotnet run` loads MSBuild
// and JITs first). One shared number either false-fails csharp on
// start-up or blunts hang detection everywhere.
func startWorkers(
	ctx context.Context,
	infos []*builder.WorkerInfo,
	startupTimeoutSec int,
) (map[string]*worker.Worker, error) {
	workers := make(map[string]*worker.Worker, len(infos))
	for _, info := range infos {
		w, err := worker.Start(ctx, worker.StartInfo{
			Dir:      info.Dir,
			RunCmd:   info.Run,
			Language: info.Language,
		}, startupTimeoutSec)
		if err != nil {
			for _, w := range workers {
				_ = w.Stop()
			}
			return nil, fmt.Errorf("start %s worker: %w", info.Language, err)
		}
		workers[info.Language] = w
	}
	return workers, nil
}

func writeCSVFile(path string, recs []report.Record) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := report.WriteCSV(f, recs); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func joinLangs(workers map[string]*worker.Worker) string {
	return strings.Join(slices.Sorted(maps.Keys(workers)), ", ")
}

// keepTypes drops every type but the named ones, failing on a name the suite
// does not test.
func keepTypes(set *conf.CasesSet, names []string) error {
	if len(names) == 0 {
		return nil
	}
	kept := make([]*conf.CasesFile, 0, len(names))
	for _, name := range names {
		ty := set.Type(name)
		if ty == nil {
			return fmt.Errorf("--type %s: the suite has no test for it", name)
		}
		kept = append(kept, ty)
	}
	set.Types = kept
	return nil
}

// workerDomains returns the domains each worker's ping reported.
func workerDomains(workers map[string]*worker.Worker) []conf.Domains {
	domains := make([]conf.Domains, 0, len(workers))
	for _, lang := range slices.Sorted(maps.Keys(workers)) {
		domains = append(domains, workers[lang].Domains)
	}
	return domains
}

// shrinkFailures shrinks the first random case that fails for each type,
// format, language and operation, and adds the simplest case found that fails
// the same way to that failure. A shrink that cannot go on says so there.
func shrinkFailures(ctx context.Context, set *conf.CasesSet, workers map[string]*worker.Worker,
	rep *report.Report, random *gen.Random, opts runOpts) {
	seen := map[string]bool{}
	for _, f := range slices.Clone(rep.Failures) {
		typeName, format, caseName := conf.ParseTestID(f.TestID)
		if prefix, ok := conf.Generated(caseName); f.Status != report.StatusFail || !ok || prefix != conf.RandomPrefix {
			continue
		}
		key := strings.Join([]string{typeName, format, f.Language, f.Operation}, "/")
		if seen[key] {
			continue
		}
		seen[key] = true
		fmt.Fprintf(os.Stderr, "Shrinking %s, which %s fails to %s...\n", f.TestID, f.Language, f.Operation)
		f.Detail += "\n" + shrinkOne(ctx, set, workers, random, f, opts)
		rep.Add(f)
	}
}

func shrinkOne(ctx context.Context, set *conf.CasesSet, workers map[string]*worker.Worker,
	random *gen.Random, f report.Result, opts runOpts) string {
	typeName, format, caseName := conf.ParseTestID(f.TestID)
	i := slices.IndexFunc(set.Types, func(ty *conf.CasesFile) bool { return ty.Name == typeName })
	ty := set.Types[i]
	sub := map[string]*worker.Worker{set.ReferenceLanguage: workers[set.ReferenceLanguage], f.Language: workers[f.Language]}
	rc, err := orch.NewRechecker(ctx, set, ty, format, sub, orch.Options{TimeoutSec: opts.timeoutSec})
	if err != nil {
		return "  could not shrink it: " + err.Error()
	}
	var last report.Result
	shrunk, err := random.Shrink(ty, caseName, opts.shrink, func(tc conf.TestCase) (bool, error) {
		res, err := rc.Check(tc)
		if err != nil {
			return false, err
		}
		if got := res[f.Language][f.Operation]; got.Status == report.StatusFail {
			last = got
			return true, nil
		}
		return false, nil
	})
	var b strings.Builder
	switch {
	case shrunk.Improved:
		fmt.Fprintf(&b, "  shrunk, in %d checks, to a simpler case that fails the same way:\n", shrunk.Checks)
		for _, line := range strings.Split(last.Detail, "\n") {
			b.WriteString("  " + line + "\n")
		}
	case err == nil:
		fmt.Fprintf(&b, "  no simpler case fails the same way (%d checked)\n", shrunk.Checks)
	}
	if err != nil {
		fmt.Fprintf(&b, "  shrinking stopped after %d checks: %v\n", shrunk.Checks, err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
