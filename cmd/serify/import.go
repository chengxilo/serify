// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/chengxilo/serify/internal/sszimport"
)

func newImportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Generate a suite from another project's types and test vectors",
	}
	cmd.AddCommand(newImportSSZCmd())
	return cmd
}

func newImportSSZCmd() *cobra.Command {
	var o sszimport.Options
	cmd := &cobra.Command{
		Use:   "ssz --specs dir --tests dir --preset name --fork name --out dir",
		Short: "Generate a suite from Ethereum's consensus specs and their ssz_static vectors",
		Long: `Generate a suite from Ethereum's consensus specs and the ssz_static vectors of
ethereum/consensus-spec-tests, for one preset and fork.

The types come from the specs' Python class definitions, with each custom type
and preset constant resolved; each vector becomes a case whose value is its
value.yaml and whose expected ssz bytes are its serialized.ssz_snappy.

Example:
  serify import ssz --specs consensus-specs \
    --tests consensus-spec-tests/tests/minimal/phase0/ssz_static \
    --preset minimal --fork phase0 --type Checkpoint --type Attestation \
    --reference go --out cases`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := sszimport.Import(o); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Wrote %s\n", o.Out)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.SpecsDir, "specs", "", "a checkout of ethereum/consensus-specs")
	f.StringVar(&o.TestsDir, "tests", "", "consensus-spec-tests' tests/<preset>/<fork>/ssz_static directory")
	f.StringVar(&o.Preset, "preset", "", "the preset the vectors were generated with: minimal or mainnet")
	f.StringVar(&o.Fork, "fork", "", "the fork the vectors belong to, e.g. phase0")
	f.StringSliceVar(&o.Types, "type", nil, "a type to import (repeatable); every type the vectors hold when absent")
	f.StringVar(&o.Reference, "reference", "", "the suite's reference language; leave it to `serify run --ref` when absent")
	f.StringVar(&o.Out, "out", "", "the suite directory to write; must not exist yet")
	for _, name := range []string{"specs", "tests", "preset", "fork", "out"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}
