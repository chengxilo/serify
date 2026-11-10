// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The two types that cross the socket, and the only two the suite tests.

use serify::SerifyModel;

use crate::op::Op;
use crate::result::ApiResult;
use crate::wire::Reader;

/// One request frame: `Request` in cases/taskstore.serify.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub struct Request {
    pub request_id: u32,
    pub op: Op,
}

/// One response frame: `Response` in cases/taskstore.serify. `request_id` echoes the request's,
/// so a client with several in flight can tell them apart.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub struct Response {
    pub request_id: u32,
    pub result: ApiResult,
}

impl Request {
    pub fn marshal(&self) -> Result<Vec<u8>, String> {
        let mut buf = self.request_id.to_le_bytes().to_vec();
        self.op.put(&mut buf)?;
        Ok(buf)
    }

    pub fn unmarshal(data: &[u8]) -> Result<Self, String> {
        let mut r = Reader::new(data);
        Ok(Self {
            request_id: r.u32()?,
            op: Op::read(&mut r)?,
        })
    }
}

impl Response {
    pub fn marshal(&self) -> Result<Vec<u8>, String> {
        let mut buf = self.request_id.to_le_bytes().to_vec();
        self.result.put(&mut buf)?;
        Ok(buf)
    }

    pub fn unmarshal(data: &[u8]) -> Result<Self, String> {
        let mut r = Reader::new(data);
        Ok(Self {
            request_id: r.u32()?,
            result: ApiResult::read(&mut r)?,
        })
    }
}
