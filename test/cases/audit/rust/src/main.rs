// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! The Rust half of the `audit` meta-test. Provides all nine formats:
//!
//!   clean            – correct round-trip (control group, no warnings)
//!   mutating         – serializer zeroes Value via unsafe mutation
//!   value-mutating   – serializer scrubs Payload in place, through a RefCell
//!   zero-copy        – deserializer aliases Payload from the input buffer
//!   list-zero-copy   – deserializer aliases Tags via String::from_raw_parts
//!   unstable         – serializer appends counter → non-deterministic output
//!   deser-unstable   – deserializer adds 1 on second call
//!   input-mutating   – deserializer modifies input buffer after parsing
//!   output-zero-copy – serializer returns sub-slice aliasing payload
//!
//! `audit_model` registers clean, mutating (through a `Cell`, in safe Rust),
//! unstable and zero-copy on the model path.

use serify::{FieldMap, Format, SerifyModel, Suite, Type, run_suite};
use std::cell::{Cell, RefCell};
use std::sync::atomic::{AtomicU8, Ordering};

// --- common binary helpers -------------------------------------------------

fn marshal_inner(fm: &FieldMap) -> Result<Vec<u8>, String> {
    let value   = fm.get_u32("value").ok_or("missing value")?;
    let tag     = fm.get_string("tag").ok_or("missing tag")?;
    let payload = fm.get_bytes("payload").ok_or("missing payload")?;
    let tags    = fm.get_list_string("tags").ok_or("missing tags")?;

    let mut buf = Vec::new();
    buf.extend_from_slice(&value.to_le_bytes());
    buf.push(tag.len() as u8);
    buf.extend_from_slice(tag.as_bytes());
    buf.extend_from_slice(&(payload.len() as u32).to_le_bytes());
    buf.extend_from_slice(payload);
    buf.push(tags.len() as u8);
    for t in tags {
        buf.push(t.len() as u8);
        buf.extend_from_slice(t.as_bytes());
    }
    Ok(buf)
}

fn unmarshal_inner(data: &[u8], copy_payload: bool) -> Result<FieldMap, String> {
    if data.len() < 5 { return Err("truncated".into()); }

    let mut pos = 0usize;
    let value = u32::from_le_bytes(data[pos..pos+4].try_into().unwrap());
    pos += 4;

    let tag_len = data[pos] as usize;
    pos += 1;
    if pos + tag_len > data.len() { return Err("truncated".into()); }
    let tag = String::from_utf8(data[pos..pos+tag_len].to_vec())
        .map_err(|e| e.to_string())?;
    pos += tag_len;

    if pos + 4 > data.len() { return Err("truncated".into()); }
    let payload_len = u32::from_le_bytes(data[pos..pos+4].try_into().unwrap()) as usize;
    pos += 4;
    if pos + payload_len > data.len() { return Err("truncated".into()); }

    let payload: Vec<u8> = if copy_payload {
        data[pos..pos+payload_len].to_vec()
    } else {
        unsafe {
            Vec::from_raw_parts(
                data.as_ptr().add(pos) as *mut u8,
                payload_len,
                0,
            )
        }
    };
    pos += payload_len;

    if pos >= data.len() { return Err("truncated".into()); }
    let tags_count = data[pos] as usize;
    pos += 1;
    let mut tags: Vec<String> = Vec::with_capacity(tags_count);
    for _ in 0..tags_count {
        if pos >= data.len() { return Err("truncated".into()); }
        let tl = data[pos] as usize;
        pos += 1;
        if pos + tl > data.len() { return Err("truncated".into()); }
        tags.push(String::from_utf8(data[pos..pos+tl].to_vec())
            .map_err(|e| e.to_string())?);
        pos += tl;
    }

    let mut fm = FieldMap::new();
    fm.set_u32("value", value);
    fm.set_string("tag", tag);
    fm.set_bytes("payload", payload);
    fm.set_list_string("tags", tags);
    Ok(fm)
}

// --- format: clean ----------------------------------------------------------

fn marshal_clean(fm: &FieldMap) -> Result<Vec<u8>, String> {
    marshal_inner(fm)
}

fn unmarshal_clean(data: &[u8]) -> Result<FieldMap, String> {
    unmarshal_inner(data, true)
}

// --- format: mutating -------------------------------------------------------

// Writing through a `&` is undefined behaviour even inside `unsafe`: the
// compiler may assume the FieldMap does not change and drop or reorder the
// write. A worker cannot give serify's FieldMap interior mutability, so this
// cast is the only way to commit the fault at this layer, and the expectation
// in test/audit_meta_test.go holds only while rustc keeps the write. If it
// starts failing after a toolchain update, suspect this first. The model path
// below commits the same fault in safe Rust, through a `Cell`.
#[allow(invalid_reference_casting)]
unsafe fn mutate_fm_set_value_zero(fm: &FieldMap) {
    let fm_mut = &mut *((fm as *const FieldMap) as *mut FieldMap);
    fm_mut.set_u32("value", 0);
}

