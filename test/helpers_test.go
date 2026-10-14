// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package test

import (
	"github.com/chengxilo/serify/internal/testutil"
)

// resultGrid indexes CSV records as testID -> language -> operation -> record.
type resultGrid = testutil.ResultGrid

// readResultGrid reads a CSV and indexes it (delegates to testutil).
var readResultGrid = testutil.ReadResultGrid

func ptr[T any](v T) *T { return &v }
