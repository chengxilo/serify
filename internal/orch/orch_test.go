// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"errors"
	"testing"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/chengxilo/serify/internal/report"
	"github.com/stretchr/testify/assert"
)

func TestResolveResult(t *testing.T) {
	const id = "test/binary/basic"
	known := map[string]map[string]string{lang.Go: {id: "known issue #42"}}
	tests := map[string]struct {
		resp       *proto.Response
		err        error
		known      map[string]map[string]string
		wantStatus report.Status
		wantDetail string
	}{
		"ok":             {&proto.Response{Status: proto.StatusOK}, nil, nil, report.StatusPass, ""},
		"transport":      {nil, errors.New("timeout"), nil, report.StatusError, "timeout"},
		"skipped":        {&proto.Response{Status: proto.StatusSkipped, Reason: "not supported"}, nil, nil, report.StatusSkip, "not supported"},
		"worker error":   {&proto.Response{Status: proto.StatusError, Error: "bad data"}, nil, nil, report.StatusFail, "Status: ERROR\nError: \"bad data\""},
		"known failure":  {&proto.Response{Status: proto.StatusError, Error: "bad data"}, nil, known, report.StatusXFail, "known issue #42"},
		"unknown status": {&proto.Response{Status: "WEIRD"}, nil, nil, report.StatusError, `unexpected status "WEIRD"`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			status, detail := resolveResult(lang.Go, id, tc.resp, tc.err, tc.known)
			assert.Equal(t, tc.wantStatus, status)
			assert.Equal(t, tc.wantDetail, detail)
		})
	}
}

func TestNewRunner_RejectsUnknownOracle(t *testing.T) {
	_, err := newRunner(&conf.Suite{}, &conf.TypeTest{Name: "t"}, "f", nil, nil, Options{})
	assert.ErrorContains(t, err, "unknown oracle")
}
