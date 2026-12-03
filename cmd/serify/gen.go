// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/gen"
)

func newGenCmd() *cobra.Command {
	var (
		o                 gen.Options
		noBuild           bool
		startupTimeoutSec int
	)
	cmd := &cobra.Command{
		Use:   "gen --cases dir --out dir [worker-dir...]",
		Short: "Copy a suite, adding random cases to its tests",
		Long: `Copy a suite, adding random cases to the test of each type.

Each value is drawn from its type and every refinement on it: integers favour
their range's edges and every magnitude, floats include signed zeros, NaN and
the infinities, and lengths stay within --max-len where the type allows. The
cases, named ` + gen.CasePrefix + `1, ` + gen.CasePrefix + `2 and so on, carry no expected bytes, so
the reference worker's output is what every other worker is held to. The same
--seed writes the same cases.

Name the workers the cases are for, and serify builds and starts each to read
the values its library can hold (a library whose floats have no NaN, say): every
value is drawn inside all of them, so the run needs no case gaps for them.

Example:
  serify gen --cases cases --type Checkpoint --count 200 --seed 7 --out random \
    workers/rust workers/node
  serify run --ref rust --cases random workers/rust workers/node`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, workerDirs []string) error {
			if len(workerDirs) > 0 {
				domains, err := workerDomains(cmd.Context(), workerDirs, noBuild, startupTimeoutSec)
				if err != nil {
					return err
				}
				o.Domains = domains
			}
			if err := gen.Generate(o); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Wrote %s\n", o.Out)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.Cases, "cases", "", "the suite directory to copy")
	f.StringVar(&o.Out, "out", "", "the suite directory to write; must not exist yet")
	f.StringSliceVar(&o.Types, "type", nil, "a tested type to add cases to (repeatable); every one when absent")
	f.IntVar(&o.Count, "count", 100, "cases to add to each type")
	f.Uint64Var(&o.Seed, "seed", 1, "the seed the values are drawn from")
	f.IntVar(&o.MaxLen, "max-len", 16, "the longest string, bytes, bits, list or map drawn, where the type allows shorter")
	f.BoolVar(&noBuild, "no-build", false, "skip building the workers")
	f.IntVar(&startupTimeoutSec, "startup-timeout", 60, "seconds a worker may take to start and answer ping")
	for _, name := range []string{"cases", "out"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

// workerDomains builds and starts each worker, keeps the domains its ping
// reported, and stops it.
func workerDomains(ctx context.Context, workerDirs []string, noBuild bool, startupTimeoutSec int) ([]conf.Domains, error) {
	infos, err := detectAndBuild(ctx, workerDirs, noBuild)
	if err != nil {
		return nil, err
	}
	workers, err := startWorkers(ctx, infos, startupTimeoutSec)
	if err != nil {
		return nil, err
	}
	domains := make([]conf.Domains, 0, len(workers))
	for _, lang := range slices.Sorted(maps.Keys(workers)) {
		w := workers[lang]
		_ = w.Stop()
		domains = append(domains, w.Domains)
		if len(w.Domains) > 0 {
			held := make([]string, 0, len(w.Domains))
			for _, scalar := range slices.Sorted(maps.Keys(w.Domains)) {
				held = append(held, scalar+w.Domains[scalar].Src)
			}
			fmt.Fprintf(os.Stderr, "  %s holds only %s\n", lang, strings.Join(held, ", "))
		}
	}
	return domains, nil
}
