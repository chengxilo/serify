// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/chengxilo/serify/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pingOK = `echo '{"op":"ping","protocol_version":3,"domains":{},"status":"OK"}'`

// stubScript answers ping, bind (an ERROR unless type and format are both
// set), serialize and deserialize with canned OK responses.
const stubScript = `#!/bin/sh
while read line; do
  op=$(echo "$line" | sed 's/.*"op":"\([^"]*\)".*/\1/')
  id=$(echo "$line" | sed 's/.*"id":"\([^"]*\)".*/\1/')
  case "$op" in
    ping) ` + pingOK + ` ;;
    bind)
      type=$(echo "$line" | sed 's/.*"type":"\([^"]*\)".*/\1/')
      format=$(echo "$line" | sed 's/.*"format":"\([^"]*\)".*/\1/')
      if [ -z "$type" ] || [ -z "$format" ]; then
        echo '{"op":"bind","status":"ERROR","error":"type and format required"}'
      else
        echo '{"op":"bind","status":"OK"}'
      fi ;;
    serialize) echo "{\"id\":\"$id\",\"op\":\"serialize\",\"status\":\"OK\",\"hex\":\"deadbeef\"}" ;;
    deserialize) echo "{\"id\":\"$id\",\"op\":\"deserialize\",\"status\":\"OK\",\"data\":{\"x\":1}}" ;;
    exit) exit 0 ;;
  esac
done
`

func startScript(t *testing.T, script string, timeout time.Duration) (*Worker, error) {
	t.Helper()
	w, err := Start(context.Background(), StartInfo{Dir: t.TempDir(), RunCmd: testutil.StubCommand(t, script), Language: "stub",
		StartupTimeout: 5 * time.Second, Timeout: timeout})
	if err == nil {
		t.Cleanup(func() { _ = w.Stop() })
	}
	return w, err
}

func startStub(t *testing.T) *Worker {
	t.Helper()
	w, err := startScript(t, stubScript, 3*time.Second)
	require.NoError(t, err)
	return w
}

// rawWorker wraps a process that skipped the startup handshake, for tests of
// Send against a stream the worker controls exactly.
func rawWorker(t *testing.T, cmd *exec.Cmd, timeout time.Duration) *Worker {
	t.Helper()
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	w := &Worker{Language: "test", Timeout: timeout, cmd: cmd, outputDone: make(chan struct{})}
	close(w.outputDone)
	w.watch()
	w.attach(stdin, stdin, stdout)
	return w
}

var fieldY = conf.FieldType{Base: "struct", Fields: []conf.Field{{Name: "y", Type: conf.FieldType{Base: "string"}}}}

func TestStart_Handshake(t *testing.T) {
	w := startStub(t)
	assert.Equal(t, "stub", w.Language)
}

func TestStart_BadCommand(t *testing.T) {
	_, err := Start(context.Background(), StartInfo{Dir: t.TempDir(), RunCmd: "/nonexistent/worker/binary", Language: "bad",
		StartupTimeout: 2 * time.Second, Timeout: 2 * time.Second})
	assert.Error(t, err)
}

func TestPing_Version(t *testing.T) {
	tests := map[string]struct {
		reply string
		want  []string
	}{
		// Both numbers belong in the message: neither alone tells you what to rebuild.
		"mismatch": {`{"op":"ping","status":"OK","protocol_version":99}`, []string{"protocol version mismatch", "99", strconv.Itoa(proto.ProtocolVersion)}},
		"missing":  {`{"op":"ping","status":"OK"}`, []string{"protocol_version"}},
		"no domains": {`{"op":"ping","status":"OK","protocol_version":` + strconv.Itoa(proto.ProtocolVersion) + `}`,
			[]string{"no domains"}},
		"bad domain": {`{"op":"ping","status":"OK","protocol_version":` + strconv.Itoa(proto.ProtocolVersion) + `,"domains":{"uint8":"[finite]"}}`,
			[]string{"domain of uint8", "constrains a float"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := startScript(t, "#!/bin/sh\nread -r _\necho '"+tc.reply+"'\n", 3*time.Second)
			require.Error(t, err)
			for _, s := range tc.want {
				assert.ErrorContains(t, err, s)
			}
		})
	}
}

