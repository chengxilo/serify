// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The records the server stores and sends. Each mirrors the case file of the
//! same name and owns its own byte layout.
//!
//! `#[derive(SerifyModel)]` is the whole schema binding — it reads the field
//! names and types and generates the FieldMap conversion, so nothing here calls
//! an accessor. Unlike Go's inert struct tags, a derive is a real dependency:
//! see the note in Cargo.toml about `default-features = false`.

use serify::SerifyModel;

use crate::wire::{put_enum, put_optional_i64, put_str, put_tags, Reader};

/// Declaration order of `Priority` in cases/taskstore.serify.
/// Position is the ordinal on the wire.
pub const PRIORITIES: [&str; 3] = ["low", "normal", "high"];

/// Declaration order of `ErrorCode` in cases/taskstore.serify.
pub const ERROR_CODES: [&str; 3] = ["not_found", "invalid", "conflict"];

/// A stored task: `Task` in cases/taskstore.serify.
///
/// An enum needs nothing from the derive — it travels as its variant *name*, so
/// `priority` is a plain String and PRIORITIES above fixes the ordinal this
/// codec writes.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub struct Task {
    pub id: u64,
    pub title: String,
    pub done: bool,
    pub priority: String,
    pub tags: Vec<String>,
    pub due_at: Option<i64>,
}

/// A task the server has not assigned an id to yet: `Draft` in cases/taskstore.serify.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub struct Draft {
    pub title: String,
    pub priority: String,
    pub tags: Vec<String>,
    pub due_at: Option<i64>,
}

/// The body of a list response: `TaskPage` in cases/taskstore.serify.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub struct TaskPage {
    pub items: Vec<Task>,
    pub total: u32,
}

/// A failed request: `ApiError` in cases/taskstore.serify.
#[derive(SerifyModel, Clone, Debug, PartialEq)]
pub struct ApiError {
    pub code: String,
    pub message: String,
}

impl Task {
    pub fn put(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        buf.extend_from_slice(&self.id.to_le_bytes());
        put_str(buf, &self.title);
        buf.push(self.done as u8);
        put_enum(buf, &PRIORITIES, &self.priority)?;
        put_tags(buf, &self.tags);
        put_optional_i64(buf, self.due_at);
        Ok(())
    }

    pub fn read(r: &mut Reader) -> Result<Self, String> {
        Ok(Self {
            id: r.u64()?,
            title: r.string()?,
            done: r.bool()?,
            priority: r.enum_of(&PRIORITIES)?,
            tags: r.tags()?,
            due_at: r.optional_i64()?,
        })
    }
}

impl Draft {
    pub fn put(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        put_str(buf, &self.title);
        put_enum(buf, &PRIORITIES, &self.priority)?;
        put_tags(buf, &self.tags);
        put_optional_i64(buf, self.due_at);
        Ok(())
    }

    pub fn read(r: &mut Reader) -> Result<Self, String> {
        Ok(Self {
            title: r.string()?,
            priority: r.enum_of(&PRIORITIES)?,
            tags: r.tags()?,
            due_at: r.optional_i64()?,
        })
    }
}

impl TaskPage {
    pub fn put(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        buf.extend_from_slice(&(self.items.len() as u32).to_le_bytes());
        for t in &self.items {
            t.put(buf)?;
        }
        buf.extend_from_slice(&self.total.to_le_bytes());
        Ok(())
    }

    pub fn read(r: &mut Reader) -> Result<Self, String> {
        let n = r.u32()?;
        let items = (0..n).map(|_| Task::read(r)).collect::<Result<_, _>>()?;
        Ok(Self {
            items,
            total: r.u32()?,
        })
    }
}

impl ApiError {
    pub fn put(&self, buf: &mut Vec<u8>) -> Result<(), String> {
        put_enum(buf, &ERROR_CODES, &self.code)?;
        put_str(buf, &self.message);
        Ok(())
    }

    pub fn read(r: &mut Reader) -> Result<Self, String> {
        Ok(Self {
            code: r.enum_of(&ERROR_CODES)?,
            message: r.string()?,
        })
    }
}
