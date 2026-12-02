// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package worker manages a single language worker subprocess.
package worker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/idl"
	"github.com/chengxilo/serify/internal/proto"
)

// shutdownGrace is how long Close waits for a worker to exit after the "exit"
// request before killing the process.
const shutdownGrace = 5 * time.Second

// Fatal transport errors: after any of these the worker process is gone or out
// of sync with the runner, and is killed (see markFatal).
var (
	// ErrTimeout means the worker did not answer in time.
	ErrTimeout = errors.New("timeout")
	// ErrExited means the worker's stdout closed before it answered: the process
	// exited or crashed.
	ErrExited     = errors.New("worker exited")
	errIDMismatch = errors.New("response id mismatch")
	errOpMismatch = errors.New("response op mismatch")
)

// ErrTypeNotSupported means the worker answered bind with SKIPPED: it is
// running fine but does not implement that (type, format). Only Bind returns
// it.
var ErrTypeNotSupported = errors.New("worker does not support this type/format")

// UnsupportedKindsError means the worker answered bind with UNSUPPORTED: its
// library does not implement Kinds, which the schema holds.
type UnsupportedKindsError struct {
	Kinds []string
}

func (e *UnsupportedKindsError) Error() string {
	return "the worker's library does not implement " + strings.Join(e.Kinds, ", ")
}

// Worker represents a running language worker process.
type Worker struct {
	Language string
	Dir      string
	// Domains is what the worker's library reported in ping it can hold of
	// each scalar type it cannot hold whole.
	Domains conf.Domains

	cmd   *exec.Cmd
	stdin io.WriteCloser

	writer *proto.Writer
	reader *proto.Reader

	mu          sync.Mutex
	stderrLines []string
	dead        bool
	deadReason  string
}

// StartInfo describes the worker process to launch.
type StartInfo struct {
	Dir      string
	RunCmd   string
	Language string
}

// Start launches the worker subprocess and performs the ping handshake.
func Start(ctx context.Context, info StartInfo, timeoutSec int) (*Worker, error) {
	dir := info.Dir
	lang := info.Language

	parts := strings.Fields(info.RunCmd)
	if len(parts) == 0 {
		return nil, fmt.Errorf("empty run command for %s", lang)
	}

	// On Windows, native binaries need .exe; if the bare path doesn't exist, try appending it.
	if runtime.GOOS == "windows" {
		bin := parts[0]
		absbin := bin
		if !filepath.IsAbs(bin) {
			absbin = filepath.Join(dir, bin)
		}
		if _, err := os.Stat(absbin); os.IsNotExist(err) {
			if _, err2 := os.Stat(absbin + ".exe"); err2 == nil {
				parts[0] = bin + ".exe"
			}
		}
	}

	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	cmd.Dir = dir

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s worker: %w", lang, err)
	}

	w := &Worker{
		Language: lang,
		Dir:      dir,
		cmd:      cmd,
		stdin:    stdin,
		writer:   proto.NewWriter(stdin),
		reader:   proto.NewReader(stdout),
	}

	go func() {
		s := bufio.NewScanner(stderr)
		for s.Scan() {
			w.mu.Lock()
			w.stderrLines = append(w.stderrLines, s.Text())
			w.mu.Unlock()
		}
	}()

	if err := w.ping(ctx, timeoutSec); err != nil {
		_ = w.Stop()
		return nil, fmt.Errorf("failed to ping %s worker: %w", lang, err)
	}

	return w, nil
}

// ping is the startup handshake: it confirms the process came up and speaks the
// same protocol revision as this runner.
func (w *Worker) ping(ctx context.Context, timeoutSec int) error {
	if err := w.writer.Write(proto.NewPingRequest()); err != nil {
		return err
	}

	resp, err := w.readWithTimeout(ctx, proto.OpPing, "", timeoutSec)
	if err != nil {
		w.markFatal(err)
		return err
	}
	if resp.Status == proto.StatusError {
		return errors.New(resp.Error)
	}
	if resp.Status != proto.StatusOK {
		return fmt.Errorf("ping answered with status %q; only %q is valid",
			resp.Status, proto.StatusOK)
	}
	if resp.ProtocolVersion == nil {
		return errors.New("worker reported no protocol_version in its ping response")
	}
	if *resp.ProtocolVersion != proto.ProtocolVersion {
		return fmt.Errorf("protocol version mismatch: worker library speaks %d, "+
			"this serify needs %d — rebuild the worker against the appropriate library",
			*resp.ProtocolVersion, proto.ProtocolVersion)
	}
	if resp.Domains == nil {
		return errors.New("worker reported no domains in its ping response; " +
			"a library that holds every value of every type reports {}")
	}
	w.Domains = make(conf.Domains, len(resp.Domains))
	for scalar, src := range resp.Domains {
		r, err := idl.ParseDomain(scalar, src)
		if err != nil {
			return fmt.Errorf("ping: domain of %s %q: %w", scalar, src, err)
		}
		w.Domains[scalar] = r
	}
	return nil
}

