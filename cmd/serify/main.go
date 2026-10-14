// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
)

// version is stamped by the release build with -ldflags "-X main.version=<tag>".
// It is deliberately empty otherwise: resolveVersion recovers the real one.
var version = "dev"

// resolveVersion prefers the stamped version, then the module version the Go
// toolchain records for a `go install`ed binary.
func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return version
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	root := NewRootCmd(resolveVersion())
	root.SetContext(ctx)
	err := root.Execute()

	cancel()
	if err != nil {
		os.Exit(1)
	}
}
