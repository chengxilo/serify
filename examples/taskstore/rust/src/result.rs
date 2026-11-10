// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! What the server answers with: the `Result` sum in cases/taskstore.serify.

use serify::SerifyModel;

use crate::model::{ApiError, Task, TaskPage};
use crate::wire::Reader;

/// The arms are named for the outcome rather than the operation, because
/// several operations share one: create, read and update all answer `Found`.
///
/// The enum is `ApiResult` rather than `Result` only to leave that name to
/// `std`; the schema tags come from the *variant* names, so the type's own name
/// never reaches the wire.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub enum ApiResult {
    Accepted,          // a delete that worked: nothing to send back
    Found(Task),       // the task as it now stands
    Listing(TaskPage), // a page of tasks plus the total
    Failed(ApiError),  // the request did not work
}

impl ApiResult {
    pub fn put(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        match self {
            ApiResult::Accepted => buf.push(0),
            ApiResult::Found(t) => {
                buf.push(1);
                t.put(buf)?;
            }
            ApiResult::Listing(p) => {
                buf.push(2);
                p.put(buf)?;
            }
            ApiResult::Failed(e) => {
                buf.push(3);
                e.put(buf)?;
            }
        }
        Ok(())
    }

    pub fn read(r: &mut Reader) -> Result<Self, String> {
        match r.u8()? {
            0 => Ok(ApiResult::Accepted),
            1 => Ok(ApiResult::Found(Task::read(r)?)),
            2 => Ok(ApiResult::Listing(TaskPage::read(r)?)),
            3 => Ok(ApiResult::Failed(ApiError::read(r)?)),
            tag => Err(format!("unknown result tag {tag}")),
        }
    }
}
