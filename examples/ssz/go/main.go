// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import "github.com/chengxilo/serify/lib/go/serify"

// The worker: each type, its SSZ codec and, as the one-way ssz_root format, its
// hash_tree_root. The types, the codec (ssz.go) and the root (root.go) stand
// in for a consensus client's own.
func main() {
	serify.Run(serify.Suite{Types: map[string]serify.Type{
		"checkpoint": {Model: &Checkpoint{}, Formats: map[string]serify.Format{"ssz": {
			Serializer: (*Checkpoint).MarshalSSZ, Deserializer: (*Checkpoint).UnmarshalSSZ,
		}, "ssz_root": {Serializer: (*Checkpoint).HashTreeRoot}}},
		"attestation": {Model: &Attestation{}, Formats: map[string]serify.Format{"ssz": {
			Serializer: (*Attestation).MarshalSSZ, Deserializer: (*Attestation).UnmarshalSSZ,
		}, "ssz_root": {Serializer: (*Attestation).HashTreeRoot}}},
		"execution_fee": {Model: &ExecutionFee{}, Formats: map[string]serify.Format{"ssz": {
			Serializer: (*ExecutionFee).MarshalSSZ, Deserializer: (*ExecutionFee).UnmarshalSSZ,
		}}},
	}})
}