// Startup must not bind a type: ping names none, so a worker that would skip
// every type in the suite still starts. The skip surfaces at Bind, where it is
// a recorded skip rather than a startup failure.
func TestStart_BindsNoTypeOrFormat(t *testing.T) {
	w, err := startScript(t, `#!/bin/sh
while read line; do
  case "$line" in
    *'"op":"ping"'*) `+pingOK+` ;;
    *'"op":"bind"'*) echo '{"op":"bind","status":"SKIPPED"}' ;;
  esac
done
`, 3*time.Second)
	require.NoError(t, err, "a worker that only skips types must still start")
	assert.ErrorIs(t, w.Bind(context.Background(), fieldY, "user", "binary", false), ErrTypeNotSupported)
}

func TestBind(t *testing.T) {
	tests := map[string]struct {
		typ, format string
		wantErr     string
	}{
		"ok": {"order", "binary", ""},
		// Only ping may name neither type nor format.
		"no type":   {"", "binary", "type"},
		"no format": {"user", "", "format"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := startStub(t).Bind(context.Background(), fieldY, tc.typ, tc.format, false)
			if tc.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tc.wantErr)
			}
		})
	}
}

func TestSend_OK(t *testing.T) {
	w := startStub(t)
	resp, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{"x": 1}))
	require.NoError(t, err)
	assert.Equal(t, proto.StatusOK, resp.Status)
	assert.Equal(t, "deadbeef", resp.Hex)

	resp, err = w.Send(context.Background(), proto.NewDeserializeRequest("t2", "aabb"))
	require.NoError(t, err)
	assert.Equal(t, proto.StatusOK, resp.Status)
	assert.NotNil(t, resp.Data)
}

func TestStoppedWorker(t *testing.T) {
	w := startStub(t)
	require.NoError(t, w.Stop())
	require.NoError(t, w.Stop(), "Stop is idempotent")
	assert.Error(t, w.Bind(context.Background(), fieldY, "order", "binary", false))
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	assert.Error(t, err)
}

func TestSend_ResponseIDMismatch(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", `while read line; do echo '{"id":"wrong","op":"serialize","status":"OK","hex":"aa"}'; done`), 2*time.Second)
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("correct", map[string]any{}))
	assert.ErrorContains(t, err, "id mismatch")
}

// Serialize and deserialize for one case share an id, so a stale serialize
// response left in the stream would satisfy the id check when the runner is
// waiting for a deserialize. Only the op tells them apart. Without that check
// the response is accepted, carries hex instead of data, and is reported as a
// data mismatch — a stream fault disguised as a conformance failure.
func TestSend_WrongOpSameID(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", `read -r _; echo '{"id":"c1","op":"serialize","status":"OK","hex":"aa"}'; sleep 30`), 2*time.Second)
	_, err := w.Send(context.Background(), proto.NewDeserializeRequest("c1", "aa"))
	assert.ErrorContains(t, err, "op mismatch")
	assert.True(t, w.dead, "the stream is desynced")
}

// After a line that is not a response, no later line can be trusted to answer
// the request it seems to: the worker is dead.
func TestSend_MalformedResponse(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", `read -r _; echo 'Warning: not JSON'; sleep 30`), 2*time.Second)
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	assert.ErrorIs(t, err, proto.ErrMalformed)
	assert.ErrorContains(t, err, "line: Warning: not JSON")
	assert.True(t, w.dead)
	_, err = w.Send(context.Background(), proto.NewSerializeRequest("t2", map[string]any{}))
	assert.ErrorContains(t, err, "worker is dead: malformed worker response")
}

