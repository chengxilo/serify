// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package orch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/lang"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/chengxilo/serify/internal/report"
)

func TestResolveResult_OK(t *testing.T) {
	resp := &proto.Response{Status: proto.StatusOK}
	status, detail := resolveResult(lang.Go, "test/binary/basic", resp, nil, nil)
	if status != report.StatusPass {
		t.Errorf("status = %q, want %q", status, report.StatusPass)
	}
	if detail != "" {
		t.Errorf("detail = %q, want empty", detail)
	}
}

func TestResolveResult_Error(t *testing.T) {
	status, detail := resolveResult(lang.Go, "test/binary/basic", nil, errors.New("timeout"), nil)
	if status != report.StatusError {
		t.Errorf("status = %q, want %q", status, report.StatusError)
	}
	if detail != "timeout" {
		t.Errorf("detail = %q", detail)
	}
}

func TestResolveResult_Skipped(t *testing.T) {
	resp := &proto.Response{Status: proto.StatusSkipped, Reason: "not supported"}
	status, detail := resolveResult(lang.Go, "test/binary/basic", resp, nil, nil)
	if status != report.StatusSkip {
		t.Errorf("status = %q, want %q", status, report.StatusSkip)
	}
	if detail != "not supported" {
		t.Errorf("detail = %q", detail)
	}
}

func TestResolveResult_WorkerError(t *testing.T) {
	resp := &proto.Response{Status: proto.StatusError, Error: "bad data"}
	status, _ := resolveResult(lang.Go, "test/binary/basic", resp, nil, nil)
	if status != report.StatusFail {
		t.Errorf("status = %q, want %q", status, report.StatusFail)
	}
}

func TestResolveResult_KnownFailure(t *testing.T) {
	resp := &proto.Response{Status: proto.StatusError, Error: "bad data"}
	kf := map[string]map[string]string{
		lang.Go: {"test/binary/basic": "known issue #42"},
	}
	status, detail := resolveResult(lang.Go, "test/binary/basic", resp, nil, kf)
	if status != report.StatusXFail {
		t.Errorf("status = %q, want %q", status, report.StatusXFail)
	}
	if detail != "known issue #42" {
		t.Errorf("detail = %q", detail)
	}
}

func TestResolveResult_UnknownStatus(t *testing.T) {
	resp := &proto.Response{Status: "WEIRD"}
	status, _ := resolveResult(lang.Go, "test/binary/basic", resp, nil, nil)
	if status != report.StatusError {
		t.Errorf("status = %q, want %q", status, report.StatusError)
	}
}

func TestRun_RejectsUnknownOracle(t *testing.T) {
	err := Run(context.Background(), &conf.CasesFile{}, nil, nil, Options{})
	if err == nil || !strings.Contains(err.Error(), "unknown oracle") {
		t.Errorf("err = %v, want an unknown oracle error", err)
	}
}
