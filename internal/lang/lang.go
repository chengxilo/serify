// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package lang defines the canonical worker-language names used across
// the runner and its tests.
package lang

const (
	Go     = "go"
	Rust   = "rust"
	Java   = "java"
	Elixir = "elixir"
	Cpp    = "cpp"
	CSharp = "csharp"
	Node   = "node"
	Python = "python"
	PHP    = "php"
)

var All = []string{Go, Rust, Python, Node, Java, Cpp, CSharp, Elixir, PHP}
