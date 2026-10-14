// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package builder

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chengxilo/serify/internal/lang"
)

type marker struct {
	pattern  string
	language string
	isGlob   bool
}

var markers = []marker{
	{"go.mod", lang.Go, false},
	{"Cargo.toml", lang.Rust, false},
	{"pom.xml", lang.Java, false},
	{"mix.exs", lang.Elixir, false},
	{"*.csproj", lang.CSharp, true},
	{"package.json", lang.Node, false},
	{"composer.json", lang.PHP, false},
	{"*.py", lang.Python, true},
	{"*.cpp", lang.Cpp, true},
	{"*.php", lang.PHP, true},
	{"*.go", lang.Go, true},
}

// DetectLanguage identifies the programming language of a worker directory
// by checking for well-known marker files.
func DetectLanguage(dir string) (string, error) {
	var found []string
	seen := make(map[string]bool)

	for _, m := range markers {
		var exists bool
		if m.isGlob {
			matches, err := filepath.Glob(filepath.Join(dir, m.pattern))
			if err != nil {
				return "", fmt.Errorf("glob %s in %s: %w", m.pattern, dir, err)
			}
			exists = len(matches) > 0
		} else {
			_, err := os.Stat(filepath.Join(dir, m.pattern))
			exists = err == nil
		}

		if exists && !seen[m.language] {
			seen[m.language] = true
			found = append(found, m.language)
		}
	}

	switch len(found) {
	case 0:
		return "", fmt.Errorf("cannot detect language in %s: no recognized marker files found", dir)
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf(
			"ambiguous language in %s: multiple languages detected (%s); make sure each worker has its own directory",
			dir, strings.Join(found, ", "))
	}
}
