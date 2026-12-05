// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"context"
	"fmt"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/report"
	"github.com/chengxilo/serify/internal/worker"
)

// Rechecker runs single cases of one (type, format) again, on a few workers,
// as shrinking a failing case does.
type Rechecker struct {
	ctx     context.Context
	ty      *conf.CasesFile
	format  string
	ref     string
	workers map[string]*worker.Worker
	opts    Options
}

// NewRechecker binds workers, the reference among them, to ty in format.
func NewRechecker(ctx context.Context, set *conf.CasesSet, ty *conf.CasesFile, format string,
	workers map[string]*worker.Worker, opts Options) (*Rechecker, error) {
	if workers[set.ReferenceLanguage] == nil {
		return nil, fmt.Errorf("rechecking %s/%s needs the reference, %s", ty.Name, format, set.ReferenceLanguage)
	}
	for lang, w := range workers {
		if err := w.Bind(ctx, ty.Root, ty.Name, format, opts.TimeoutSec, false); err != nil {
			return nil, fmt.Errorf("rechecking %s/%s: bind %s: %w", ty.Name, format, lang, err)
		}
	}
	opts.Oracle = ty.Oracles[format]
	opts.OneWay = ty.OneWay[format]
	opts.Audit, opts.FullMatrix, opts.Malformed = false, false, 0
	return &Rechecker{ctx: ctx, ty: ty, format: format, ref: set.ReferenceLanguage, workers: workers, opts: opts}, nil
}

// Check runs tc and returns its results, by language, then operation.
func (r *Rechecker) Check(tc conf.TestCase) (map[string]map[string]report.Result, error) {
	tc.Name = conf.TestIDFmt(r.ty.Name, r.format, tc.Name)
	rep := report.New(OrderedLangs(r.workers, r.ref), []string{tc.Name}, "table")
	cf := &conf.CasesFile{Name: r.ty.Name, Formats: []string{r.format}, ReferenceLanguage: r.ref,
		Root: r.ty.Root, Cases: []conf.TestCase{tc}}
	if err := Run(r.ctx, cf, r.workers, rep, r.opts); err != nil {
		return nil, err
	}
	return rep.Results[tc.Name], nil
}