// A line past the reader's limit ends the stream: the scanner reads nothing
// after it, so the worker is dead rather than failing every later request.
func TestSend_ResponseTooLong(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", `read -r _; head -c 5000000 /dev/zero | tr '\0' a; echo; sleep 30`), 5*time.Second)
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	assert.ErrorIs(t, err, bufio.ErrTooLong)
	assert.True(t, w.dead)
	_, err = w.Send(context.Background(), proto.NewSerializeRequest("t2", map[string]any{}))
	assert.ErrorContains(t, err, "worker is dead: bufio.Scanner: token too long while answering t1")
}

func TestSend_Timeout(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", "sleep 10"), 1*time.Second)
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	assert.Error(t, err)
	assert.True(t, w.dead)
}

// A worker that exits mid-request is dead, and every later request says which
// request it died on.
func TestSend_CrashMidRequest(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", "read line; exit 1"), 2*time.Second)
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	assert.ErrorIs(t, err, ErrExited)
	assert.True(t, w.dead)
	_, err = w.Send(context.Background(), proto.NewSerializeRequest("t2", map[string]any{}))
	assert.ErrorContains(t, err, "worker is dead: worker exited while answering t1")
}

func TestSend_ContextCancelInterruptsWait(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", "sleep 30"), 30*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()
	_, err := w.Send(ctx, proto.NewSerializeRequest("t1", map[string]any{}))
	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second, "cancellation should interrupt the wait well before the 30s timeout")
	assert.True(t, w.dead)
}

// If a timed-out bind did not kill the worker, its late answer would be taken
// for the answer to the next request.
func TestBind_TimeoutMarksWorkerDead(t *testing.T) {
	w, err := startScript(t, "#!/bin/sh\nread line\n"+pingOK+"\nsleep 30\n", time.Second)
	require.NoError(t, err)

	require.Error(t, w.Bind(context.Background(), fieldY, "order", "binary", false))
	assert.True(t, w.dead)
	assert.ErrorContains(t, w.Bind(context.Background(), fieldY, "order", "binary", false), "dead",
		"a later bind must refuse at once instead of racing the abandoned reader")
}

// UNSUPPORTED names kinds the schema holds; naming none, or one it does not
// hold, is the library misreading the schema.
func TestBind_Unsupported(t *testing.T) {
	schema := conf.FieldType{Base: "struct", Fields: []conf.Field{{Name: "tags", Type: conf.FieldType{Base: "list", Elem: &conf.FieldType{Base: "string"}}}}}
	tests := map[string]struct {
		kinds   string
		want    []string
		wantErr string
	}{
		"kinds the schema holds":  {`["list","string"]`, []string{"list", "string"}, ""},
		"no kind":                 {`[]`, nil, "without naming a kind"},
		"a kind it does not hold": {`["int"]`, nil, `naming kind "int", which the schema does not hold (it holds list, string, struct)`},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			w, err := startScript(t, `#!/bin/sh
read -r _
`+pingOK+`
read -r _
echo '{"op":"bind","status":"UNSUPPORTED","kinds":`+tc.kinds+`}'
cat >/dev/null
`, 3*time.Second)
			require.NoError(t, err)
			err = w.Bind(context.Background(), schema, "thing", "binary", false)
			if tc.wantErr != "" {
				assert.ErrorContains(t, err, tc.wantErr)
				return
			}
			var unsupported *UnsupportedKindsError
			require.ErrorAs(t, err, &unsupported)
			assert.Equal(t, tc.want, unsupported.Kinds)
		})
	}
}

// startRaw runs script with no prelude, for tests of a worker that never
// connects or connects wrongly.
func startRaw(t *testing.T, script string, startupTimeout time.Duration) error {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker.sh")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o644))
	w, err := Start(context.Background(), StartInfo{Dir: t.TempDir(), RunCmd: "bash " + path, Language: "raw",
		StartupTimeout: startupTimeout, Timeout: time.Second})
	if err == nil {
		_ = w.Stop()
	}
	return err
}

