// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package testutil

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/chengxilo/serify/internal/builder"
	"github.com/chengxilo/serify/internal/lang"
)

// ErrToolchainMissing is returned by Worker.Build when the required toolchain
// is not installed. Callers can use errors.Is to distinguish missing toolchains
// from real build failures.
var ErrToolchainMissing = errors.New("toolchain not available")

// buildProbes maps a language to the binary a fixture worker needs before it can
// be built and run. It is deliberately narrower than ToolchainProbes, which also
// covers what the *examples* need: a fixture whose manifest builds nothing still
// needs its interpreter to run.
var buildProbes = map[string]string{
	lang.Go:     "go",
	lang.Rust:   "cargo",
	lang.Python: "python3",
	lang.Node:   "npm",
	lang.Java:   "mvn",
	lang.Cpp:    "g++",
	lang.CSharp: "dotnet",
	lang.Elixir: "mix",
	lang.PHP:    "php",
}

// Worker is the definition of worker we want to build.
type Worker struct {
	Language string
	Path     string
}

// Build compiles the fixture worker through the same detect-and-build path the
// serify CLI uses, so the worker's own manifest is authoritative. A build
// command hardcoded here instead drifts from the manifest it stands in for —
// the Java and Node fixtures compile the worker library before themselves.
func (w Worker) Build() error {
	probe, known := buildProbes[w.Language]
	if !known {
		return fmt.Errorf("unsupported language: %s", w.Language)
	}
	if _, err := exec.LookPath(probe); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrToolchainMissing, probe, err)
	}

	info, err := builder.Detect(w.Path)
	if err != nil {
		return fmt.Errorf("detect %s worker in %s: %w", w.Language, w.Path, err)
	}
	return builder.Build(context.Background(), info)
}
