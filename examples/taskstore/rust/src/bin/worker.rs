// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The conformance worker: serify's entire footprint in the Rust follower.
//!
//! It registers the two types that cross the socket and hands each the very
//! functions client.rs calls — `Request::marshal` is not a test double.
//!
//! There is no converter, and there is no arm list. A serify `sum` is a
//! sum-of-products and so is a Rust enum, so `#[derive(SerifyModel)]` on `Op`
//! and `ApiResult` says everything the binding needs. Compare go/main.go, where
//! the same nine arms are written out twice by hand.

use serify::{run_suite, Format, Suite, Type};
use taskstore::message::{Request, Response};

fn main() {
    run_suite(
        Suite::new()
            .with_type(
                "request",
                Type::new().with_format(
                    "binary",
                    Format::model::<Request>()
                        .serializer(Request::marshal)
                        .deserializer(Request::unmarshal),
                ),
            )
            .with_type(
                "response",
                Type::new().with_format(
                    "binary",
                    Format::model::<Response>()
                        .serializer(Response::marshal)
                        .deserializer(Response::unmarshal),
                ),
            ),
    );
}
