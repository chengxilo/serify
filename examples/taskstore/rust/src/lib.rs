// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The taskstore wire format, in Rust.
//!
//! Go leads: the layouts here were read off go/api/wire.go and reproduced,
//! which is the position a second language is in on a real project. The module
//! split mirrors the Go worker's `api/` package file for file.

pub mod frame;
pub mod message;
pub mod model;
pub mod op;
pub mod result;
pub mod wire;