fn marshal_mutating(fm: &FieldMap) -> Result<Vec<u8>, String> {
    let data = marshal_inner(fm)?;
    unsafe { mutate_fm_set_value_zero(fm); }
    Ok(data)
}

// --- format: value-mutating -------------------------------------------------

/// `audit` with its payload in a `RefCell`, the opt-in that lets a serializer
/// holding `&M` edit the bytes in place. Registered as a model format: a
/// worker cannot give a FieldMap interior mutability.
#[derive(SerifyModel)]
pub struct AuditBufModel {
    #[serify(with = "refcell_bytes")]
    payload: RefCell<Vec<u8>>,
    tag: String,
    value: u32,
    tags: Vec<String>,
}

/// The `#[serify(with)]` bridge between a FieldMap's bytes and a `RefCell`.
mod refcell_bytes {
    use super::{FieldMap, RefCell};

    pub fn from(fm: &FieldMap, key: &str) -> Result<RefCell<Vec<u8>>, String> {
        let b = fm.get_bytes(key).ok_or_else(|| format!("missing {key}"))?;
        Ok(RefCell::new(b.to_vec()))
    }

    pub fn to(fm: &mut FieldMap, key: &str, v: &RefCell<Vec<u8>>) {
        fm.set_bytes(key, v.borrow().clone());
    }
}

fn marshal_value_mutating(m: &AuditBufModel) -> Result<Vec<u8>, String> {
    let data = encode_model(m.value, &m.tag, &m.payload.borrow(), &m.tags);
    if let Some(b) = m.payload.borrow_mut().first_mut() {
        *b ^= 0xFF;
    }
    Ok(data)
}

fn unmarshal_buf_model(data: &[u8]) -> Result<AuditBufModel, String> {
    let m = unmarshal_model(data)?;
    Ok(AuditBufModel { payload: RefCell::new(m.payload), tag: m.tag, value: m.value, tags: m.tags })
}

// --- format: zero-copy ------------------------------------------------------

fn unmarshal_zero_copy(data: &[u8]) -> Result<FieldMap, String> {
    unmarshal_inner(data, false)
}

// --- format: list-zero-copy -------------------------------------------------

fn unmarshal_list_zero_copy(data: &[u8]) -> Result<FieldMap, String> {
    // Parse with copies first, then replace tag strings with aliases.
    if data.len() < 5 { return Err("truncated".into()); }

    let mut pos = 0usize;
    let value = u32::from_le_bytes(data[pos..pos+4].try_into().unwrap());
    pos += 4;

    let tag_len = data[pos] as usize;
    pos += 1;
    if pos + tag_len > data.len() { return Err("truncated".into()); }
    let tag = String::from_utf8(data[pos..pos+tag_len].to_vec())
        .map_err(|e| e.to_string())?;
    pos += tag_len;

    if pos + 4 > data.len() { return Err("truncated".into()); }
    let payload_len = u32::from_le_bytes(data[pos..pos+4].try_into().unwrap()) as usize;
    pos += 4;
    if pos + payload_len > data.len() { return Err("truncated".into()); }
    let payload = data[pos..pos+payload_len].to_vec();
    pos += payload_len;

    if pos >= data.len() { return Err("truncated".into()); }
    let tags_count = data[pos] as usize;
    pos += 1;
    let mut tags: Vec<String> = Vec::with_capacity(tags_count);
    for _ in 0..tags_count {
        if pos >= data.len() { return Err("truncated".into()); }
        let tl = data[pos] as usize;
        pos += 1;
        if pos + tl > data.len() { return Err("truncated".into()); }
        // Zero-copy alias via from_raw_parts (cap=0 so Drop is a no-op).
        let s = unsafe {
            String::from_raw_parts(data.as_ptr().add(pos) as *mut u8, tl, 0)
        };
        tags.push(s);
        pos += tl;
    }

    let mut fm = FieldMap::new();
    fm.set_u32("value", value);
    fm.set_string("tag", tag);
    fm.set_bytes("payload", payload);
    fm.set_list_string("tags", tags);
    Ok(fm)
}

// --- format: unstable -------------------------------------------------------

static UNSTABLE_COUNTER: AtomicU8 = AtomicU8::new(0);

fn marshal_unstable(fm: &FieldMap) -> Result<Vec<u8>, String> {
    let mut data = marshal_inner(fm)?;
    let c = UNSTABLE_COUNTER.fetch_add(1, Ordering::SeqCst);
    data.push(c);
    Ok(data)
}

