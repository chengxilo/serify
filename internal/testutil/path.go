// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package testutil

import (
	"path/filepath"
	"runtime"
)

// RepoRoot returns the absolute path to the repository root, derived from this
// file's own location (internal/testutil/) via runtime.Caller — it does not
// depend on the working directory.
func RepoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}
