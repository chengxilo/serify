// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/testutil"
)

type Case struct {
	path  string
	langs []string
}

// NewCase returns the fixture in test/cases/<name>.
func NewCase(name string, langs ...string) Case {
	return Case{
		path:  filepath.Join(testutil.RepoRoot(), "test", "cases", name),
		langs: langs,
	}
}

// With narrows a case to a subset of its languages. Use it for tests that
// exercise the runner rather than the libraries: driving all nine workers there
// buys no extra coverage and makes the test hostage to runtime start-up times.
func (c Case) With(langs ...string) Case {
	return Case{path: c.path, langs: langs}
}

// CasePath return the path of case.
func (c Case) CasePath() string {
	return filepath.Join(c.path, "cases")
}

// CasePathNamed returns a subdirectory path within the case directory.
func (c Case) CasePathNamed(name string) string {
	return filepath.Join(c.path, name)
}

// Workers return all the workers.
func (c Case) Workers() []testutil.Worker {
	var workers []testutil.Worker
	for _, lang := range c.langs {
		workers = append(workers, testutil.Worker{
			Language: lang,
			Path:     filepath.Join(c.path, lang),
		})
	}
	return workers
}

// WorkerPaths return the absolute paths for all workers.
func (c Case) WorkerPaths() []string {
	var paths []string
	for _, w := range c.Workers() {
		paths = append(paths, w.Path)
	}
	return paths
}

// runArgs returns the standard `serify run` argument list for this case.
func (c Case) runArgs(ref, casesDir string, extra ...string) []string {
	args := []string{"run", "--ref", ref, "--cases", casesDir, "--no-build"}
	args = append(args, extra...)
	args = append(args, c.WorkerPaths()...)
	return args
}

var (
	// The CLI tests exercise the runner, not the libraries, so the shared
	// example suite with two of its workers is enough; examples/appdata/test
	// holds all nine to it.
	appdata = Case{
		path:  filepath.Join(testutil.RepoRoot(), "examples", "appdata"),
		langs: []string{lang.Go, lang.Rust},
	}
	wrong         = NewCase("wrong", lang.All...)
	audit         = NewCase("audit", lang.All...)
	invalidSchema = NewCase("invalid_schema", lang.Go, lang.Rust)
)

// missingLang records languages whose toolchain is unavailable (lang → reason).
var missingLang = map[string]string{}

// requireWorkers fails the test if any of the given languages is unavailable.
func requireWorkers(t *testing.T, langs ...string) {
	t.Helper()
	for _, lang := range langs {
		if reason, ok := missingLang[lang]; ok {
			require.Fail(t, fmt.Sprintf("required toolchain %s unavailable: %s", lang, reason))
		}
	}
}

func TestMain(m *testing.M) {
	var workers []testutil.Worker
	workers = append(workers, appdata.Workers()...)
	workers = append(workers, wrong.Workers()...)
	workers = append(workers, invalidSchema.Workers()...)
	workers = append(workers, audit.Workers()...)
	for _, w := range workers {
		if err := w.Build(); err != nil {
			if errors.Is(err, testutil.ErrToolchainMissing) {
				missingLang[w.Language] = err.Error()
				continue
			}
			panic(err)
		}
	}
	m.Run()
}