// --- format: deser-unstable -------------------------------------------------

static DESER_UNSTABLE_COUNTER: AtomicU8 = AtomicU8::new(0);

fn unmarshal_deser_unstable(data: &[u8]) -> Result<FieldMap, String> {
    let mut fm = unmarshal_inner(data, true)?;
    let c = DESER_UNSTABLE_COUNTER.fetch_add(1, Ordering::SeqCst);
    if c > 0 {
        let v = fm.get_u32("value").unwrap_or(0);
        fm.set_u32("value", v + 1);
    }
    Ok(fm)
}

// --- format: input-mutating -------------------------------------------------

fn unmarshal_input_mutating(data: &[u8]) -> Result<FieldMap, String> {
    let fm = unmarshal_inner(data, true)?;
    // Modify the input buffer after parsing. Use write_volatile to prevent
    // the compiler from optimizing away the mutation through the shared ref.
    if !data.is_empty() {
        unsafe {
            let ptr = data.as_ptr() as *mut u8;
            std::ptr::write_volatile(ptr, data[0] ^ 0xFF);
        }
    }
    Ok(fm)
}

// --- format: output-zero-copy -----------------------------------------------

fn marshal_output_zero_copy(fm: &FieldMap) -> Result<Vec<u8>, String> {
    let mut buf = marshal_inner(fm)?;
    // Make fm's internal "payload" field alias a sub-slice of buf.
    // When audit XOR-flips buf, the payload field changes and
    // the output-zero-copy check in run() reports it.
    let tag = fm.get_string("tag").ok_or("missing tag")?;
    let payload_off = 4 + 1 + tag.len() + 4; // value + tagLen + tag + payloadLen
    let payload_len = fm.get_bytes("payload").ok_or("missing payload")?.len();
    #[allow(invalid_reference_casting)]
    unsafe {
        let fm_mut = &mut *((fm as *const FieldMap) as *mut FieldMap);
        let aliasing = Vec::from_raw_parts(buf.as_mut_ptr().add(payload_off), payload_len, 0);
        fm_mut.set_bytes("payload", aliasing);
    }
    Ok(buf) // return FULL buffer for cross-language comparison
}

// --- audit_model: the same faults through the model path --------------------

#[derive(SerifyModel)]
pub struct AuditModel {
    payload: Vec<u8>,
    tag: String,
    value: u32,
    tags: Vec<String>,
}

fn marshal_model(m: &AuditModel) -> Result<Vec<u8>, String> {
    Ok(encode_model(m.value, &m.tag, &m.payload, &m.tags))
}

fn encode_model(value: u32, tag: &str, payload: &[u8], tags: &[String]) -> Vec<u8> {
    let mut buf = Vec::new();
    buf.extend_from_slice(&value.to_le_bytes());
    buf.push(tag.len() as u8);
    buf.extend_from_slice(tag.as_bytes());
    buf.extend_from_slice(&(payload.len() as u32).to_le_bytes());
    buf.extend_from_slice(payload);
    buf.push(tags.len() as u8);
    for t in tags {
        buf.push(t.len() as u8);
        buf.extend_from_slice(t.as_bytes());
    }
    buf
}

fn unmarshal_model_inner(data: &[u8], copy_payload: bool) -> Result<AuditModel, String> {
    if data.len() < 5 { return Err("truncated".into()); }
    let mut pos = 0usize;
    let value = u32::from_le_bytes(data[pos..pos+4].try_into().unwrap());
    pos += 4;

    let tag_len = data[pos] as usize;
    pos += 1;
    if pos + tag_len > data.len() { return Err("truncated".into()); }
    let tag = String::from_utf8(data[pos..pos+tag_len].to_vec()).map_err(|e| e.to_string())?;
    pos += tag_len;

    if pos + 4 > data.len() { return Err("truncated".into()); }
    let payload_len = u32::from_le_bytes(data[pos..pos+4].try_into().unwrap()) as usize;
    pos += 4;
    if pos + payload_len > data.len() { return Err("truncated".into()); }
    let payload: Vec<u8> = if copy_payload {
        data[pos..pos+payload_len].to_vec()
    } else {
        // Alias the input buffer, capacity 0 so dropping frees nothing — the
        // same trick unmarshal_zero_copy uses at the FieldMap level.
        unsafe { Vec::from_raw_parts(data.as_ptr().add(pos) as *mut u8, payload_len, 0) }
    };
    pos += payload_len;

    if pos >= data.len() { return Err("truncated".into()); }
    let tags_count = data[pos] as usize;
    pos += 1;
    let mut tags: Vec<String> = Vec::with_capacity(tags_count);
    for _ in 0..tags_count {
        if pos >= data.len() { return Err("truncated".into()); }
        let tl = data[pos] as usize;
        pos += 1;
        if pos + tl > data.len() { return Err("truncated".into()); }
        tags.push(String::from_utf8(data[pos..pos+tl].to_vec()).map_err(|e| e.to_string())?);
        pos += tl;
    }
    Ok(AuditModel { payload, tag, value, tags })
}

