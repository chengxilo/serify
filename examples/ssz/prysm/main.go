// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// A worker on Prysm's own SSZ code: every phase0 container in its v1alpha1
// protos, built with the minimal tag for the minimal preset, encoded and
// decoded as the ssz format and hashed as the one-way ssz_root format.
package main

import (
	ethpb "github.com/OffchainLabs/prysm/v7/proto/prysm/v1alpha1"

	"github.com/chengxilo/serify/lib/go/serify"
)

type container interface {
	MarshalSSZ() ([]byte, error)
	UnmarshalSSZ([]byte) error
	HashTreeRoot() ([32]byte, error)
}

// The containers by the suite's name for them, as Prysm's own ssz_static runner
// pairs them. Prysm has no Eth1Block: its runner skips the type as unused.
var containers = map[string]func() container{
	"aggregate_and_proof":        func() container { return &ethpb.AggregateAttestationAndProof{} },
	"attestation":                func() container { return &ethpb.Attestation{} },
	"attestation_data":           func() container { return &ethpb.AttestationData{} },
	"attester_slashing":          func() container { return &ethpb.AttesterSlashing{} },
	"beacon_block":               func() container { return &ethpb.BeaconBlock{} },
	"beacon_block_body":          func() container { return &ethpb.BeaconBlockBody{} },
	"beacon_block_header":        func() container { return &ethpb.BeaconBlockHeader{} },
	"beacon_state":               func() container { return &ethpb.BeaconState{} },
	"checkpoint":                 func() container { return &ethpb.Checkpoint{} },
	"deposit":                    func() container { return &ethpb.Deposit{} },
	"deposit_data":               func() container { return &ethpb.Deposit_Data{} },
	"deposit_message":            func() container { return &ethpb.DepositMessage{} },
	"eth_1_data":                 func() container { return &ethpb.Eth1Data{} },
	"fork":                       func() container { return &ethpb.Fork{} },
	"fork_data":                  func() container { return &ethpb.ForkData{} },
	"historical_batch":           func() container { return &ethpb.HistoricalBatch{} },
	"indexed_attestation":        func() container { return &ethpb.IndexedAttestation{} },
	"pending_attestation":        func() container { return &ethpb.PendingAttestation{} },
	"proposer_slashing":          func() container { return &ethpb.ProposerSlashing{} },
	"signed_aggregate_and_proof": func() container { return &ethpb.SignedAggregateAttestationAndProof{} },
	"signed_beacon_block":        func() container { return &ethpb.SignedBeaconBlock{} },
	"signed_beacon_block_header": func() container { return &ethpb.SignedBeaconBlockHeader{} },
	"signed_voluntary_exit":      func() container { return &ethpb.SignedVoluntaryExit{} },
	"signing_data":               func() container { return &ethpb.SigningData{} },
	"validator":                  func() container { return &ethpb.Validator{} },
	"voluntary_exit":             func() container { return &ethpb.VoluntaryExit{} },
}

func formats(newContainer func() container) map[string]serify.Format {
	build := func(fm *serify.FieldMap) (container, error) {
		c := newContainer()
		return c, fromFieldMap(c, fm)
	}
	return map[string]serify.Format{
		"ssz": {
			Serializer: func(fm *serify.FieldMap) ([]byte, error) {
				c, err := build(fm)
				if err != nil {
					return nil, err
				}
				return c.MarshalSSZ()
			},
			Deserializer: func(b []byte) (*serify.FieldMap, error) {
				c := newContainer()
				if err := c.UnmarshalSSZ(b); err != nil {
					return nil, err
				}
				return toFieldMap(c), nil
			},
		},
		"ssz_root": {
			Serializer: func(fm *serify.FieldMap) ([]byte, error) {
				c, err := build(fm)
				if err != nil {
					return nil, err
				}
				root, err := c.HashTreeRoot()
				return root[:], err
			},
		},
	}
}

func main() {
	types := make(map[string]serify.Type, len(containers))
	for name, newContainer := range containers {
		types[name] = serify.Type{Formats: formats(newContainer)}
	}
	serify.Run(serify.Suite{Types: types})
}
