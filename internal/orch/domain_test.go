// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/worker"
)

func domainSuite(t *testing.T, gaps string) *conf.CasesSet {
	t.Helper()
	dir := t.TempDir()
	src := `suite { reference: go }
format binary

type Reading = { volts: float64, count: uint8 }

test Reading {
  formats: binary(bytes)
  case plain = { volts: 1.5, count: 1 }
  case nan = { volts: nan, count: 2 }
  case truncated reject binary { 01 }
}
` + gaps
	require.NoError(t, os.WriteFile(filepath.Join(dir, idl.SuiteFile), []byte(src), 0o644))
	set, err := conf.LoadSuite(dir)
	require.NoError(t, err)
	return set
}

func domainWorkers(t *testing.T) map[string]*worker.Worker {
	t.Helper()
	finite, err := idl.ParseDomain("float64", "[finite]")
	require.NoError(t, err)
	return map[string]*worker.Worker{
		lang.Go:     {Language: lang.Go, Domains: conf.Domains{}},
		lang.Elixir: {Language: lang.Elixir, Domains: conf.Domains{"float64": finite}},
	}
}

func TestCheckDomains_UnheldValueStopsTheRun(t *testing.T) {
	set := domainSuite(t, "")
	err := CheckDomains(set, domainWorkers(t), set.Gaps)
	require.Error(t, err)
	for _, want := range []string{
		"elixir cannot hold case Reading.nan: at .volts",
		"not finite",
		"its library holds only float64[finite]",
		"narrow the type",
		"change the representation",
		"gaps elixir {",
		`case Reading.nan: "<why elixir cannot hold it>"`,
	} {
		assert.Contains(t, err.Error(), want)
	}
	assert.NotContains(t, err.Error(), "go cannot hold")
}

func TestCheckDomains_DeclaredGapHolds(t *testing.T) {
	set := domainSuite(t, "gaps elixir {\n  case Reading.nan: \"a BEAM float is finite\"\n  case Reading.truncated: \"no decoder\"\n}\n")
	assert.NoError(t, CheckDomains(set, domainWorkers(t), set.Gaps))
}

func TestCheckDomains_StaleCaseGap(t *testing.T) {
	set := domainSuite(t, "gaps go {\n  case Reading.nan: \"x\"\n}\ngaps elixir {\n  case Reading.nan: \"x\"\n}\n")
	err := CheckDomains(set, domainWorkers(t), set.Gaps)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gaps go: case Reading.nan: go holds every value of this case")
	assert.NotContains(t, err.Error(), "Resolve", "a stale entry needs no resolution menu")
}

func TestCheckDomains_TypeGapSkipsTheType(t *testing.T) {
	set := domainSuite(t, "gaps elixir {\n  type Reading: \"x\"\n}\n")
	assert.NoError(t, CheckDomains(set, domainWorkers(t), set.Gaps))
}
