// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pingOK = `echo '{"op":"ping","protocol_version":5,"domains":{},"status":"OK"}'`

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

// stubCmd writes script and returns the command that runs it. It runs under
// sh rather than being exec'd itself: while a parallel test holds a file open
// for writing, a fork elsewhere inherits that descriptor until its exec, and
// exec'ing a file some process has open for writing fails with ETXTBSY
// (golang/go#22315). sh only reads the script.
func stubCmd(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker.sh")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o644))
	return "sh " + path
}

func startScript(t *testing.T, script string) (*Worker, error) {
	t.Helper()
	w, err := Start(context.Background(), StartInfo{Dir: t.TempDir(), RunCmd: stubCmd(t, script), Language: "stub"}, 5)
	if err == nil {
		t.Cleanup(func() { _ = w.Stop() })
	}
	return w, err
}

func startStub(t *testing.T) *Worker {
	t.Helper()
	w, err := startScript(t, stubScript)
	require.NoError(t, err)
	return w
}

// rawWorker wraps a process that skipped the startup handshake, for tests of
// Send against a stream the worker controls exactly.
func rawWorker(t *testing.T, cmd *exec.Cmd) *Worker {
	t.Helper()
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return &Worker{
		Language: "test",
		cmd:      cmd,
		stdin:    stdin,
		writer:   proto.NewWriter(stdin),
		reader:   proto.NewReader(stdout),
	}
}

var fieldY = conf.FieldType{Base: "struct", Fields: []conf.Field{{Name: "y", Type: conf.FieldType{Base: "string"}}}}

func TestStart_Handshake(t *testing.T) {
	w := startStub(t)
	assert.Equal(t, "stub", w.Language)
	assert.NotNil(t, w.Stderr(), "Stderr() should return a slice, not nil")
}

func TestStart_BadCommand(t *testing.T) {
	_, err := Start(context.Background(), StartInfo{Dir: t.TempDir(), RunCmd: "/nonexistent/worker/binary", Language: "bad"}, 2)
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
			_, err := startScript(t, "#!/bin/sh\nread -r _\necho '"+tc.reply+"'\n")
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
`)
	require.NoError(t, err, "a worker that only skips types must still start")
	assert.ErrorIs(t, w.Bind(context.Background(), fieldY, "user", "binary", 3, false), ErrTypeNotSupported)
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
			err := startStub(t).Bind(context.Background(), fieldY, tc.typ, tc.format, 3, false)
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
	resp, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{"x": 1}), 3)
	require.NoError(t, err)
	assert.Equal(t, proto.StatusOK, resp.Status)
	assert.Equal(t, "deadbeef", resp.Hex)

	resp, err = w.Send(context.Background(), proto.NewDeserializeRequest("t2", "aabb"), 3)
	require.NoError(t, err)
	assert.Equal(t, proto.StatusOK, resp.Status)
	assert.NotNil(t, resp.Data)
}

func TestStoppedWorker(t *testing.T) {
	w := startStub(t)
	require.NoError(t, w.Stop())
	require.NoError(t, w.Stop(), "Stop is idempotent")
	assert.Error(t, w.Bind(context.Background(), fieldY, "order", "binary", 3, false))
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}), 2)
	assert.Error(t, err)
}

func TestSend_ResponseIDMismatch(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", `while read line; do echo '{"id":"wrong","op":"serialize","status":"OK","hex":"aa"}'; done`))
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("correct", map[string]any{}), 2)
	assert.ErrorContains(t, err, "id mismatch")
}

// Serialize and deserialize for one case share an id, so a stale serialize
// response left in the stream would satisfy the id check when the runner is
// waiting for a deserialize. Only the op tells them apart. Without that check
// the response is accepted, carries hex instead of data, and is reported as a
// data mismatch — a stream fault disguised as a conformance failure.
func TestSend_WrongOpSameID(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", `read -r _; echo '{"id":"c1","op":"serialize","status":"OK","hex":"aa"}'; sleep 30`))
	_, err := w.Send(context.Background(), proto.NewDeserializeRequest("c1", "aa"), 2)
	assert.ErrorContains(t, err, "op mismatch")
	assert.True(t, w.dead, "the stream is desynced")
}

func TestSend_Timeout(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", "sleep 10"))
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}), 1)
	assert.Error(t, err)
	assert.True(t, w.dead)
}

// A worker that exits mid-request is dead, and every later request says which
// request it died on.
func TestSend_CrashMidRequest(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", "read line; exit 1"))
	_, err := w.Send(context.Background(), proto.NewSerializeRequest("t1", map[string]any{}), 2)
	assert.ErrorIs(t, err, ErrExited)
	assert.True(t, w.dead)
	_, err = w.Send(context.Background(), proto.NewSerializeRequest("t2", map[string]any{}), 2)
	assert.ErrorContains(t, err, "worker is dead: worker exited while answering t1")
}

func TestSend_ContextCancelInterruptsWait(t *testing.T) {
	w := rawWorker(t, exec.Command("sh", "-c", "sleep 30"))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()
	_, err := w.Send(ctx, proto.NewSerializeRequest("t1", map[string]any{}), 30)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second, "cancellation should interrupt the wait well before the 30s timeout")
	assert.True(t, w.dead)
}

// If a timed-out bind did not kill the worker, its abandoned reader goroutine
// would race a later request on the shared scanner.
func TestBind_TimeoutMarksWorkerDead(t *testing.T) {
	w, err := startScript(t, "#!/bin/sh\nread line\n"+pingOK+"\nsleep 30\n")
	require.NoError(t, err)

	require.Error(t, w.Bind(context.Background(), fieldY, "order", "binary", 1, false))
	assert.True(t, w.dead)
	assert.ErrorContains(t, w.Bind(context.Background(), fieldY, "order", "binary", 1, false), "dead",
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
`)
			require.NoError(t, err)
			err = w.Bind(context.Background(), schema, "thing", "binary", 3, false)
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