// Bind points the worker at one (type, format) and its schema: once it returns,
// the worker's serialize and deserialize operate on that pair. The runner sends
// one Bind per (type, format) group in the suite, so a single process handles
// every type in turn. When audit is true, the worker enables unsafe-behaviour
// detection checks. Cancelling ctx interrupts the wait for the worker's response.
//
// A worker that does not implement the pair answers SKIPPED, which comes back as
// ErrTypeNotSupported — a declaration, not a failure. One whose library lacks a
// kind the schema holds answers UNSUPPORTED, which comes back as an
// *UnsupportedKindsError.
func (w *Worker) Bind(
	ctx context.Context,
	schema conf.FieldType,
	typ string,
	format string,
	timeoutSec int,
	audit bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.dead {
		return fmt.Errorf("worker is dead: %s", w.deadReason)
	}
	if typ == "" {
		return errors.New("bind requires a type")
	}
	if format == "" {
		return errors.New("bind requires a format")
	}

	req := proto.NewBindRequest(schema, typ, format, audit)
	if err := w.writer.Write(req); err != nil {
		return err
	}

	resp, err := w.readWithTimeout(ctx, proto.OpBind, "", timeoutSec)
	if err != nil {
		w.markFatal(fmt.Errorf("%w while binding %s/%s", err, typ, format))
		return err
	}
	switch resp.Status {
	case proto.StatusOK:
		return nil
	case proto.StatusError:
		return errors.New(resp.Error)
	case proto.StatusSkipped:
		if resp.Reason == "" {
			return ErrTypeNotSupported
		}
		return fmt.Errorf("%w: %s", ErrTypeNotSupported, resp.Reason)
	case proto.StatusUnsupported:
		return unsupportedKinds(resp.Kinds, schema)
	}
	return fmt.Errorf("bind answered with unknown status %q", resp.Status)
}

// unsupportedKinds checks an UNSUPPORTED answer: a kind the schema does not
// hold is the library misreading the schema, not a gap in it.
func unsupportedKinds(kinds []string, schema conf.FieldType) error {
	if len(kinds) == 0 {
		return errors.New("bind answered UNSUPPORTED without naming a kind")
	}
	held := conf.KindsIn(schema)
	for _, k := range kinds {
		if !slices.Contains(held, k) {
			return fmt.Errorf("bind answered UNSUPPORTED naming kind %q, which the schema does not hold (it holds %s)",
				k, strings.Join(held, ", "))
		}
	}
	return &UnsupportedKindsError{Kinds: kinds}
}

// Send sends a case request and waits for its response. Cancelling ctx
// interrupts the wait for the worker's response.
func (w *Worker) Send(ctx context.Context, req proto.CaseRequest, timeoutSec int) (*proto.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.dead {
		return nil, fmt.Errorf("worker is dead: %s", w.deadReason)
	}

	if err := w.writer.Write(req); err != nil {
		return nil, fmt.Errorf("%s worker write: %w", w.Language, err)
	}

	resp, err := w.readWithTimeout(ctx, req.RequestOp(), req.RequestID(), timeoutSec)
	if err != nil {
		w.markFatal(fmt.Errorf("%w while answering %s", err, req.RequestID()))
	}
	return resp, err
}

// markFatal kills the worker and marks it dead when err means the response
// stream can no longer be trusted: the worker exited, a timeout abandoned the
// reader goroutine mid-read, or an id/op mismatch means the two sides are
// desynced. Killing the process unblocks that reader so a later request cannot
// race it.
func (w *Worker) markFatal(err error) {
	if errors.Is(err, ErrExited) || errors.Is(err, ErrTimeout) || errors.Is(err, errIDMismatch) ||
		errors.Is(err, errOpMismatch) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		w.killAndMark(err.Error())
	}
}

// readWithTimeout reads one response and checks it answers expectOp, and
// expectID unless that is empty: ping and bind carry no id.
func (w *Worker) readWithTimeout(
	ctx context.Context,
	expectOp proto.Op, expectID string,
	timeoutSec int,
) (*proto.Response, error) {
	type result struct {
		resp *proto.Response
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		resp, err := w.reader.Read()
		ch <- result{resp, err}
	}()

	select {
	case r := <-ch:
		if errors.Is(r.err, io.EOF) {
			return nil, ErrExited
		}
		if r.err != nil {
			return nil, r.err
		}
		if expectID != "" && r.resp.ID != expectID {
			return nil, fmt.Errorf("%w (got %q, want %q)", errIDMismatch, r.resp.ID, expectID)
		}
		if r.resp.Op != expectOp {
			return nil, fmt.Errorf("%w (got %q, want %q)", errOpMismatch, r.resp.Op, expectOp)
		}
		return r.resp, nil
	case <-time.After(time.Duration(timeoutSec) * time.Second):
		return nil, fmt.Errorf("%w after %ds", ErrTimeout, timeoutSec)
	case <-ctx.Done():
		return nil, fmt.Errorf("context cancelled: %w", ctx.Err())
	}
}

// killAndMark kills the worker process and marks it dead with reason.
func (w *Worker) killAndMark(reason string) {
	if w.dead {
		return
	}
	w.dead = true
	w.deadReason = reason
	_ = w.cmd.Process.Kill()
	// Reap asynchronously: Wait also closes the stdout pipe, which unblocks any
	// reader goroutine still parked on it.
	go func() { _ = w.cmd.Wait() }()
}

// Stop sends exit and waits for the process to finish. If the worker does not
// exit within shutdownGrace, it is killed. Stopping a dead worker does nothing.
func (w *Worker) Stop() error {
	w.mu.Lock()
	if w.dead {
		w.mu.Unlock()
		return nil
	}
	w.dead = true
	w.deadReason = "stopped"
	w.mu.Unlock()

	// A worker that already exited cannot take the request; Wait reports how
	// it ended.
	_ = w.writer.Write(proto.NewExitRequest())
	_ = w.stdin.Close()

	done := make(chan error, 1)
	go func() {
		done <- w.cmd.Wait()
	}()

	select {
	case err := <-done:
		return err
	case <-time.After(shutdownGrace):
		_ = w.cmd.Process.Kill()
		return fmt.Errorf("worker %s did not exit within %s; killed: %w", w.Language, shutdownGrace, <-done)
	}
}

// Stderr returns collected stderr output.
func (w *Worker) Stderr() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, len(w.stderrLines))
	copy(out, w.stderrLines)
	return out
}
