// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package worker manages a single language worker subprocess.
package worker

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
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

const (
	// shutdownGrace is how long Close waits for a worker to exit after the "exit"
	// request before killing the process.
	shutdownGrace = 5 * time.Second
	// outputTailLines is how much of a worker's own output an error that
	// reports its death quotes.
	outputTailLines = 20
	// outputDrainWait bounds the wait for a dead worker's last output: a child
	// it left running can hold the pipe open.
	outputDrainWait = time.Second
)

// Transport errors: after any of these the worker process is gone or out of
// sync with the runner, and is killed.
var (
	// ErrTimeout means the worker did not answer in time.
	ErrTimeout = errors.New("timeout")
	// ErrExited means the worker's connection closed before it answered: the
	// process exited or crashed.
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
	// Timeout bounds the wait for each answer after ping.
	Timeout time.Duration

	cmd *exec.Cmd
	// exited is closed once the process has exited, with exitErr set.
	exited  chan struct{}
	exitErr error

	// conn carries the protocol; closing it unblocks a reader parked on it.
	conn   io.Closer
	writer *proto.Writer
	// responses delivers what the worker sends, in order, from the one
	// goroutine that reads the connection for the worker's life. gone is
	// closed once the worker is dead, so that goroutine never waits to hand
	// over an answer no request will take.
	responses chan readResult
	gone      chan struct{}

	mu         sync.Mutex
	dead       bool
	deadReason string

	// A lock of its own: mu is held while a request waits for its answer, and
	// a worker blocked writing its output could then never answer.
	outputMu   sync.Mutex
	output     []string
	outputDone chan struct{}
}

// StartInfo describes the worker process to launch.
type StartInfo struct {
	Dir      string
	RunCmd   string
	Language string
	// StartupTimeout bounds connecting and answering ping, apart from Timeout:
	// coming up is a property of the worker's runtime (`dotnet run` loads
	// MSBuild and JITs first), answering one of its code.
	StartupTimeout time.Duration
	Timeout        time.Duration
}

// Start launches the worker subprocess and performs the ping handshake.
func Start(ctx context.Context, info StartInfo) (*Worker, error) {
	dir := info.Dir
	lang := info.Language
	if info.StartupTimeout <= 0 || info.Timeout <= 0 {
		return nil, fmt.Errorf("start %s worker: timeouts must be positive (startup %v, request %v)",
			lang, info.StartupTimeout, info.Timeout)
	}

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

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for the %s worker: %w", lang, err)
	}
	defer func() { _ = ln.Close() }()
	token, err := newToken()
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), proto.AddrEnv+"="+ln.Addr().String(), proto.TokenEnv+"="+token)
	// One pipe for both streams keeps what the worker printed in order. The
	// runner owns its read end, so Wait never closes it under the reader.
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = outW, outW
	err = cmd.Start()
	_ = outW.Close()
	if err != nil {
		_ = outR.Close()
		return nil, fmt.Errorf("start %s worker: %w", lang, err)
	}

	w := &Worker{Language: lang, Dir: dir, Timeout: info.Timeout, cmd: cmd}
	w.watch()
	w.outputDone = make(chan struct{})
	go w.collectOutput(outR)

	conn, br, err := w.accept(ctx, ln, token, info.StartupTimeout)
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("start %s worker: %w", lang, err)
	}
	w.attach(conn, conn, br)

	if err := w.ping(ctx, info.StartupTimeout); err != nil {
		_ = w.Stop()
		if errors.Is(err, ErrExited) {
			err = fmt.Errorf("%w%s", err, w.OutputTail())
		}
		return nil, fmt.Errorf("failed to ping %s worker: %w", lang, err)
	}

	return w, nil
}

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make a worker token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// watch reaps the process once it exits and closes w.exited.
func (w *Worker) watch() {
	w.exited = make(chan struct{})
	go func() {
		w.exitErr = w.cmd.Wait()
		close(w.exited)
	}()
}

func (w *Worker) collectOutput(r io.ReadCloser) {
	defer close(w.outputDone)
	defer func() { _ = r.Close() }()
	s := bufio.NewScanner(r)
	for s.Scan() {
		w.outputMu.Lock()
		w.output = append(w.output, s.Text())
		w.outputMu.Unlock()
	}
}

