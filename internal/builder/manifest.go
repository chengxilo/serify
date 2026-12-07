// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package builder

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// manifest is worker.yaml, which may override a language's default build and
// run commands. The language itself is always detected from marker files.
//
// Build is a pointer so an explicit `build: ""` (no build step) stays
// distinguishable from an absent key (use the language default).
type manifest struct {
	Build *string `yaml:"build"`
	Run   string  `yaml:"run"`
}

// loadManifest reads worker.yaml from dir, or returns nil if there is none. A
// key other than build or run is an error.
func loadManifest(dir string) (*manifest, error) {
	path := filepath.Join(dir, "worker.yaml")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // a worker.yaml is optional
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var m manifest
	if err := dec.Decode(&m); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &m, nil
}
