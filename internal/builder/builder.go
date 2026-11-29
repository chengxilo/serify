// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package builder auto-detects worker languages, resolves build/run commands
// (worker.yaml optionally overrides the defaults), and runs them.
package builder

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/chengxilo/serify/internal/conf"
)

// WorkerInfo describes a detected worker and the commands that build and run
// it. An empty Build means the worker has no build step.
type WorkerInfo struct {
	Dir      string
	Language string
	Build    string
	Run      string
}

// Detect auto-detects the language of a worker directory and resolves its
// build/run commands. worker.yaml is optional: if present, its build and
// non-empty run override the language defaults.
func Detect(dir string) (*WorkerInfo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	lang, err := DetectLanguage(abs)
	if err != nil {
		return nil, err
	}

	defaults, ok := Defaults[lang]
	if !ok {
		return nil, fmt.Errorf("no default build/run commands for language %q", lang)
	}
	info := &WorkerInfo{Dir: abs, Language: lang, Build: defaults.Build, Run: defaults.Run}

	manifest, err := conf.LoadWorkerManifest(abs)
	if err != nil {
		return nil, fmt.Errorf("read worker.yaml in %s: %w", abs, err)
	}
	if manifest != nil {
		if manifest.Build != nil {
			info.Build = *manifest.Build
		}
		if manifest.Run != "" {
			info.Run = manifest.Run
		}
	}

	if info.Run == "" {
		return nil, fmt.Errorf("worker in %s (%s): no run command (set it in worker.yaml)", abs, lang)
	}
	return info, nil
}

// Build runs the worker's build command, if it has one.
func Build(ctx context.Context, info *WorkerInfo) error {
	if info.Build == "" {
		return nil
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", info.Build)
	cmd.Dir = info.Dir
	// A build tool's progress goes where serify's own does: stdout holds only
	// the report, which --output json and junit are read from.
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build failed for %s (%s): %w", info.Language, info.Dir, err)
	}
	return nil
}