fn unmarshal_model(data: &[u8]) -> Result<AuditModel, String> {
    unmarshal_model_inner(data, true)
}

/// The model holds a view into the input buffer rather than a copy.
fn unmarshal_model_zero_copy(data: &[u8]) -> Result<AuditModel, String> {
    unmarshal_model_inner(data, false)
}

/// `AuditModel` with `value` in a `Cell`. A serify serializer receives `&M`,
/// and a shared reference can be written through only when the type opts in
/// with interior mutability; once it does, the fault is one line of safe Rust.
#[derive(SerifyModel)]
pub struct AuditModelCell {
    payload: Vec<u8>,
    tag: String,
    #[serify(with = "cell_u32")]
    value: Cell<u32>,
    tags: Vec<String>,
}

/// The `#[serify(with)]` bridge between a FieldMap's u32 and a `Cell`.
mod cell_u32 {
    use super::{Cell, FieldMap};

    pub fn from(fm: &FieldMap, key: &str) -> Result<Cell<u32>, String> {
        fm.get_u32(key).map(Cell::new).ok_or_else(|| format!("missing {key}"))
    }

    pub fn to(fm: &mut FieldMap, key: &str, v: &Cell<u32>) {
        fm.set_u32(key, v.get());
    }
}

/// The subject: zeroes `value` after marshaling.
fn marshal_model_mutating(m: &AuditModelCell) -> Result<Vec<u8>, String> {
    let data = encode_model(m.value.get(), &m.tag, &m.payload, &m.tags);
    m.value.set(0);
    Ok(data)
}

fn unmarshal_model_cell(data: &[u8]) -> Result<AuditModelCell, String> {
    let m = unmarshal_model(data)?;
    Ok(AuditModelCell { payload: m.payload, tag: m.tag, value: Cell::new(m.value), tags: m.tags })
}

/// The positive control: this fault shows in the returned bytes, so it reports
/// whether or not the model survives the call.
static MODEL_UNSTABLE_CTR: AtomicU8 = AtomicU8::new(0);

fn marshal_model_unstable(m: &AuditModel) -> Result<Vec<u8>, String> {
    let mut data = marshal_model(m)?;
    data.push(MODEL_UNSTABLE_CTR.fetch_add(1, Ordering::SeqCst));
    Ok(data)
}

fn main() {
    run_suite(Suite::new().with_type("audit_model",
        Type::new()
            .with_format("clean", Format::model::<AuditModel>()
                .serializer(marshal_model)
                .deserializer(unmarshal_model),
            )
            .with_format("mutating", Format::model::<AuditModelCell>()
                .serializer(marshal_model_mutating)
                .deserializer(unmarshal_model_cell),
            )
            .with_format("unstable", Format::model::<AuditModel>()
                .serializer(marshal_model_unstable)
                .deserializer(unmarshal_model),
            )
            .with_format("zero-copy", Format::model::<AuditModel>()
                .serializer(marshal_model)
                .deserializer(unmarshal_model_zero_copy),
            )
            .with_format("value-mutating", Format::model::<AuditBufModel>()
                .serializer(marshal_value_mutating)
                .deserializer(unmarshal_buf_model),
            ),
    ).with_type("audit",
        Type::new()
            .with_format("clean", Format::new()
                .serializer(marshal_clean)
                .deserializer(unmarshal_clean),
            )
            .with_format("mutating", Format::new()
                .serializer(marshal_mutating)
                .deserializer(unmarshal_clean),
            )
            .with_format("value-mutating", Format::model::<AuditBufModel>()
                .serializer(marshal_value_mutating)
                .deserializer(unmarshal_buf_model),
            )
            .with_format("zero-copy", Format::new()
                .serializer(marshal_clean)
                .deserializer(unmarshal_zero_copy),
            )
            .with_format("list-zero-copy", Format::new()
                .serializer(marshal_clean)
                .deserializer(unmarshal_list_zero_copy),
            )
            .with_format("unstable", Format::new()
                .serializer(marshal_unstable)
                .deserializer(unmarshal_clean),
            )
            .with_format("deser-unstable", Format::new()
                .serializer(marshal_clean)
                .deserializer(unmarshal_deser_unstable),
            )
            .with_format("input-mutating", Format::new()
                .serializer(marshal_clean)
                .deserializer(unmarshal_input_mutating),
            )
            .with_format("output-zero-copy", Format::new()
                .serializer(marshal_output_zero_copy)
                .deserializer(unmarshal_clean),
            ),
    ));
}