// A worker that dies before it connects fails at once, quoting what it printed
// on either stream.
func TestStart_ExitsBeforeConnecting(t *testing.T) {
	start := time.Now()
	err := startRaw(t, "echo 'on stdout'\necho 'on stderr' >&2\nexit 3\n", 30*time.Second)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 10*time.Second, "an exit must not wait out the startup timeout")
	assert.ErrorContains(t, err, "exited during startup (exit status 3)")
	assert.ErrorContains(t, err, "on stdout\n  on stderr")
}

func TestStart_ExitsCleanlyBeforeConnecting(t *testing.T) {
	assert.ErrorContains(t, startRaw(t, "exit 0\n", 30*time.Second), "exited during startup (exit status 0)")
}

func TestStart_NeverConnects(t *testing.T) {
	err := startRaw(t, "echo waiting\nsleep 30\n", 1*time.Second)
	assert.ErrorIs(t, err, ErrTimeout)
	assert.ErrorContains(t, err, "did not connect to "+proto.AddrEnv)
	assert.ErrorContains(t, err, "waiting")
}

func TestStart_WrongToken(t *testing.T) {
	err := startRaw(t, `exec 3<>"/dev/tcp/${SERIFY_ADDR%:*}/${SERIFY_ADDR##*:}"
echo not-the-token >&3
sleep 30
`, 5*time.Second)
	assert.ErrorContains(t, err, `sent "not-the-token", not the token in `+proto.TokenEnv)
}

// A worker that connects and then dies says so with its output, like one that
// never connected, whether it read the ping first (the connection closes) or
// died with it unread (the connection resets).
func TestStart_ExitsAfterConnecting(t *testing.T) {
	for name, before := range map[string]string{"closes": "read -r _", "resets": "sleep 0.5"} {
		t.Run(name, func(t *testing.T) {
			_, err := startScript(t, before+"\necho 'panic: boom' >&2\nexit 2\n", 3*time.Second)
			assert.ErrorIs(t, err, ErrExited)
			assert.ErrorContains(t, err, "panic: boom")
		})
	}
}

// Output collection must not wait on the lock a request holds: a worker that
// prints more than a pipe buffer while answering would block on the write and
// never answer.
func TestSend_LoudWorker(t *testing.T) {
	w, err := startScript(t, `while read line; do
  case "$line" in
    *'"op":"ping"'*) `+pingOK+` ;;
    *'"op":"serialize"'*)
      { head -c 1000000 /dev/zero | tr '\0' 'x' | fold -w 100; echo; } >&2
      echo '{"id":"t1","op":"serialize","status":"OK","hex":"aa"}' ;;
  esac
done
`, 5*time.Second)
	require.NoError(t, err)
	resp, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	require.NoError(t, err)
	assert.Equal(t, "aa", resp.Hex)
	assert.Eventually(t, func() bool { return len(w.Output()) == 10000 }, 5*time.Second, 10*time.Millisecond)
}

// The request a worker dies on reports what it last printed, often its crash
// report; every later request says only that it is dead.
func TestSend_CrashQuotesOutput(t *testing.T) {
	w, err := startScript(t, `while read line; do
  case "$line" in
    *'"op":"ping"'*) `+pingOK+` ;;
    *'"op":"serialize"'*) echo 'panic: index out of range' >&2; exit 2 ;;
  esac
done
`, 5*time.Second)
	require.NoError(t, err)
	_, err = w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}))
	assert.ErrorIs(t, err, ErrExited)
	assert.ErrorContains(t, err, "its last output:\n  panic: index out of range")

	_, err = w.Send(context.Background(), proto.NewSerializeRequest("t2", map[string]any{}))
	assert.EqualError(t, err, "worker is dead: worker exited while answering t1")
}
