// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package testutil

import (
	"os/exec"

	"github.com/chengxilo/serify/internal/lang"
)

// ToolchainProbes maps each language to the binaries that must be on PATH.
var ToolchainProbes = map[string][]string{
	lang.Go:   {"go"},
	lang.Rust: {"cargo"},
	// python3 only: every python worker.yaml runs `python3 worker.py`, so
	// demanding `python` drops python from SERIFY_REQUIRE on the many machines
	// that ship only the versioned name.
	lang.Python: {"python3"},
	lang.Node:   {"node", "npm"},
	lang.Java:   {"mvn", "java"},
	lang.Cpp:    {"g++"},
	lang.CSharp: {"dotnet"},
	lang.Elixir: {"mix"},
	// php only: every php worker.yaml sets `build: ""` and the library is loaded
	// with require_once rather than an autoloader, so composer never runs.
	lang.PHP: {"php"},
}

// MissingToolchain returns the first missing binary for the given language,
// or "" if all required binaries are available.
func MissingToolchain(lang string) string {
	bins, ok := ToolchainProbes[lang]
	if !ok {
		return "unknown language"
	}
	for _, bin := range bins {
		if _, err := exec.LookPath(bin); err != nil {
			return bin + " not found"
		}
	}
	return ""
}
