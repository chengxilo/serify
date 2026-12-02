// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! A worker on Lighthouse's SSZ crates: every phase0 container, its encoding
//! and decoding as the ssz format, and its hash_tree_root as the one-way
//! ssz_root format.

mod bridge;
mod types;

use serify::{run_suite, Format, SerifyModel, Suite, Type};
use ssz::{Decode, Encode};
use tree_hash::TreeHash;

use crate::types::*;

fn ssz_type<T: SerifyModel + Encode + Decode + TreeHash + 'static>() -> Type {
    Type::new()
        .with_format(
            "ssz",
            Format::model::<T>()
                .serializer(|v: &T| Ok(v.as_ssz_bytes()))
                .deserializer(|b: &[u8]| T::from_ssz_bytes(b).map_err(|e| format!("{e:?}"))),
        )
        .with_format(
            "ssz_root",
            Format::model::<T>().serializer(|v: &T| Ok(v.tree_hash_root().to_vec())),
        )
}

fn main() {
    run_suite(
        Suite::new()
            .with_type("aggregate_and_proof", ssz_type::<AggregateAndProof>())
            .with_type("attestation", ssz_type::<Attestation>())
            .with_type("attestation_data", ssz_type::<AttestationData>())
            .with_type("attester_slashing", ssz_type::<AttesterSlashing>())
            .with_type("beacon_block", ssz_type::<BeaconBlock>())
            .with_type("beacon_block_body", ssz_type::<BeaconBlockBody>())
            .with_type("beacon_block_header", ssz_type::<BeaconBlockHeader>())
            .with_type("beacon_state", ssz_type::<BeaconState>())
            .with_type("checkpoint", ssz_type::<Checkpoint>())
            .with_type("deposit", ssz_type::<Deposit>())
            .with_type("deposit_data", ssz_type::<DepositData>())
            .with_type("deposit_message", ssz_type::<DepositMessage>())
            .with_type("eth_1_block", ssz_type::<Eth1Block>())
            .with_type("eth_1_data", ssz_type::<Eth1Data>())
            .with_type("fork", ssz_type::<Fork>())
            .with_type("fork_data", ssz_type::<ForkData>())
            .with_type("historical_batch", ssz_type::<HistoricalBatch>())
            .with_type("indexed_attestation", ssz_type::<IndexedAttestation>())
            .with_type("pending_attestation", ssz_type::<PendingAttestation>())
            .with_type("proposer_slashing", ssz_type::<ProposerSlashing>())
            .with_type(
                "signed_aggregate_and_proof",
                ssz_type::<SignedAggregateAndProof>(),
            )
            .with_type("signed_beacon_block", ssz_type::<SignedBeaconBlock>())
            .with_type(
                "signed_beacon_block_header",
                ssz_type::<SignedBeaconBlockHeader>(),
            )
            .with_type("signed_voluntary_exit", ssz_type::<SignedVoluntaryExit>())
            .with_type("signing_data", ssz_type::<SigningData>())
            .with_type("validator", ssz_type::<Validator>())
            .with_type("voluntary_exit", ssz_type::<VoluntaryExit>()),
    );
}
