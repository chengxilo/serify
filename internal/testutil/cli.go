// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package testutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

const (
	// serifyTimeout only exists to catch a genuinely wedged worker: a cold
	// cargo/npm/mix/dotnet build alone can take minutes, so it must be generous
	// enough never to fire on a slow-but-healthy run.
	serifyTimeout = 10 * time.Minute
	// serifyWaitDelay is the grace period for the CLI's I/O to drain after its
	// context is cancelled, before the process is killed outright.
	serifyWaitDelay = 5 * time.Second
)

var (
	serifyOnce sync.Once
	serifyPath string
	errSerify  error
)

// buildSerify builds the serify CLI once and returns the binary path.
func buildSerify(t *testing.T) string {
	t.Helper()
	serifyOnce.Do(func() {
		// Not t.TempDir(): the binary is cached in package state and reused by
		// every later test, but t.TempDir() is removed when the *first* test to
		// reach this Do() finishes, which would leave the rest pointing at a
		// deleted path. The OS reclaims this dir instead.
		dir, err := os.MkdirTemp("", "serify-cli") //nolint:usetesting // see above
		if err != nil {
			errSerify = err
			return
		}
		bin := filepath.Join(dir, "serify")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		cmd := exec.CommandContext(context.Background(), "go", "build", "-o", bin, "./cmd/serify")
		cmd.Dir = RepoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			errSerify = fmt.Errorf("build serify: %w\n%s", err, out)
			return
		}
		serifyPath = bin
	})
	if errSerify != nil {
		t.Fatalf("%v", errSerify)
	}
	return serifyPath
}

// RunSerify runs the serify CLI, built once per test binary, and returns its
// combined output and exit code. serifyTimeout guards against hung workers; on
// timeout the test fails with the captured output.
func RunSerify(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var all lockedBuffer
	code := runSerify(t, &all, &all, args)
	return all.String(), code
}

// RunSerifyStdout is RunSerify with stdout kept apart, for a test of what a
// consumer of the report reads from it. The combined output is for messages.
func RunSerifyStdout(t *testing.T, args ...string) (stdout, combined string, code int) {
	t.Helper()
	var out bytes.Buffer
	var all lockedBuffer
	code = runSerify(t, io.MultiWriter(&out, &all), &all, args)
	return out.String(), all.String(), code
}

func runSerify(t *testing.T, stdout io.Writer, all *lockedBuffer, args []string) int {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), serifyTimeout)
	defer cancel()

	// #nosec G204 -- the "tainted" argv is the test's own args, and the binary is
	// the serify CLI this package just compiled from the repo under test.
	cmd := exec.CommandContext(ctx, buildSerify(t), args...)
	cmd.Dir = RepoRoot()
	cmd.WaitDelay = serifyWaitDelay
	cmd.Stdout = stdout
	cmd.Stderr = all
	err := cmd.Run()

	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("serify timed out after %s\nOutput: %s", serifyTimeout, all.String())
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		t.Fatalf("failed to execute command: %v\nOutput: %s", err, all.String())
	}
	return 0
}

// lockedBuffer takes both of a command's streams, which exec copies from two
// goroutines when they are different writers.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
