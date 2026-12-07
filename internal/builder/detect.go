// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package builder

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/chengxilo/serify/internal/lang"
)

type marker struct {
	pattern  string
	language string
}

var markers = []marker{
	{"go.mod", lang.Go},
	{"Cargo.toml", lang.Rust},
	{"pom.xml", lang.Java},
	{"mix.exs", lang.Elixir},
	{"*.csproj", lang.CSharp},
	{"package.json", lang.Node},
	{"composer.json", lang.PHP},
	{"*.py", lang.Python},
	{"*.cpp", lang.Cpp},
	{"*.php", lang.PHP},
	{"*.go", lang.Go},
}

// DetectLanguage identifies the programming language of a worker directory
// by checking for well-known marker files.
func DetectLanguage(dir string) (string, error) {
	var found []string
	seen := make(map[string]bool)

	for _, m := range markers {
		matches, err := filepath.Glob(filepath.Join(dir, m.pattern))
		if err != nil {
			return "", fmt.Errorf("glob %s in %s: %w", m.pattern, dir, err)
		}
		if len(matches) > 0 && !seen[m.language] {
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
