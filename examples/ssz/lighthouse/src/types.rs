// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The phase0 containers, under the minimal preset, as Lighthouse declares
//! them: each derives Lighthouse's SSZ codec (`Encode`, `Decode`) and
//! hash_tree_root (`TreeHash`), and serify's model binding beside them. A
//! signature and a public key are their bytes here, where Lighthouse's own
//! types wrap them in BLS types that check the curve: SSZ encodes both alike.

use serify::SerifyModel;
use ssz_derive::{Decode, Encode};
use ssz_types::typenum::{
    U1024, U1099511627776, U128, U16, U16777216, U2, U2048, U32, U33, U4, U48, U64, U96,
};
use ssz_types::{BitList, BitVector, FixedVector, VariableList};
use tree_hash_derive::TreeHash;

use crate::bridge::{self, Bytes32};

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Fork {
    #[serify(with = "bridge::bytes")]
    pub previous_version: FixedVector<u8, U4>,
    #[serify(with = "bridge::bytes")]
    pub current_version: FixedVector<u8, U4>,
    pub epoch: u64,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct ForkData {
    #[serify(with = "bridge::bytes")]
    pub current_version: FixedVector<u8, U4>,
    #[serify(with = "bridge::bytes")]
    pub genesis_validators_root: FixedVector<u8, U32>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Checkpoint {
    pub epoch: u64,
    #[serify(with = "bridge::bytes")]
    pub root: FixedVector<u8, U32>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Validator {
    #[serify(with = "bridge::bytes")]
    pub pubkey: FixedVector<u8, U48>,
    #[serify(with = "bridge::bytes")]
    pub withdrawal_credentials: FixedVector<u8, U32>,
    pub effective_balance: u64,
    pub slashed: bool,
    pub activation_eligibility_epoch: u64,
    pub activation_epoch: u64,
    pub exit_epoch: u64,
    pub withdrawable_epoch: u64,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct AttestationData {
    pub slot: u64,
    pub index: u64,
    #[serify(with = "bridge::bytes")]
    pub beacon_block_root: FixedVector<u8, U32>,
    pub source: Checkpoint,
    pub target: Checkpoint,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct IndexedAttestation {
    #[serify(with = "bridge::u64s")]
    pub attesting_indices: VariableList<u64, U2048>,
    pub data: AttestationData,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct PendingAttestation {
    #[serify(with = "bridge::bitlist")]
    pub aggregation_bits: BitList<U2048>,
    pub data: AttestationData,
    pub inclusion_delay: u64,
    pub proposer_index: u64,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Eth1Data {
    #[serify(with = "bridge::bytes")]
    pub deposit_root: FixedVector<u8, U32>,
    pub deposit_count: u64,
    #[serify(with = "bridge::bytes")]
    pub block_hash: FixedVector<u8, U32>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct HistoricalBatch {
    #[serify(with = "bridge::roots")]
    pub block_roots: FixedVector<Bytes32, U64>,
    #[serify(with = "bridge::roots")]
    pub state_roots: FixedVector<Bytes32, U64>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct DepositMessage {
    #[serify(with = "bridge::bytes")]
    pub pubkey: FixedVector<u8, U48>,
    #[serify(with = "bridge::bytes")]
    pub withdrawal_credentials: FixedVector<u8, U32>,
    pub amount: u64,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct DepositData {
    #[serify(with = "bridge::bytes")]
    pub pubkey: FixedVector<u8, U48>,
    #[serify(with = "bridge::bytes")]
    pub withdrawal_credentials: FixedVector<u8, U32>,
    pub amount: u64,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct BeaconBlockHeader {
    pub slot: u64,
    pub proposer_index: u64,
    #[serify(with = "bridge::bytes")]
    pub parent_root: FixedVector<u8, U32>,
    #[serify(with = "bridge::bytes")]
    pub state_root: FixedVector<u8, U32>,
    #[serify(with = "bridge::bytes")]
    pub body_root: FixedVector<u8, U32>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct SigningData {
    #[serify(with = "bridge::bytes")]
    pub object_root: FixedVector<u8, U32>,
    #[serify(with = "bridge::bytes")]
    pub domain: FixedVector<u8, U32>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct ProposerSlashing {
    pub signed_header_1: SignedBeaconBlockHeader,
    pub signed_header_2: SignedBeaconBlockHeader,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct AttesterSlashing {
    pub attestation_1: IndexedAttestation,
    pub attestation_2: IndexedAttestation,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Attestation {
    #[serify(with = "bridge::bitlist")]
    pub aggregation_bits: BitList<U2048>,
    pub data: AttestationData,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Deposit {
    #[serify(with = "bridge::roots")]
    pub proof: FixedVector<Bytes32, U33>,
    pub data: DepositData,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct VoluntaryExit {
    pub epoch: u64,
    pub validator_index: u64,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct BeaconBlockBody {
    #[serify(with = "bridge::bytes")]
    pub randao_reveal: FixedVector<u8, U96>,
    pub eth1_data: Eth1Data,
    #[serify(with = "bridge::bytes")]
    pub graffiti: FixedVector<u8, U32>,
    #[serify(with = "bridge::containers")]
    pub proposer_slashings: VariableList<ProposerSlashing, U16>,
    #[serify(with = "bridge::containers")]
    pub attester_slashings: VariableList<AttesterSlashing, U2>,
    #[serify(with = "bridge::containers")]
    pub attestations: VariableList<Attestation, U128>,
    #[serify(with = "bridge::containers")]
    pub deposits: VariableList<Deposit, U16>,
    #[serify(with = "bridge::containers")]
    pub voluntary_exits: VariableList<SignedVoluntaryExit, U16>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct BeaconBlock {
    pub slot: u64,
    pub proposer_index: u64,
    #[serify(with = "bridge::bytes")]
    pub parent_root: FixedVector<u8, U32>,
    #[serify(with = "bridge::bytes")]
    pub state_root: FixedVector<u8, U32>,
    pub body: BeaconBlockBody,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct BeaconState {
    pub genesis_time: u64,
    #[serify(with = "bridge::bytes")]
    pub genesis_validators_root: FixedVector<u8, U32>,
    pub slot: u64,
    pub fork: Fork,
    pub latest_block_header: BeaconBlockHeader,
    #[serify(with = "bridge::roots")]
    pub block_roots: FixedVector<Bytes32, U64>,
    #[serify(with = "bridge::roots")]
    pub state_roots: FixedVector<Bytes32, U64>,
    #[serify(with = "bridge::roots")]
    pub historical_roots: VariableList<Bytes32, U16777216>,
    pub eth1_data: Eth1Data,
    #[serify(with = "bridge::containers")]
    pub eth1_data_votes: VariableList<Eth1Data, U32>,
    pub eth1_deposit_index: u64,
    #[serify(with = "bridge::containers")]
    pub validators: VariableList<Validator, U1099511627776>,
    #[serify(with = "bridge::u64s")]
    pub balances: VariableList<u64, U1099511627776>,
    #[serify(with = "bridge::roots")]
    pub randao_mixes: FixedVector<Bytes32, U64>,
    #[serify(with = "bridge::u64s")]
    pub slashings: FixedVector<u64, U64>,
    #[serify(with = "bridge::containers")]
    pub previous_epoch_attestations: VariableList<PendingAttestation, U1024>,
    #[serify(with = "bridge::containers")]
    pub current_epoch_attestations: VariableList<PendingAttestation, U1024>,
    #[serify(with = "bridge::bitvector")]
    pub justification_bits: BitVector<U4>,
    pub previous_justified_checkpoint: Checkpoint,
    pub current_justified_checkpoint: Checkpoint,
    pub finalized_checkpoint: Checkpoint,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct SignedVoluntaryExit {
    pub message: VoluntaryExit,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct SignedBeaconBlock {
    pub message: BeaconBlock,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct SignedBeaconBlockHeader {
    pub message: BeaconBlockHeader,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct Eth1Block {
    pub timestamp: u64,
    #[serify(with = "bridge::bytes")]
    pub deposit_root: FixedVector<u8, U32>,
    pub deposit_count: u64,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct AggregateAndProof {
    pub aggregator_index: u64,
    pub aggregate: Attestation,
    #[serify(with = "bridge::bytes")]
    pub selection_proof: FixedVector<u8, U96>,
}

#[derive(Debug, Clone, PartialEq, SerifyModel, Encode, Decode, TreeHash)]
pub struct SignedAggregateAndProof {
    pub message: AggregateAndProof,
    #[serify(with = "bridge::bytes")]
    pub signature: FixedVector<u8, U96>,
}
