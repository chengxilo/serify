// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The worker: each type, its SSZ codec and, as the one-way ssz_root format,
//! its hash_tree_root. The types, the codec (ssz.rs) and the root
//! (ssz/root.rs) stand in for a consensus client's own.

mod ssz;

use serify::{run_suite, Format, Suite, Type};

use crate::ssz::{Attestation, Checkpoint, ExecutionFee};

fn main() {
    run_suite(
        Suite::new()
            .with_type(
                "checkpoint",
                Type::new()
                    .with_format(
                        "ssz",
                        Format::model::<Checkpoint>()
                            .serializer(Checkpoint::to_ssz)
                            .deserializer(Checkpoint::from_ssz),
                    )
                    .with_format(
                        "ssz_root",
                        Format::model::<Checkpoint>().serializer(Checkpoint::hash_tree_root),
                    ),
            )
            .with_type(
                "attestation",
                Type::new()
                    .with_format(
                        "ssz",
                        Format::model::<Attestation>()
                            .serializer(Attestation::to_ssz)
                            .deserializer(Attestation::from_ssz),
                    )
                    .with_format(
                        "ssz_root",
                        Format::model::<Attestation>().serializer(Attestation::hash_tree_root),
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
