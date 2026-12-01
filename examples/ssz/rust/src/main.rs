// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The worker: each type and its SSZ codec. The types and the codec, in
//! ssz.rs, stand in for a consensus client's own.

mod ssz;

use serify::{run_suite, Format, Suite, Type};

use crate::ssz::{Attestation, Checkpoint, ExecutionFee};

fn main() {
    run_suite(
        Suite::new()
            .with_type(
                "checkpoint",
                Type::new().with_format(
                    "ssz",
                    Format::model::<Checkpoint>()
                        .serializer(Checkpoint::to_ssz)
                        .deserializer(Checkpoint::from_ssz),
                ),
            )
            .with_type(
                "attestation",
                Type::new().with_format(
                    "ssz",
                    Format::model::<Attestation>()
                        .serializer(Attestation::to_ssz)
                        .deserializer(Attestation::from_ssz),
                ),
            )
            .with_type(
                "execution_fee",
                Type::new().with_format(
                    "ssz",
                    Format::model::<ExecutionFee>()
                        .serializer(ExecutionFee::to_ssz)
                        .deserializer(ExecutionFee::from_ssz),
                ),
            ),
    );
}