// accept waits for the worker to connect and send its token, and returns the
// connection with a reader that holds whatever followed the token.
func (w *Worker) accept(
	ctx context.Context, ln net.Listener, token string, timeout time.Duration,
) (net.Conn, *bufio.Reader, error) {
	type result struct {
		conn net.Conn
		br   *bufio.Reader
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			ch <- result{err: err}
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(timeout))
		br := bufio.NewReader(conn)
		line, err := br.ReadString('\n')
		_ = conn.SetReadDeadline(time.Time{})
		switch {
		case err != nil:
			err = fmt.Errorf("read the worker's token: %w", err)
		case strings.TrimRight(line, "\r\n") != token:
			err = fmt.Errorf("a connection to the worker's port sent %q, not the token in %s", strings.TrimSpace(line), proto.TokenEnv)
		}
		if err != nil {
			_ = conn.Close()
			ch <- result{err: err}
			return
		}
		ch <- result{conn: conn, br: br}
	}()

	// Closing the listener ends a pending Accept; a connection the goroutine
	// still delivers is closed unused.
	abandon := func() {
		_ = ln.Close()
		go func() {
			if r := <-ch; r.conn != nil {
				_ = r.conn.Close()
			}
		}()
	}
	select {
	case r := <-ch:
		return r.conn, r.br, r.err
	case <-w.exited:
		abandon()
		status := "exit status 0"
		if w.exitErr != nil {
			status = w.exitErr.Error()
		}
		return nil, nil, fmt.Errorf("worker exited during startup (%s)%s", status, w.OutputTail())
	case <-time.After(timeout):
		abandon()
		return nil, nil, fmt.Errorf("%w: the worker did not connect to %s within %v%s",
			ErrTimeout, proto.AddrEnv, timeout, w.OutputTail())
	case <-ctx.Done():
		abandon()
		return nil, nil, fmt.Errorf("context cancelled: %w", ctx.Err())
	}
}

// OutputTail quotes the last lines the worker printed, for an error that
// reports its death: "; its last output:" and the lines, or "" when it printed
// nothing.
func (w *Worker) OutputTail() string {
	select {
	case <-w.outputDone:
	case <-time.After(outputDrainWait):
	}
	out := w.Output()
	if len(out) == 0 {
		return ""
	}
	out = out[max(0, len(out)-outputTailLines):]
	return "; its last output:\n  " + strings.Join(out, "\n  ")
}

