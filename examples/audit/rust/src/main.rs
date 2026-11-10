// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


//! The Rust half of the audit example.
//!
//! Go leads and owns the byte layout; see the comment at the top of
//! examples/audit/go/wire.go. This worker reproduces it under all three of the
//! suite's formats; README.md has the walkthrough.
//!
//! The codecs speak models and never see a `FieldMap`. Audit sees through them:
//! `ModelFormat` keeps the model instance each call used and re-derives its
//! state at every probe point.

use std::cell::RefCell;

use serify::{run_suite, FieldMap, Format, SerifyModel, Suite, Type};

/// The model, mirroring examples/audit/go/codec.go's `Frame`.
#[derive(SerifyModel)]
pub struct Frame {
    stream_id: u32,
    title: String,
    tags: Vec<String>,
    payload: Vec<u8>,
}

// --- shared encoder ---------------------------------------------------------

fn marshal_frame(f: &Frame) -> Result<Vec<u8>, String> {
    Ok(encode(f.stream_id, &f.title, &f.tags, &f.payload))
}

fn encode(stream_id: u32, title: &str, tags: &[String], payload: &[u8]) -> Vec<u8> {
    let mut buf = Vec::new();
    buf.extend_from_slice(&stream_id.to_le_bytes());
    put_str(&mut buf, title);
    buf.extend_from_slice(&(tags.len() as u32).to_le_bytes());
    for t in tags {
        put_str(&mut buf, t);
    }
    buf.extend_from_slice(&(payload.len() as u32).to_le_bytes());
    buf.extend_from_slice(payload);
    buf
}

fn put_str(buf: &mut Vec<u8>, s: &str) {
    buf.extend_from_slice(&(s.len() as u32).to_le_bytes());
    buf.extend_from_slice(s.as_bytes());
}

/// Read a u32 length at `pos` and return it with the offset of the body, having
/// checked that the body is actually there.
fn read_len(data: &[u8], pos: usize) -> Result<(usize, usize), String> {
    if pos + 4 > data.len() {
        return Err("truncated".into());
    }
    let n = u32::from_le_bytes(data[pos..pos + 4].try_into().unwrap()) as usize;
    let body = pos + 4;
    if body + n > data.len() {
        return Err("truncated".into());
    }
    Ok((n, body))
}

// --- format: safe -----------------------------------------------------------

/// Copies every field out of the input buffer. The decoded frame owns its
/// memory and outlives the buffer it came from.
fn unmarshal_safe(data: &[u8]) -> Result<Frame, String> {
    decode(data, false)
}

// --- format: fast -----------------------------------------------------------

/// Points every string and the payload straight at the input buffer instead of
/// copying. On a hot path that is a real optimization: this decoder does no
/// allocation for the frame's contents at all.
///
/// It also quietly changes the contract. The returned frame is only valid while
/// `data` is unmodified and alive, so a caller that reuses a read buffer now
/// corrupts frames that already looked decoded. Nothing about the bytes says
/// so, which is why audit exists.
fn unmarshal_fast(data: &[u8]) -> Result<Frame, String> {
    decode(data, true)
}

/// Walks the layout once; `alias` picks copying or aliasing for the three fields
/// that can be either, so the two formats visibly agree about the bytes.
///
/// The aliasing arms build a `String`/`Vec` over memory they do not own, with
/// capacity 0 so that dropping them frees nothing — correct only while the
/// caller keeps its promise about the buffer.
fn decode(data: &[u8], alias: bool) -> Result<Frame, String> {
    if data.len() < 4 {
        return Err("truncated".into());
    }
    let stream_id = u32::from_le_bytes(data[0..4].try_into().unwrap());
    let mut pos = 4usize;

    let title = take_string(data, &mut pos, alias)?;

    if pos + 4 > data.len() {
        return Err("truncated".into());
    }
    let count = u32::from_le_bytes(data[pos..pos + 4].try_into().unwrap()) as usize;
    pos += 4;
    let mut tags = Vec::with_capacity(count.min(1024));
    for _ in 0..count {
        tags.push(take_string(data, &mut pos, alias)?);
    }

    let (n, body) = read_len(data, pos)?;
    let payload: Vec<u8> = if n == 0 {
        Vec::new()
    } else if alias {
        unsafe { Vec::from_raw_parts(data.as_ptr().add(body) as *mut u8, n, 0) }
    } else {
        data[body..body + n].to_vec()
    };
    Ok(Frame {
        stream_id,
        title,
        tags,
        payload,
    })
}

