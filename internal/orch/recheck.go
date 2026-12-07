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
	ctx context.Context
	r   *runner
}

// NewRechecker binds workers, the reference among them, to ty in format.
func NewRechecker(ctx context.Context, set *conf.Suite, ty *conf.TypeTest, format string,
	workers map[string]*worker.Worker, opts Options) (*Rechecker, error) {
	if workers[set.ReferenceLanguage] == nil {
		return nil, fmt.Errorf("rechecking %s/%s needs the reference, %s", ty.Name, format, set.ReferenceLanguage)
	}
	for lang, w := range workers {
		if err := w.Bind(ctx, ty.Root, ty.Name, format, opts.TimeoutSec, false); err != nil {
			return nil, fmt.Errorf("rechecking %s/%s: bind %s: %w", ty.Name, format, lang, err)
		}
	}
	r, err := newRunner(set, ty, format, workers, nil, Options{TimeoutSec: opts.TimeoutSec})
	if err != nil {
		return nil, err
	}
	return &Rechecker{ctx: ctx, r: r}, nil
}

// Check runs tc and returns its results, by language, then operation.
func (rc *Rechecker) Check(tc conf.TestCase) (map[string]map[string]report.Result, error) {
	tc.Name = conf.TestIDFmt(rc.r.typeName, rc.r.format, tc.Name)
	r := *rc.r
	r.rep = report.New(OrderedLangs(r.workers, r.refLang), []string{tc.Name})
	if err := r.run(rc.ctx, []conf.TestCase{tc}); err != nil {
		return nil, err
	}
	return r.rep.Results[tc.Name], nil
}
