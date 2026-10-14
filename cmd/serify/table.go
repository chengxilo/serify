// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/chengxilo/serify/internal/report"
)

func newTableCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "table <results.csv>",
		Short: "Render a results CSV (from `serify run --csv`) as a table",
		Long: `Render a results CSV as the same table that 'serify run' prints.

The CSV is the canonical result data; this command is just a readable view of it,
so you can re-render a saved run offline without re-running the workers.

Examples:
  serify table out.csv`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			f, err := os.Open(args[0])
			if err != nil {
				return fmt.Errorf("open %s: %w", args[0], err)
			}
			defer func() { _ = f.Close() }()

			recs, err := report.ReadCSV(f)
			if err != nil {
				return fmt.Errorf("read %s: %w", args[0], err)
			}
			return report.RenderTable(os.Stdout, recs)
		},
	}
}
