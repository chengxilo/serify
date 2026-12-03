// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package testutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// stubPrelude connects to the runner the way a worker library does, then makes
// the connection the script's stdin and stdout, so the rest of a stub worker
// speaks the protocol with read and echo. /dev/tcp is a bash feature.
const stubPrelude = `exec 3<>"/dev/tcp/${SERIFY_ADDR%:*}/${SERIFY_ADDR##*:}" || exit 1
exec <&3 >&3 3>&-
echo "$SERIFY_TOKEN"
`

// StubCommand writes script, a stub worker reading requests on stdin and
// answering on stdout, behind the prelude that connects it to the runner, and
// returns the run command for it.
//
// The command runs bash on the script rather than exec'ing it: while a parallel
// test holds a file open for writing, a fork elsewhere inherits that descriptor
// until its exec, and exec'ing a file some process has open for writing fails
// with ETXTBSY (golang/go#22315). bash only reads it.
func StubCommand(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker.sh")
	require.NoError(t, os.WriteFile(path, []byte(stubPrelude+script), 0o644))
	return "bash " + path
}
