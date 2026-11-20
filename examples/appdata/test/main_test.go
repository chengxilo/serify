// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package example

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/testutil"
)

// availableLangs lists languages whose toolchain is on PATH (go is always available).
var availableLangs []string

// missingLang records languages whose toolchain is unavailable (lang → reason).
var missingLang = map[string]string{}

func TestMain(m *testing.M) {
	for _, lang := range lang.All {
		if reason := testutil.MissingToolchain(lang); reason != "" {
			missingLang[lang] = reason
			continue
		}
		availableLangs = append(availableLangs, lang)
	}

	// SERIFY_REQUIRE names the languages that must be present in this
	// environment, as a comma-separated list. Without it a toolchain that failed
	// to install is merely absent from availableLangs: every test then passes
	// having compared the languages that happened to be there, and the run is
	// green for a parity check that never ran. CI sets it per matrix leg.
	if req := os.Getenv("SERIFY_REQUIRE"); req != "" {
		var absent []string
		for _, lang := range strings.Split(req, ",") {
			lang = strings.TrimSpace(lang)
			if lang == "" {
				continue
			}
			if !slices.Contains(availableLangs, lang) {
				absent = append(absent, fmt.Sprintf("%s (%s)", lang, missingLang[lang]))
			}
		}
		if len(absent) > 0 {
			fmt.Fprintf(os.Stderr,
				"SERIFY_REQUIRE=%s but these are unavailable: %s\n", req, strings.Join(absent, ", "))
			os.Exit(1)
		}
	}

	os.Exit(m.Run())
}

// requireLang fails the test if the language's toolchain is unavailable.
func requireLang(t *testing.T, lang string) {
	t.Helper()
	if reason, ok := missingLang[lang]; ok {
		require.Fail(t, fmt.Sprintf("required toolchain %s unavailable: %s", lang, reason))
	}
}