/// Reads one length-prefixed string, either copying it or aliasing the buffer.
///
/// The zero-length guard is load-bearing: an empty string has nothing to alias,
/// which is why the `empty` case reports no finding.
fn take_string(data: &[u8], pos: &mut usize, alias: bool) -> Result<String, String> {
    let (n, body) = read_len(data, *pos)?;
    *pos = body + n;
    if n == 0 {
        return Ok(String::new());
    }
    if alias {
        return Ok(unsafe { String::from_raw_parts(data.as_ptr().add(body) as *mut u8, n, 0) });
    }
    String::from_utf8(data[body..body + n].to_vec()).map_err(|e| e.to_string())
}

// --- format: handoff --------------------------------------------------------

/// The frame as an application that pools its payload buffers might hold it:
/// the payload sits in a `RefCell` so that whoever is done with it can hand it
/// back.
///
/// A serify serializer in Rust receives `&M`, and a shared reference can only be
/// written through when the type opts in with interior mutability (`RefCell`,
/// `Cell`, `Mutex`). That opt-in is the whole difference from Go, which hands
/// the serializer a `*Frame` and needs none.
#[derive(SerifyModel)]
pub struct PooledFrame {
    stream_id: u32,
    title: String,
    tags: Vec<String>,
    #[serify(with = "pooled_bytes")]
    payload: RefCell<Vec<u8>>,
}

/// The `#[serify(with)]` bridge between a FieldMap's bytes and a `RefCell`.
mod pooled_bytes {
    use super::{FieldMap, RefCell};

    pub fn from(fm: &FieldMap, key: &str) -> Result<RefCell<Vec<u8>>, String> {
        let b = fm.get_bytes(key).ok_or_else(|| format!("missing {key}"))?;
        Ok(RefCell::new(b.to_vec()))
    }

    pub fn to(fm: &mut FieldMap, key: &str, v: &RefCell<Vec<u8>>) {
        fm.set_bytes(key, v.borrow().clone());
    }
}

/// Writes the frame and then scrubs the payload buffer, like Go's
/// `MarshalHandoff`: the bytes are out, so the buffer goes back to the pool
/// clean. Safe Rust, and the same bug — it empties the caller's frame.
///
/// It reports a mutation but, unlike Go, no instability: serify rebuilds the
/// model from the FieldMap for the repeat call, and this model owns a copy of
/// the bytes rather than sharing the FieldMap's, so the repeat call reads a
/// clean payload.
fn marshal_handoff(f: &PooledFrame) -> Result<Vec<u8>, String> {
    let out = encode(f.stream_id, &f.title, &f.tags, &f.payload.borrow());
    f.payload.borrow_mut().fill(0); // "we are done with it"
    Ok(out)
}

fn unmarshal_pooled(data: &[u8]) -> Result<PooledFrame, String> {
    let f = decode(data, false)?;
    Ok(PooledFrame {
        stream_id: f.stream_id,
        title: f.title,
        tags: f.tags,
        payload: RefCell::new(f.payload),
    })
}

fn main() {
    run_suite(
        Suite::new().with_type(
            "frame",
            Type::new()
                .with_format(
                    "safe",
                    Format::model::<Frame>()
                        .serializer(marshal_frame)
                        .deserializer(unmarshal_safe),
                )
                .with_format(
                    "fast",
                    Format::model::<Frame>()
                        .serializer(marshal_frame)
                        .deserializer(unmarshal_fast),
                )
                .with_format(
                    "handoff",
                    Format::model::<PooledFrame>()
                        .serializer(marshal_handoff)
                        .deserializer(unmarshal_pooled),
                ),
        ),
    );
}