// ping is the startup handshake: it confirms the process came up and speaks the
// same protocol revision as this runner.
func (w *Worker) ping(ctx context.Context, timeout time.Duration) error {
	if err := w.writer.Write(proto.NewPingRequest()); err != nil {
		return err
	}

	resp, err := w.await(ctx, proto.OpPing, "", timeout)
	if err != nil {
		w.killAndMark(err.Error())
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

	resp, err := w.await(ctx, proto.OpBind, "", w.Timeout)
	if err != nil {
		w.killAndMark(fmt.Sprintf("%v while binding %s/%s", err, typ, format))
		return w.withOutputIfExited(err)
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
func (w *Worker) Send(ctx context.Context, req proto.CaseRequest) (*proto.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.dead {
		return nil, fmt.Errorf("worker is dead: %s", w.deadReason)
	}

	if err := w.writer.Write(req); err != nil {
		return nil, fmt.Errorf("%s worker write: %w", w.Language, err)
	}

	resp, err := w.await(ctx, req.RequestOp(), req.RequestID(), w.Timeout)
	if err != nil {
		w.killAndMark(fmt.Sprintf("%v while answering %s", err, req.RequestID()))
		return nil, w.withOutputIfExited(err)
	}
	return resp, nil
}

// withOutputIfExited adds what a dead worker last printed, often its crash
// report, to the error that found it dead. Only this error carries it: the
// reason every later request quotes stays one line.
func (w *Worker) withOutputIfExited(err error) error {
	if !errors.Is(err, ErrExited) {
		return err
	}
	return fmt.Errorf("%w%s", err, w.OutputTail())
}

// attach makes conn, written through out and read through in, the worker's
// protocol connection.
func (w *Worker) attach(conn io.Closer, out io.Writer, in io.Reader) {
	w.conn = conn
	w.writer = proto.NewWriter(out)
	w.responses = make(chan readResult)
	w.gone = make(chan struct{})
	go w.readResponses(proto.NewReader(in))
}

type readResult struct {
	resp *proto.Response
	err  error
}

// readResponses hands each response the worker sends to the request waiting
// for it, until a read fails: a scanner that failed reads nothing more.
func (w *Worker) readResponses(r *proto.Reader) {
	for {
		resp, err := r.Read()
		select {
		case w.responses <- readResult{resp, err}:
		case <-w.gone:
			return
		}
		if err != nil {
			return
		}
	}
}

// await waits for the next response and checks it answers expectOp, and
// expectID unless that is empty: ping and bind carry no id. Any error leaves
// the stream untrustworthy, the worker gone or a late answer bound to be taken
// for the next request's, so the caller kills the worker.
func (w *Worker) await(
	ctx context.Context,
	expectOp proto.Op, expectID string,
	timeout time.Duration,
) (*proto.Response, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-w.responses:
		return checkResponse(r, expectOp, expectID)
	case <-timer.C:
		return nil, fmt.Errorf("%w after %v", ErrTimeout, timeout)
	case <-ctx.Done():
		return nil, fmt.Errorf("context cancelled: %w", ctx.Err())
	}
}

func checkResponse(r readResult, expectOp proto.Op, expectID string) (*proto.Response, error) {
	switch {
	case errors.Is(r.err, io.EOF):
		return nil, ErrExited
	// A worker that dies with a request still unread resets the connection
	// rather than closing it: either way it is gone.
	case errors.As(r.err, new(*net.OpError)):
		return nil, fmt.Errorf("%w: %w", ErrExited, r.err)
	case r.err != nil:
		return nil, r.err
	case expectID != "" && r.resp.ID != expectID:
		return nil, fmt.Errorf("%w (got %q, want %q)", errIDMismatch, r.resp.ID, expectID)
	case r.resp.Op != expectOp:
		return nil, fmt.Errorf("%w (got %q, want %q)", errOpMismatch, r.resp.Op, expectOp)
	}
	return r.resp, nil
}

// markDead records why the worker is dead, which every later request quotes,
// and reports whether it was alive. The caller holds mu, except during Start.
func (w *Worker) markDead(reason string) bool {
	if w.dead {
		return false
	}
	w.dead = true
	w.deadReason = reason
	close(w.gone)
	return true
}

// killAndMark kills the worker process and marks it dead with reason.
func (w *Worker) killAndMark(reason string) {
	if !w.markDead(reason) {
		return
	}
	_ = w.cmd.Process.Kill()
	// A child the worker left running could hold the socket open, so closing
	// it here is what unblocks a read still parked on it.
	_ = w.conn.Close()
}

// Stop sends exit and waits for the process to finish. If the worker does not
// exit within shutdownGrace, it is killed. Stopping a dead worker does nothing.
func (w *Worker) Stop() error {
	w.mu.Lock()
	alive := w.markDead("stopped")
	w.mu.Unlock()
	if !alive {
		return nil
	}

	// A worker that already exited cannot take the request; Wait reports how
	// it ended.
	_ = w.writer.Write(proto.NewExitRequest())
	_ = w.conn.Close()

	select {
	case <-w.exited:
		return w.exitErr
	case <-time.After(shutdownGrace):
		_ = w.cmd.Process.Kill()
		<-w.exited
		return fmt.Errorf("worker %s did not exit within %s; killed: %w", w.Language, shutdownGrace, w.exitErr)
	}
}

// Output returns what the worker printed to stdout and stderr so far, in order.
// The protocol has a connection of its own, so none of it is parsed.
func (w *Worker) Output() []string {
	w.outputMu.Lock()
	defer w.outputMu.Unlock()
	return slices.Clone(w.output)
}
