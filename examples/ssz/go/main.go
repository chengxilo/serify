// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import "github.com/chengxilo/serify/lib/go/serify"

// The worker: each type and its SSZ codec. The types and the codec, in
// ssz.go, stand in for a consensus client's own.
func main() {
	serify.Run(serify.Suite{Types: map[string]serify.Type{
		"checkpoint": {Model: &Checkpoint{}, Formats: map[string]serify.Format{"ssz": {
			Serializer: (*Checkpoint).MarshalSSZ, Deserializer: (*Checkpoint).UnmarshalSSZ,
		}}},
		"attestation": {Model: &Attestation{}, Formats: map[string]serify.Format{"ssz": {
			Serializer: (*Attestation).MarshalSSZ, Deserializer: (*Attestation).UnmarshalSSZ,
		}}},
		"execution_fee": {Model: &ExecutionFee{}, Formats: map[string]serify.Format{"ssz": {
			Serializer: (*ExecutionFee).MarshalSSZ, Deserializer: (*ExecutionFee).UnmarshalSSZ,
		}}},
	}})
}
