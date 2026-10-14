// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import "github.com/chengxilo/serify/lib/go/serify"

func main() {
	serify.Run(serify.Suite{
		Types: map[string]serify.Type{
			"all_types": {
				Model: &AllTypes{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*AllTypes).MarshalBinary,
						Deserializer: (*AllTypes).UnmarshalBinary,
					},
					"json": {
						Serializer:   marshalJSON,
						Deserializer: unmarshalJSON,
					},
					// Same bytes minus the map sort; the deserializer is shared
					// because reading never cared about entry order.
					"binary_unordered": {
						Serializer:   (*AllTypes).MarshalBinaryUnordered,
						Deserializer: (*AllTypes).UnmarshalBinary,
					},
				},
			},
		},
	})
}
