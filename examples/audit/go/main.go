// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"github.com/chengxilo/serify/lib/go/serify"
)

// The worker: one type, three formats, one byte layout.
//
// Run the suite normally and all three formats pass in both languages, because
// they all produce the same bytes. Run it with --audit and two of them report a
// finding. See ../README.md.
//
// The codecs speak the Frame model and never see a FieldMap. Audit is not
// weakened by that: the FieldMap it extracts shares the struct's backing memory.
func main() {
	serify.Run(serify.Suite{
		Types: map[string]serify.Type{
			"frame": {
				Model: &Frame{},
				Formats: map[string]serify.Format{
					// Copies out of the input buffer. The control group.
					"safe": {
						Serializer:   (*Frame).Marshal,
						Deserializer: unmarshalSafe,
					},
					// Aliases the input buffer: faster, and a lifetime
					// constraint the bytes cannot express.
					"fast": {
						Serializer:   (*Frame).Marshal,
						Deserializer: unmarshalFast,
					},
					// Scrubs the caller's payload on the way out.
					"handoff": {
						Serializer:   (*Frame).MarshalHandoff,
						Deserializer: unmarshalSafe,
					},
				},
			},
		},
	})
}
