// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"github.com/chengxilo/serify/lib/go/serify"
)

type Dumb struct {
	id string
}

func main() {
	serify.Run(serify.Suite{
		Types: map[string]serify.Type{
			"invalid_schema": {
				Model: &Dumb{},
				Formats: map[string]serify.Format{
					"byte": {
						Serializer: func(dumb Dumb) []byte {
							return []byte(dumb.id)
						},
						Deserializer: func(b []byte) Dumb {
							return Dumb{
								id: string(b),
							}
						},
					},
				},
			},
		},
	})
}
