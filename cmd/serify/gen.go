// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/chengxilo/serify/internal/gen"
)

func newGenCmd() *cobra.Command {
	var o gen.Options
	cmd := &cobra.Command{
		Use:   "gen --cases dir --out dir",
		Short: "Copy a suite, adding random cases to its tests",
		Long: `Copy a suite, adding random cases to the test of each type.

Each value is drawn from its type and every refinement on it: integers favour
their range's edges and every magnitude, floats include signed zeros, NaN and
the infinities, and lengths stay within --max-len where the type allows. The
cases, named ` + gen.CasePrefix + `1, ` + gen.CasePrefix + `2 and so on, carry no expected bytes, so
the reference worker's output is what every other worker is held to. The same
--seed writes the same cases.

Example:
  serify gen --cases cases --type Checkpoint --count 200 --seed 7 --out random
  serify run --ref rust --cases random workers/rust workers/node`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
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
	for _, name := range []string{"cases", "out"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}
