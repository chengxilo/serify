// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Lets the `#[derive(SerifyModel)]` macro's `serify::` paths resolve inside this
// crate itself (e.g. in unit tests); a no-op for external users.
extern crate self as serify;

use std::collections::HashMap;

#[cfg(feature = "worker")]
use serde_json::{json, Value};
#[cfg(feature = "worker")]
use std::cell::RefCell;
#[cfg(feature = "worker")]
use std::io::{BufRead, Write};
#[cfg(feature = "worker")]
use std::rc::Rc;

// SerifyModel - trait for types that can stand for the type under test

/// Implement this trait (or `#[derive(SerifyModel)]`) to map your type to and
/// from a value of the type under test: a `FieldValue::Struct` for a record, a
/// `FieldValue::Variant` for a sum, a `FieldValue::Str` (the arm's name) for an
/// enum.
pub trait SerifyModel: Sized {
    fn from_value(v: &FieldValue) -> Result<Self, String>;
    fn to_value(&self) -> FieldValue;
}

/// How a value of this type occupies one *field* of an enclosing FieldMap.
///
/// A product type sits under its key as a nested struct; a sum type sits there
/// as a variant. The enclosing struct's derive cannot tell which — a proc macro
/// sees only the field's spelling, never its definition — so it always emits
/// `T::serify_read(fm, key)` and lets `T` decide.
///
/// `#[derive(SerifyModel)]` emits this alongside `SerifyModel`: on a struct it
/// reads and writes a nested struct, on an enum a variant. There is no blanket
/// impl — one for `T: SerifyModel` would collide with the enum derive's own.
pub trait SerifyField: Sized {
    /// Whether the type is itself an `Option`. An `Option` of one holds its
    /// present value as a `FieldValue::Some`, so that some(none) stays apart
    /// from none.
    const IS_OPTION: bool = false;

    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String>;
    fn serify_write(&self, fm: &mut FieldMap, key: &str);
}

/// How a value of this type occupies a *sum payload* — a bare `FieldValue`
/// rather than a keyed slot.
///
/// Emitted by `#[derive(SerifyModel)]` for the same reason as [`SerifyField`]:
/// the enclosing enum's derive sees only a type's spelling, so the type itself
/// has to say whether it is a struct or a transparent newtype.
pub trait SerifyPayload: Sized {
    fn from_payload(v: &FieldValue) -> Result<Self, String>;
    fn to_payload(&self) -> FieldValue;
}

pub use serify_derive::SerifyModel;

mod half;
mod int;
pub use int::Int;

/// `SerifyField` + `SerifyPayload` for the built-in scalar types, so a
/// `#[serify(transparent)]` newtype over any of them works without further
/// machinery. Written out per type: a blanket impl would collide with the ones
/// the derive emits for user types.
macro_rules! serify_scalar {
    ($($ty:ty => $variant:ident, $get:ident, $set:ident;)*) => {$(
        impl SerifyField for $ty {
            fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
                fm.$get(key).map(::std::convert::Into::into)
                    .ok_or_else(|| format!("missing {key}"))
            }
            fn serify_write(&self, fm: &mut FieldMap, key: &str) {
                fm.$set(key, self.clone());
            }
        }
        impl SerifyPayload for $ty {
            fn from_payload(v: &FieldValue) -> Result<Self, String> {
                match v {
                    FieldValue::$variant(x) => Ok(x.clone().into()),
                    other => Err(format!("expected {}, got {other:?}", stringify!($ty))),
                }
            }
            fn to_payload(&self) -> FieldValue {
                FieldValue::$variant(self.clone().into())
            }
        }
    )*};
}

/// A `Box` sits in a field and in a sum payload as what it holds: how a
/// recursive model refers to itself.
impl<T: SerifyField> SerifyField for Box<T> {
    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
        T::serify_read(fm, key).map(Box::new)
    }
    fn serify_write(&self, fm: &mut FieldMap, key: &str) {
        (**self).serify_write(fm, key);
    }
}

impl<T: SerifyPayload> SerifyPayload for Box<T> {
    fn from_payload(v: &FieldValue) -> Result<Self, String> {
        T::from_payload(v).map(Box::new)
    }
    fn to_payload(&self) -> FieldValue {
        (**self).to_payload()
    }
}

/// A `Vec<bool>` is how a `bits` sits in a field (and a `list<bool>`); this
/// impl is what lets an `Option<Vec<bool>>` hold an `option<bits>`.
impl SerifyField for Vec<bool> {
    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
        fm.get_list_bool(key)
            .cloned()
            .ok_or_else(|| format!("missing {key}"))
    }
    fn serify_write(&self, fm: &mut FieldMap, key: &str) {
        fm.set_list_bool(key, self.clone());
    }
}

/// An `Int` sits in a field and in a sum payload as itself.
impl SerifyField for Int {
    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
        fm.get_int(key)
            .cloned()
            .ok_or_else(|| format!("missing {key}"))
    }
    fn serify_write(&self, fm: &mut FieldMap, key: &str) {
        fm.set_int(key, self.clone());
    }
}

impl SerifyPayload for Int {
    fn from_payload(v: &FieldValue) -> Result<Self, String> {
        match v {
            FieldValue::Int(x) => Ok(x.clone()),
            other => Err(format!("expected Int, got {other:?}")),
        }
    }
    fn to_payload(&self) -> FieldValue {
        FieldValue::Int(self.clone())
    }
}

serify_scalar! {
    u8   => U8,   get_u8,   set_u8;
    u16  => U16,  get_u16,  set_u16;
    u32  => U32,  get_u32,  set_u32;
    u64  => U64,  get_u64,  set_u64;
    u128 => U128, get_u128, set_u128;
    i8   => I8,   get_i8,   set_i8;
    i16  => I16,  get_i16,  set_i16;
    i32  => I32,  get_i32,  set_i32;
    i64  => I64,  get_i64,  set_i64;
    i128 => I128, get_i128, set_i128;
    f32  => F32,  get_f32,  set_f32;
    f64  => F64,  get_f64,  set_f64;
    bool => Bool, get_bool, set_bool;
}

/// An `Option<T>` occupies a field exactly as `T` does, plus a null for `None`.
///
/// How a type sits in a field is `T`'s decision — a `#[serify(transparent)]`
/// newtype writes itself straight in, a product type nests — and an enclosing
/// `Option` must not re-decide it.
impl<T: SerifyField> SerifyField for Option<T> {
    const IS_OPTION: bool = true;

    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
        match fm.fields.get(key) {
            Some(FieldValue::Some(inner)) if T::IS_OPTION => {
                let mut bare = FieldMap::new();
                bare.fields.insert(key.into(), (**inner).clone());
                Ok(Some(T::serify_read(&bare, key)?))
            }
            // Absent, and the three spellings of "present but null".
            None
            | Some(FieldValue::Null)
            | Some(FieldValue::OptionalString(None))
            | Some(FieldValue::OptionalStruct(None)) => Ok(None),
            // A present optional may be stored bare or inside the dedicated
            // variant, depending on which side built the map. Unwrap the latter
            // so `T` sees the same shape either way.
            Some(FieldValue::OptionalString(Some(v))) => {
                let mut bare = FieldMap::new();
                bare.set_string(key, v.clone());
                Ok(Some(T::serify_read(&bare, key)?))
            }
            Some(FieldValue::OptionalStruct(Some(v))) => {
                let mut bare = FieldMap::new();
                bare.set_struct(key, (**v).clone());
                Ok(Some(T::serify_read(&bare, key)?))
            }
            _ => Ok(Some(T::serify_read(fm, key)?)),
        }
    }

    fn serify_write(&self, fm: &mut FieldMap, key: &str) {
        match self {
            None => fm.set_null(key),
            Some(v) if T::IS_OPTION => {
                let mut bare = FieldMap::new();
                v.serify_write(&mut bare, key);
                let inner = bare.fields.remove(key).expect("serify_write sets its key");
                fm.fields
                    .insert(key.into(), FieldValue::Some(Box::new(inner)));
            }
            Some(v) => v.serify_write(fm, key),
        }
    }
}

impl SerifyField for String {
    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
        fm.get_string(key)
            .map(str::to_string)
            .ok_or_else(|| format!("missing {key}"))
    }
    fn serify_write(&self, fm: &mut FieldMap, key: &str) {
        fm.set_string(key, self.clone());
    }
}

impl SerifyPayload for String {
    fn from_payload(v: &FieldValue) -> Result<Self, String> {
        match v {
            FieldValue::Str(s) => Ok(s.clone()),
            other => Err(format!("expected a string, got {other:?}")),
        }
    }
    fn to_payload(&self) -> FieldValue {
        FieldValue::Str(self.clone())
    }
}

impl SerifyField for Vec<u8> {
    fn serify_read(fm: &FieldMap, key: &str) -> Result<Self, String> {
        fm.get_bytes(key)
            .map(<[u8]>::to_vec)
            .ok_or_else(|| format!("missing {key}"))
    }
    fn serify_write(&self, fm: &mut FieldMap, key: &str) {
        fm.set_bytes(key, self.clone());
    }
}

impl SerifyPayload for Vec<u8> {
    fn from_payload(v: &FieldValue) -> Result<Self, String> {
        match v {
            FieldValue::Bytes(b) => Ok(b.clone()),
            other => Err(format!("expected bytes, got {other:?}")),
        }
    }
    fn to_payload(&self) -> FieldValue {
        FieldValue::Bytes(self.clone())
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum FieldValue {
    U8(u8),
    U16(u16),
    U32(u32),
    U64(u64),
    U128(u128),
    I8(i8),
    I16(i16),
    I32(i32),
    I64(i64),
    I128(i128),
    F32(f32),
    F64(f64),
    Bool(bool),
    Str(String),
    Bytes(Vec<u8>),
    ListString(Vec<String>),
    ListU16(Vec<u16>),
    ListU32(Vec<u32>),
    ListU64(Vec<u64>),
    ListI8(Vec<i8>),
    ListI16(Vec<i16>),
    ListI32(Vec<i32>),
    ListI64(Vec<i64>),
    ListU128(Vec<u128>),
    ListI128(Vec<i128>),
    ListF32(Vec<f32>),
    ListF64(Vec<f64>),
    ListBool(Vec<bool>),
    ListBytes(Vec<Vec<u8>>),
    ListStruct(Vec<FieldMap>),
    /// An `int`.
    Int(Int),
    ListInt(Vec<Int>),
    /// A `list<bits>`; a `bits` is a `ListBool`, as a `list<bool>` is.
    ListBits(Vec<Vec<bool>>),
    /// An omap's entries, or a map's whose key no JSON object can carry (a
    /// record, say), in order.
    Entries(Vec<(FieldValue, FieldValue)>),
    /// The present value of an option whose element is itself an option, so
    /// that some(none) stays apart from none. Every other option holds its
    /// value bare.
    Some(Box<FieldValue>),
    OptionalString(Option<String>),
    Struct(Box<FieldMap>),
    OptionalStruct(Option<Box<FieldMap>>),
    Map(HashMap<String, FieldValue>),
    /// One arm of a sum: the active variant's tag and its payload (None for a
    /// unit variant).
    Variant {
        tag: String,
        value: Option<Box<FieldValue>>,
    },
    Null,
}

#[derive(Debug, Default, Clone, PartialEq)]
pub struct FieldMap {
    fields: HashMap<String, FieldValue>,
}

/// Generates a typed getter/setter pair per FieldValue variant. `copy` getters
/// return the value, `ref` getters borrow it.
macro_rules! accessors {
    ($($mode:ident $get:ident, $set:ident: $variant:ident($ty:ty);)*) => {
        $(accessors!(@get $mode $get $variant $ty);
        pub fn $set(&mut self, k: &str, v: $ty) {
            self.fields.insert(k.into(), FieldValue::$variant(v));
        })*
    };
    (@get copy $get:ident $variant:ident $ty:ty) => {
        pub fn $get(&self, k: &str) -> Option<$ty> {
            match self.fields.get(k) {
                Some(FieldValue::$variant(v)) => Some(*v),
                _ => None,
            }
        }
    };
    (@get ref $get:ident $variant:ident $ty:ty) => {
        pub fn $get(&self, k: &str) -> Option<&$ty> {
            match self.fields.get(k) {
                Some(FieldValue::$variant(v)) => Some(v),
                _ => None,
            }
        }
    };
}

impl FieldMap {
    pub fn new() -> Self {
        Self::default()
    }

    accessors! {
        copy get_u8, set_u8: U8(u8);
        copy get_u16, set_u16: U16(u16);
        copy get_u32, set_u32: U32(u32);
        copy get_u64, set_u64: U64(u64);
        copy get_i8, set_i8: I8(i8);
        copy get_i16, set_i16: I16(i16);
        copy get_i32, set_i32: I32(i32);
        copy get_i64, set_i64: I64(i64);
        copy get_u128, set_u128: U128(u128);
        copy get_i128, set_i128: I128(i128);
        copy get_f32, set_f32: F32(f32);
        copy get_f64, set_f64: F64(f64);
        copy get_bool, set_bool: Bool(bool);
        ref get_list_string, set_list_string: ListString(Vec<String>);
        // A `list<uint8>` and a `bytes` are the same `Vec<u8>`, and a Rust model
        // spells both `Vec<u8>`, so they share the `Bytes` variant rather than
        // being indistinguishable at the type level but distinct in the FieldMap.
        ref get_list_u8, set_list_u8: Bytes(Vec<u8>);
        ref get_list_u16, set_list_u16: ListU16(Vec<u16>);
        ref get_list_u32, set_list_u32: ListU32(Vec<u32>);
        ref get_list_u64, set_list_u64: ListU64(Vec<u64>);
        ref get_list_i8, set_list_i8: ListI8(Vec<i8>);
        ref get_list_i16, set_list_i16: ListI16(Vec<i16>);
        ref get_list_i32, set_list_i32: ListI32(Vec<i32>);
        ref get_list_i64, set_list_i64: ListI64(Vec<i64>);
        ref get_list_u128, set_list_u128: ListU128(Vec<u128>);
        ref get_list_i128, set_list_i128: ListI128(Vec<i128>);
        ref get_list_f32, set_list_f32: ListF32(Vec<f32>);
        ref get_list_f64, set_list_f64: ListF64(Vec<f64>);
        ref get_list_bool, set_list_bool: ListBool(Vec<bool>);
        ref get_list_bytes, set_list_bytes: ListBytes(Vec<Vec<u8>>);
        ref get_list_struct, set_list_struct: ListStruct(Vec<FieldMap>);
        ref get_int, set_int: Int(Int);
        ref get_list_int, set_list_int: ListInt(Vec<Int>);
        ref get_list_bits, set_list_bits: ListBits(Vec<Vec<bool>>);
        ref get_map, set_map: Map(HashMap<String, FieldValue>);
    }

    pub fn get_string(&self, k: &str) -> Option<&str> {
        match self.fields.get(k) {
            Some(FieldValue::Str(v)) => Some(v),
            _ => None,
        }
    }
    pub fn set_string(&mut self, k: &str, v: String) {
        self.fields.insert(k.into(), FieldValue::Str(v));
    }
    pub fn get_bytes(&self, k: &str) -> Option<&[u8]> {
        match self.fields.get(k) {
            Some(FieldValue::Bytes(v)) => Some(v),
            _ => None,
        }
    }
    pub fn set_bytes(&mut self, k: &str, v: Vec<u8>) {
        self.fields.insert(k.into(), FieldValue::Bytes(v));
    }
    pub fn get_optional_string(&self, k: &str) -> Option<Option<&str>> {
        match self.fields.get(k) {
            Some(FieldValue::OptionalString(v)) => Some(v.as_deref()),
            _ => None,
        }
    }
    pub fn set_optional_string(&mut self, k: &str, v: Option<String>) {
        self.fields.insert(k.into(), FieldValue::OptionalString(v));
    }
    pub fn get_struct(&self, k: &str) -> Option<&FieldMap> {
        match self.fields.get(k) {
            Some(FieldValue::Struct(v)) => Some(v),
            _ => None,
        }
    }
    pub fn set_struct(&mut self, k: &str, v: FieldMap) {
        self.fields
            .insert(k.into(), FieldValue::Struct(Box::new(v)));
    }
    pub fn get_optional_struct(&self, k: &str) -> Option<Option<&FieldMap>> {
        match self.fields.get(k) {
            Some(FieldValue::OptionalStruct(v)) => Some(v.as_deref()),
            _ => None,
        }
    }
    pub fn set_optional_struct(&mut self, k: &str, v: Option<FieldMap>) {
        self.fields
            .insert(k.into(), FieldValue::OptionalStruct(v.map(Box::new)));
    }
    /// Write an absent `optional<T>` for a T with no `Option` alternative of its
    /// own — every scalar. `get_<scalar>` already reads this back as `None`.
    pub fn set_null(&mut self, k: &str) {
        self.fields.insert(k.into(), FieldValue::Null);
    }

    /// Store a sum value: the active variant's tag and payload (None for a
    /// unit variant).
    pub fn set_variant(&mut self, k: &str, tag: &str, value: Option<FieldValue>) {
        self.fields.insert(
            k.into(),
            FieldValue::Variant {
                tag: tag.into(),
                value: value.map(Box::new),
            },
        );
    }

    /// Read a sum value: (tag, payload). Returns None if the field is absent
    /// or not a variant.
    pub fn get_variant(&self, k: &str) -> Option<(&str, Option<&FieldValue>)> {
        if let Some(FieldValue::Variant { tag, value }) = self.fields.get(k) {
            Some((tag, value.as_deref()))
        } else {
            None
        }
    }
}

// SchemaField - carries nested field info for struct types

#[cfg(feature = "worker")]
#[derive(Debug, Clone, Default)]
pub struct SchemaField {
    pub name: String,
    pub typ: String,
    pub fields: Vec<SchemaField>, // nested schema for struct / list<struct> / optional<struct>
    pub variants: Vec<SchemaVariant>, // for sum<...>
    pub tags: HashMap<String, String>,
    /// The key's own schema, for a map or an omap that travels as a list of
    /// [key, value] entries.
    pub key: Option<Box<SchemaField>>,
}

/// One arm of a sum: a tag and its payload schema (None for a unit variant).
#[cfg(feature = "worker")]
#[derive(Debug, Clone, Default)]
pub struct SchemaVariant {
    pub name: String,
    pub payload: Option<Box<SchemaField>>,
}

#[cfg(feature = "worker")]
fn parse_schema_fields(arr: &[Value]) -> Vec<SchemaField> {
    arr.iter()
        .map(|f| {
            let name = f["name"]
                .as_str()
                .unwrap_or_else(|| panic!("schema field has no name: {f}"));
            parse_schema_node(f, name)
        })
        .collect()
}

/// Parses one schema node: a named field, or, named "", the type under test.
#[cfg(feature = "worker")]
fn parse_schema_node(f: &Value, name: &str) -> SchemaField {
    let typ = f["type"]
        .as_str()
        .unwrap_or_else(|| panic!("schema node {name:?} has no type: {f}"))
        .to_string();
    let fields = f["fields"]
        .as_array()
        .map(|a| parse_schema_fields(a))
        .unwrap_or_default();
    let variants = f["variants"]
        .as_array()
        .map(|a| parse_schema_variants(a))
        .unwrap_or_default();
    let key = f
        .get("key")
        .filter(|k| !k.is_null())
        .map(|k| Box::new(parse_schema_node(k, "")));
    let tags = f["tags"]
        .as_object()
        .map(|o| {
            o.iter()
                .filter_map(|(k, v)| Some((k.clone(), v.as_str()?.to_string())))
                .collect()
        })
        .unwrap_or_default();
    SchemaField {
        name: name.to_string(),
        typ,
        fields,
        variants,
        tags,
        key,
    }
}

#[cfg(feature = "worker")]
fn parse_schema_variants(arr: &[Value]) -> Vec<SchemaVariant> {
    arr.iter()
        .map(|v| {
            let name = v["name"]
                .as_str()
                .unwrap_or_else(|| panic!("schema variant has no name: {v}"))
                .to_string();
            let payload = v.get("payload").filter(|p| !p.is_null()).map(|p| {
                // A payload is one SchemaField; reuse the field parser via a 1-elem slice.
                Box::new(parse_schema_fields(std::slice::from_ref(p)).remove(0))
            });
            SchemaVariant { name, payload }
        })
        .collect()
}

/// Every kind this library implements: the names a schema type string starts with.
#[cfg(feature = "worker")]
const KINDS: &[&str] = &[
    "uint8", "uint16", "uint32", "uint64", "uint128", "int8", "int16", "int32", "int64", "int128",
    "float32", "float64", "bool", "string", "bytes", "struct", "optional", "list", "array", "map",
    "enum", "sum", "int", "bits", "float16", "bfloat16", "set", "bag", "omap", "ref",
];

/// Splits on every comma not nested inside `<>` or `[]`.
#[cfg(feature = "worker")]
fn split_top_level(s: &str) -> Vec<&str> {
    let mut parts = Vec::new();
    let (mut depth, mut start) = (0i32, 0);
    for (i, c) in s.char_indices() {
        match c {
            '[' | '<' => depth += 1,
            ']' | '>' => depth -= 1,
            ',' if depth == 0 => {
                parts.push(&s[start..i]);
                start = i + 1;
            }
            _ => {}
        }
    }
    parts.push(&s[start..]);
    parts
}

/// Every kind in the schema this library does not implement, sorted. An unknown
/// kind's parameters are not looked into, since nothing here knows their shape.
#[cfg(feature = "worker")]
fn unsupported_kinds(schema: &SchemaField, defs: &HashMap<String, SchemaField>) -> Vec<String> {
    fn typ(t: &str, missing: &mut std::collections::BTreeSet<String>) {
        let (base, inner) = match t.split_once('<') {
            Some((base, rest)) => (base, rest.strip_suffix('>')),
            None => (t, None),
        };
        if !KINDS.contains(&base) {
            missing.insert(base.to_string());
            return;
        }
        let Some(inner) = inner.filter(|_| base != "enum" && base != "sum" && base != "ref") else {
            return;
        };
        let params = split_top_level(inner);
        let params = if base == "array" {
            &params[..1]
        } else {
            &params[..]
        };
        for p in params {
            typ(p.trim(), missing);
        }
    }
    fn field(sf: &SchemaField, missing: &mut std::collections::BTreeSet<String>) {
        typ(&sf.typ, missing);
        for f in &sf.fields {
            field(f, missing);
        }
        for v in &sf.variants {
            if let Some(p) = &v.payload {
                field(p, missing);
            }
        }
        if let Some(k) = &sf.key {
            field(k, missing);
        }
    }
    let mut missing = std::collections::BTreeSet::new();
    field(schema, &mut missing);
    for def in defs.values() {
        field(def, &mut missing);
    }
    missing.into_iter().collect()
}

/// Decodes a map or an omap that travels as [key, value] entries, in their
/// order: an omap's order is part of its value, and a map with keys no JSON
/// object can carry has no HashMap to hold them.
#[cfg(feature = "worker")]
fn decode_entries(fm: &mut FieldMap, sf: &SchemaField, v: &Value) -> Result<(), String> {
    let pairs = v
        .as_array()
        .ok_or_else(|| format!("{}: expected a list of [key, value] entries", sf.typ))?;
    let (key_sf, val_sf) = entry_schemas(sf);
    let mut out = Vec::with_capacity(pairs.len());
    for (i, pair) in pairs.iter().enumerate() {
        let [k, val] = pair.as_array().map(Vec::as_slice).unwrap_or_default() else {
            return Err(format!(
                "[{i}]: an entry is a [key, value] pair, got {pair}"
            ));
        };
        let mut tmp = FieldMap::new();
        decode_field(&mut tmp, &key_sf, k).map_err(|e| format!("[{i}] key: {e}"))?;
        decode_field(&mut tmp, &val_sf, val).map_err(|e| format!("[{i}] value: {e}"))?;
        out.push((
            tmp.fields.remove("k").expect("decode_field sets its field"),
            tmp.fields.remove("v").expect("decode_field sets its field"),
        ));
    }
    fm.fields.insert(sf.name.clone(), FieldValue::Entries(out));
    Ok(())
}

/// The inverse of [`decode_entries`].
#[cfg(feature = "worker")]
fn encode_entries(sf: &SchemaField, fv: &FieldValue) -> Result<Value, String> {
    let FieldValue::Entries(entries) = fv else {
        return Err(format!("type mismatch {}", sf.typ));
    };
    let (key_sf, val_sf) = entry_schemas(sf);
    let out: Result<Vec<_>, String> = entries
        .iter()
        .enumerate()
        .map(|(i, (k, v))| {
            Ok(json!([
                encode_field(&key_sf, k).map_err(|e| format!("[{i}] key: {e}"))?,
                encode_field(&val_sf, v).map_err(|e| format!("[{i}] value: {e}"))?,
            ]))
        })
        .collect();
    Ok(Value::Array(out?))
}

/// The schemas of an entry's key and value, named "k" and "v".
#[cfg(feature = "worker")]
fn entry_schemas(sf: &SchemaField) -> (SchemaField, SchemaField) {
    let mut key_sf = (**sf.key.as_ref().expect("an entry list has a key schema")).clone();
    key_sf.name = "k".into();
    let val_sf = SchemaField {
        name: "v".into(),
        typ: map_value_type(&sf.typ).to_string(),
        fields: sf.fields.clone(),
        ..Default::default()
    };
    (key_sf, val_sf)
}

#[cfg(feature = "worker")]
fn map_value_type(typ: &str) -> &str {
    let open = typ.find('<').expect("a map type has parameters"); // "map<" or "omap<"
    let inner = &typ[open + 1..typ.len() - 1];
    let mut depth = 0i32;
    for (i, c) in inner.char_indices() {
        match c {
            '[' | '<' => depth += 1,
            ']' | '>' => depth -= 1,
            ',' if depth == 0 => return inner[i + 1..].trim(),
            _ => {}
        }
    }
    ""
}

/// The layout of a `float16` or a `bfloat16`.
#[cfg(feature = "worker")]
fn half_format(typ: &str) -> half::Format {
    if typ == "bfloat16" {
        half::BFLOAT16
    } else {
        half::FLOAT16
    }
}

#[cfg(feature = "worker")]
thread_local! {
    /// What each ref<Name> in the bound schema stands for, from the bind
    /// message's definitions. The worker loop binds one schema at a time, on
    /// one thread, so only the bound schema's definitions are ever in use.
    static DEFINITIONS: RefCell<HashMap<String, SchemaField>> = RefCell::new(HashMap::new());
}

/// Makes `defs` the definitions refs resolve against.
#[cfg(feature = "worker")]
pub(crate) fn set_definitions(defs: HashMap<String, SchemaField>) {
    DEFINITIONS.with(|d| *d.borrow_mut() = defs);
}

#[cfg(feature = "worker")]
fn parse_definitions(v: &Value) -> HashMap<String, SchemaField> {
    v.as_object()
        .map(|o| {
            o.iter()
                .map(|(name, node)| (name.clone(), parse_schema_node(node, "")))
                .collect()
        })
        .unwrap_or_default()
}

/// A node whose type is ref<Name> stands for the definition Name, under the
/// node's own name; any other node stands for itself.
#[cfg(feature = "worker")]
fn resolve_ref(sf: SchemaField) -> Result<SchemaField, String> {
    let Some(name) = sf
        .typ
        .strip_prefix("ref<")
        .and_then(|r| r.strip_suffix('>'))
    else {
        return Ok(sf);
    };
    let def = DEFINITIONS
        .with(|d| d.borrow().get(name).cloned())
        .ok_or_else(|| {
            format!(
                "{} refers to {name}, which the definitions do not hold",
                sf.name
            )
        })?;
    Ok(SchemaField {
        name: sf.name,
        ..def
    })
}

/// Reads the one-key object a sum, an option or an enum travels as.
#[cfg(feature = "worker")]
fn single_tag(v: &Value) -> Result<(&str, &Value), String> {
    let obj = v
        .as_object()
        .ok_or_else(|| format!("expected a one-key object, got {v}"))?;
    if obj.len() != 1 {
        return Err(format!("expected exactly one tag, got {}", obj.len()));
    }
    let (tag, payload) = obj.iter().next().unwrap();
    Ok((tag.as_str(), payload))
}

/// The arms of `enum<a,b,c>`.
#[cfg(feature = "worker")]
fn enum_arms(typ: &str) -> Vec<&str> {
    typ["enum<".len()..typ.len() - 1]
        .split(',')
        .map(str::trim)
        .collect()
}

/// Decodes the "data" of a request, a value of the type under test.
#[cfg(feature = "worker")]
pub fn decode_value(root: &SchemaField, data: &Value) -> Result<FieldValue, String> {
    let mut tmp = FieldMap::new();
    decode_field(&mut tmp, root, data)?;
    Ok(tmp
        .fields
        .remove(&root.name)
        .expect("decode_field sets its field"))
}

/// The inverse of [`decode_value`].
#[cfg(feature = "worker")]
pub fn encode_value(root: &SchemaField, v: &FieldValue) -> Result<Value, String> {
    encode_field(root, v)
}

#[cfg(feature = "worker")]
pub fn decode_field_map(data: &Value, schema: &[SchemaField]) -> Result<FieldMap, String> {
    let obj = data.as_object().ok_or("data is not an object")?;
    if let Some(k) = obj.keys().find(|k| !schema.iter().any(|sf| &sf.name == *k)) {
        return Err(format!("field {k:?} is not in the schema"));
    }
    let mut fm = FieldMap::new();
    for sf in schema {
        let v = obj
            .get(&sf.name)
            .ok_or_else(|| format!("field {:?} is missing from the data", sf.name))?;
        decode_field(&mut fm, sf, v)?;
    }
    Ok(fm)
}

#[cfg(feature = "worker")]
fn decode_field(fm: &mut FieldMap, sf: &SchemaField, v: &Value) -> Result<(), String> {
    if sf.typ.starts_with("ref<") {
        return decode_field(fm, &resolve_ref(sf.clone())?, v);
    }
    let name = sf.name.as_str();
    match sf.typ.as_str() {
        "uint8" => fm.set_u8(name, v.as_u64().ok_or("uint8")? as u8),
        "uint16" => fm.set_u16(name, v.as_u64().ok_or("uint16")? as u16),
        "uint32" => fm.set_u32(name, v.as_u64().ok_or("uint32")? as u32),
        "uint64" => {
            let s = v.as_str().ok_or("u64 must be string")?;
            fm.set_u64(name, s.parse::<u64>().map_err(|e| e.to_string())?);
        }
        // Parsed at full width: folding these into the u64/i64 branch truncates
        // everything above 2^64.
        "uint128" => {
            let s = v.as_str().ok_or("u128 must be string")?;
            fm.set_u128(name, s.parse::<u128>().map_err(|e| e.to_string())?);
        }
        "int8" => fm.set_i8(name, v.as_i64().ok_or("int8")? as i8),
        "int16" => fm.set_i16(name, v.as_i64().ok_or("int16")? as i16),
        "int32" => fm.set_i32(name, v.as_i64().ok_or("int32")? as i32),
        "int64" => {
            let s = v.as_str().ok_or("i64 must be string")?;
            fm.set_i64(name, s.parse::<i64>().map_err(|e| e.to_string())?);
        }
        "int128" => {
            let s = v.as_str().ok_or("i128 must be string")?;
            fm.set_i128(name, s.parse::<i128>().map_err(|e| e.to_string())?);
        }
        "float32" => {
            let s = v.as_str().ok_or("f32 must be hex")?;
            let b = hex::decode(s).map_err(|e| e.to_string())?;
            if b.len() != 4 {
                return Err("f32: expected 4 bytes".into());
            }
            fm.set_f32(
                name,
                f32::from_bits(u32::from_le_bytes(b.try_into().unwrap())),
            );
        }
        "float64" => {
            let s = v.as_str().ok_or("f64 must be hex")?;
            let b = hex::decode(s).map_err(|e| e.to_string())?;
            if b.len() != 8 {
                return Err("f64: expected 8 bytes".into());
            }
            fm.set_f64(
                name,
                f64::from_bits(u64::from_le_bytes(b.try_into().unwrap())),
            );
        }
        "float16" | "bfloat16" => {
            let s = v.as_str().ok_or("a 16-bit float must be hex")?;
            let b = hex::decode(s).map_err(|e| e.to_string())?;
            let bits: [u8; 2] = b
                .try_into()
                .map_err(|_| format!("{}: expected 2 bytes", sf.typ))?;
            fm.set_f32(name, half_format(&sf.typ).decode(u16::from_le_bytes(bits)));
        }
        "bool" => fm.set_bool(name, v.as_bool().ok_or("bool")?),
        "string" => fm.set_string(name, v.as_str().ok_or("string")?.to_string()),
        "bytes" => {
            let s = v.as_str().ok_or("bytes must be hex")?;
            fm.set_bytes(name, hex::decode(s).map_err(|e| e.to_string())?);
        }
        "int" => {
            let s = v.as_str().ok_or("int must be a decimal string")?;
            fm.set_int(name, s.parse()?);
        }
        "bits" => {
            let s = v.as_str().ok_or("bits must be a string of 0 and 1")?;
            let bits = s
                .chars()
                .map(|c| match c {
                    '0' => Ok(false),
                    '1' => Ok(true),
                    _ => Err(format!("bits are a string of 0 and 1, got {s:?}")),
                })
                .collect::<Result<Vec<_>, _>>()?;
            fm.set_list_bool(name, bits);
        }
        "struct" => {
            let nested = decode_field_map(v, &sf.fields)?;
            fm.set_struct(name, nested);
        }
        typ if typ.starts_with("list<") => {
            let elem = &typ[5..typ.len() - 1];
            decode_list(fm, sf, elem, v)?;
        }
        // Held as the list it travels as; the order is the runner's to ignore.
        typ if typ.starts_with("set<") || typ.starts_with("bag<") => {
            let elem = &typ[4..typ.len() - 1];
            decode_list(fm, sf, elem, v)?;
        }
        _ if sf.key.is_some() => decode_entries(fm, sf, v)?,
        typ if typ.starts_with("optional<") => {
            let elem = &typ[9..typ.len() - 1];
            decode_optional(fm, sf, elem, v)?;
        }
        // An array<T,N> is a list whose length the schema fixes, so it shares
        // decode_list outright and adds only the length check.
        typ if typ.starts_with("array<") => {
            let (elem, want) = array_parts(typ)?;
            decode_list(fm, sf, elem, v)?;
            let got = v.as_array().map(|a| a.len()).unwrap_or(0);
            if got != want {
                return Err(format!("array {name}: expected {want} elements, got {got}"));
            }
        }
        // enum<a,b,c>: on the wire {arm: null}, like a sum's unit arm. Held as
        // the arm's name, a plain String, not a payload-less Variant: that is
        // the sum representation and would leave a String-typed model field
        // unreadable.
        typ if typ.starts_with("enum<") => {
            let (tag, payload) = single_tag(v)?;
            if !payload.is_null() {
                return Err(format!("enum arm {tag} carries {payload}, not null"));
            }
            if !enum_arms(typ).contains(&tag) {
                return Err(format!("{tag} is not an arm of {typ}"));
            }
            fm.set_string(name, tag.to_string());
        }
        typ if typ.starts_with("sum<") => {
            let (tag, payload) = single_tag(v)?;
            let sv = sf
                .variants
                .iter()
                .find(|x| x.name == tag)
                .ok_or_else(|| format!("unknown variant {tag}"))?;
            match &sv.payload {
                None if !payload.is_null() => {
                    return Err(format!("variant {tag} carries nothing, got {payload}"));
                }
                None => fm.set_variant(name, tag, None),
                Some(p) => {
                    let mut tmp = FieldMap::new();
                    decode_field(&mut tmp, p, payload)?;
                    fm.set_variant(name, tag, tmp.fields.remove(&p.name));
                }
            }
        }
        typ if typ.starts_with("map<") => {
            let val_type = map_value_type(typ).to_string();
            let obj = v
                .as_object()
                .ok_or_else(|| format!("map field {} is not object", name))?;
            let mut map = HashMap::new();
            for (k, item) in obj {
                let val_sf = SchemaField {
                    name: k.clone(),
                    typ: val_type.clone(),
                    fields: sf.fields.clone(),
                    ..Default::default()
                };
                let mut tmp = FieldMap::new();
                decode_field(&mut tmp, &val_sf, item)?;
                if let Some(val) = tmp.fields.remove(k) {
                    map.insert(k.clone(), val);
                }
            }
            fm.set_map(name, map);
        }
        _ => return Err(format!("unknown type {}", sf.typ)),
    }
    Ok(())
}

/// Split "array<T,N>" into its element type and length.
#[cfg(feature = "worker")]
fn array_parts(typ: &str) -> Result<(&str, usize), String> {
    let inner = &typ[6..typ.len() - 1];
    let comma = inner
        .rfind(',')
        .ok_or_else(|| format!("array type {typ} has no length"))?;
    let n = inner[comma + 1..]
        .trim()
        .parse::<usize>()
        .map_err(|e| e.to_string())?;
    Ok((inner[..comma].trim(), n))
}

/// Decodes every element through `decode_field`, so a list supports exactly the
/// element types a bare field does. The match below only names the `Vec` each
/// element type packs into; it holds no decoding logic.
#[cfg(feature = "worker")]
fn decode_list(fm: &mut FieldMap, sf: &SchemaField, elem: &str, v: &Value) -> Result<(), String> {
    let arr = v.as_array().ok_or("list must be array")?;

    // Each element is decoded as if it were a one-field record, then unwrapped.
    let elem_sf = resolve_ref(SchemaField {
        name: "e".to_string(),
        typ: elem.to_string(),
        fields: sf.fields.clone(),
        ..Default::default()
    })?;
    let elem = elem_sf.typ.as_str();
    let mut vals = Vec::with_capacity(arr.len());
    for (i, item) in arr.iter().enumerate() {
        let mut tmp = FieldMap::new();
        decode_field(&mut tmp, &elem_sf, item).map_err(|e| format!("[{i}]: {e}"))?;
        vals.push(
            tmp.fields
                .remove("e")
                .ok_or(format!("[{i}]: element did not decode"))?,
        );
    }

    // Pack the decoded elements into the typed list variant for this element type.
    macro_rules! pack {
        ($list:ident, $scalar:ident) => {{
            let mut out = Vec::with_capacity(vals.len());
            for (i, fv) in vals.into_iter().enumerate() {
                match fv {
                    FieldValue::$scalar(x) => out.push(x),
                    other => return Err(format!("[{i}]: list<{elem}> got {other:?}")),
                }
            }
            FieldValue::$list(out)
        }};
    }
    let packed = match elem {
        "uint8" => pack!(Bytes, U8),
        "uint16" => pack!(ListU16, U16),
        "uint32" => pack!(ListU32, U32),
        "uint64" => pack!(ListU64, U64),
        "int8" => pack!(ListI8, I8),
        "int16" => pack!(ListI16, I16),
        "int32" => pack!(ListI32, I32),
        "int64" => pack!(ListI64, I64),
        "uint128" => pack!(ListU128, U128),
        "int128" => pack!(ListI128, I128),
        "float32" => pack!(ListF32, F32),
        "float64" => pack!(ListF64, F64),
        "float16" | "bfloat16" => pack!(ListF32, F32),
        "bool" => pack!(ListBool, Bool),
        "string" => pack!(ListString, Str),
        "bytes" => pack!(ListBytes, Bytes),
        "int" => pack!(ListInt, Int),
        "bits" => pack!(ListBits, ListBool),
        "struct" => {
            let mut out = Vec::with_capacity(vals.len());
            for (i, fv) in vals.into_iter().enumerate() {
                match fv {
                    FieldValue::Struct(b) => out.push(*b),
                    other => return Err(format!("[{i}]: list<struct> got {other:?}")),
                }
            }
            FieldValue::ListStruct(out)
        }
        _ => return Err(format!("unsupported list element type {}", elem)),
    };
    fm.fields.insert(sf.name.clone(), packed);
    Ok(())
}

#[cfg(feature = "worker")]
fn decode_optional(
    fm: &mut FieldMap,
    sf: &SchemaField,
    elem: &str,
    tagged: &Value,
) -> Result<(), String> {
    let (tag, v) = single_tag(tagged)?;
    if !matches!(tag, "none" | "some") {
        return Err(format!("an option is none or some, not {tag}"));
    }
    if tag == "some" && elem.starts_with("optional<") {
        let inner_sf = SchemaField {
            name: sf.name.clone(),
            typ: elem.to_string(),
            fields: sf.fields.clone(),
            ..Default::default()
        };
        let mut tmp = FieldMap::new();
        decode_field(&mut tmp, &inner_sf, v)?;
        let inner = tmp
            .fields
            .remove(&sf.name)
            .expect("decode_field sets its field");
        fm.fields
            .insert(sf.name.clone(), FieldValue::Some(Box::new(inner)));
        return Ok(());
    }
    if tag == "none" {
        if !v.is_null() {
            return Err(format!("option none carries {v}, not null"));
        }
        match elem {
            "string" => fm.set_optional_string(&sf.name, None),
            "struct" => fm.set_optional_struct(&sf.name, None),
            _ => {
                fm.fields.insert(sf.name.clone(), FieldValue::Null);
            }
        }
        return Ok(());
    }
    match elem {
        "string" => fm.set_optional_string(
            &sf.name,
            Some(v.as_str().ok_or("optional<string>")?.to_string()),
        ),
        "struct" => {
            let nested = decode_field_map(v, &sf.fields)?;
            fm.set_optional_struct(&sf.name, Some(nested));
        }
        _ => {
            let inner = SchemaField {
                name: sf.name.clone(),
                typ: elem.to_string(),
                ..Default::default()
            };
            let mut tmp = FieldMap::new();
            decode_field(&mut tmp, &inner, v)?;
            if let Some(val) = tmp.fields.remove(&sf.name) {
                fm.fields.insert(sf.name.clone(), val);
            }
        }
    }
    Ok(())
}

#[cfg(feature = "worker")]
pub fn encode_field_map(fm: &FieldMap, schema: &[SchemaField]) -> Result<Value, String> {
    let mut map = serde_json::Map::new();
    for sf in schema {
        let fv = fm
            .fields
            .get(&sf.name)
            .ok_or_else(|| format!("field {:?} is not set", sf.name))?;
        let encoded = encode_field(sf, fv)?;
        map.insert(sf.name.clone(), encoded);
    }
    Ok(Value::Object(map))
}

#[cfg(feature = "worker")]
fn encode_field(sf: &SchemaField, fv: &FieldValue) -> Result<Value, String> {
    if sf.typ.starts_with("ref<") {
        return encode_field(&resolve_ref(sf.clone())?, fv);
    }
    match sf.typ.as_str() {
        "uint8" => {
            if let FieldValue::U8(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch u8".into())
            }
        }
        "uint16" => {
            if let FieldValue::U16(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch u16".into())
            }
        }
        "uint32" => {
            if let FieldValue::U32(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch u32".into())
            }
        }
        "uint64" => {
            if let FieldValue::U64(v) = fv {
                Ok(json!(v.to_string()))
            } else {
                Err("type mismatch u64".into())
            }
        }
        "uint128" => {
            if let FieldValue::U128(v) = fv {
                Ok(json!(v.to_string()))
            } else {
                Err("type mismatch u128".into())
            }
        }
        "int8" => {
            if let FieldValue::I8(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch i8".into())
            }
        }
        "int16" => {
            if let FieldValue::I16(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch i16".into())
            }
        }
        "int32" => {
            if let FieldValue::I32(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch i32".into())
            }
        }
        "int64" => {
            if let FieldValue::I64(v) = fv {
                Ok(json!(v.to_string()))
            } else {
                Err("type mismatch i64".into())
            }
        }
        "int128" => {
            if let FieldValue::I128(v) = fv {
                Ok(json!(v.to_string()))
            } else {
                Err("type mismatch i128".into())
            }
        }
        "float32" => {
            if let FieldValue::F32(v) = fv {
                Ok(json!(hex::encode(v.to_bits().to_le_bytes())))
            } else {
                Err("type mismatch f32".into())
            }
        }
        "float64" => {
            if let FieldValue::F64(v) = fv {
                Ok(json!(hex::encode(v.to_bits().to_le_bytes())))
            } else {
                Err("type mismatch f64".into())
            }
        }
        "float16" | "bfloat16" => {
            if let FieldValue::F32(v) = fv {
                Ok(json!(hex::encode(
                    half_format(&sf.typ).encode(*v).to_le_bytes()
                )))
            } else {
                Err(format!("type mismatch {}", sf.typ))
            }
        }
        "bool" => {
            if let FieldValue::Bool(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch bool".into())
            }
        }
        "string" => {
            if let FieldValue::Str(v) = fv {
                Ok(json!(v))
            } else {
                Err("type mismatch string".into())
            }
        }
        "bytes" => {
            if let FieldValue::Bytes(v) = fv {
                Ok(json!(hex::encode(v)))
            } else {
                Err("type mismatch bytes".into())
            }
        }
        "struct" => {
            if let FieldValue::Struct(nested) = fv {
                encode_field_map(nested, &sf.fields)
            } else {
                Err("type mismatch struct".into())
            }
        }
        "int" => {
            if let FieldValue::Int(v) = fv {
                Ok(json!(v.to_string()))
            } else {
                Err("type mismatch int".into())
            }
        }
        "bits" => {
            if let FieldValue::ListBool(v) = fv {
                Ok(json!(v
                    .iter()
                    .map(|&b| if b { '1' } else { '0' })
                    .collect::<String>()))
            } else {
                Err("type mismatch bits".into())
            }
        }
        typ if typ.starts_with("list<") => {
            let elem = &typ[5..typ.len() - 1];
            encode_list(sf, elem, fv)
        }
        typ if typ.starts_with("set<") || typ.starts_with("bag<") => {
            let elem = &typ[4..typ.len() - 1];
            encode_list(sf, elem, fv)
        }
        _ if sf.key.is_some() => encode_entries(sf, fv),
        typ if typ.starts_with("optional<") => {
            let elem = &typ[9..typ.len() - 1];
            encode_optional(sf, elem, fv)
        }
        typ if typ.starts_with("array<") => {
            let (elem, _) = array_parts(typ)?;
            encode_list(sf, elem, fv)
        }
        typ if typ.starts_with("enum<") => {
            if let FieldValue::Str(v) = fv {
                Ok(json!({ v: null }))
            } else {
                Err("type mismatch enum".into())
            }
        }
        typ if typ.starts_with("sum<") => {
            let FieldValue::Variant { tag, value } = fv else {
                return Err("type mismatch sum".into());
            };
            let sv = sf
                .variants
                .iter()
                .find(|x| &x.name == tag)
                .ok_or_else(|| format!("unknown variant {tag}"))?;
            let mut out = serde_json::Map::new();
            let payload = match (&sv.payload, value.as_deref()) {
                (None, _) => Value::Null,
                (Some(p), Some(v)) => encode_field(p, v)?,
                (Some(_), None) => return Err(format!("variant {tag} needs a payload")),
            };
            out.insert(tag.clone(), payload);
            Ok(Value::Object(out))
        }
        typ if typ.starts_with("map<") => {
            if let FieldValue::Map(map) = fv {
                let val_type = map_value_type(typ).to_string();
                let mut out = serde_json::Map::new();
                for (k, v) in map {
                    let val_sf = SchemaField {
                        name: k.clone(),
                        typ: val_type.clone(),
                        fields: sf.fields.clone(),
                        ..Default::default()
                    };
                    out.insert(k.clone(), encode_field(&val_sf, v)?);
                }
                Ok(Value::Object(out))
            } else {
                Err("type mismatch map".into())
            }
        }
        _ => Err(format!("unknown type {}", sf.typ)),
    }
}

#[cfg(feature = "worker")]
/// Inverse of `decode_list` and the same shape: the match unpacks the typed list
/// variant, then every element goes back out through `encode_field`.
fn encode_list(sf: &SchemaField, elem: &str, fv: &FieldValue) -> Result<Value, String> {
    let elem_sf = resolve_ref(SchemaField {
        name: "e".to_string(),
        typ: elem.to_string(),
        fields: sf.fields.clone(),
        ..Default::default()
    })?;
    let elem = elem_sf.typ.as_str();
    // Unpack the typed list into per-element FieldValues.
    macro_rules! unpack {
        ($list:ident, $scalar:ident) => {
            if let FieldValue::$list(v) = fv {
                v.iter()
                    .cloned()
                    .map(FieldValue::$scalar)
                    .collect::<Vec<_>>()
            } else {
                return Err(format!("type mismatch list<{elem}>"));
            }
        };
    }
    let vals = match elem {
        "uint8" => unpack!(Bytes, U8),
        "uint16" => unpack!(ListU16, U16),
        "uint32" => unpack!(ListU32, U32),
        "uint64" => unpack!(ListU64, U64),
        "int8" => unpack!(ListI8, I8),
        "int16" => unpack!(ListI16, I16),
        "int32" => unpack!(ListI32, I32),
        "int64" => unpack!(ListI64, I64),
        "uint128" => unpack!(ListU128, U128),
        "int128" => unpack!(ListI128, I128),
        "float32" => unpack!(ListF32, F32),
        "float64" => unpack!(ListF64, F64),
        "float16" | "bfloat16" => unpack!(ListF32, F32),
        "bool" => unpack!(ListBool, Bool),
        "string" => unpack!(ListString, Str),
        "bytes" => unpack!(ListBytes, Bytes),
        "int" => unpack!(ListInt, Int),
        "bits" => unpack!(ListBits, ListBool),
        "struct" => {
            if let FieldValue::ListStruct(v) = fv {
                let arr: Result<Vec<_>, _> = v
                    .iter()
                    .map(|nested| encode_field_map(nested, &elem_sf.fields))
                    .collect();
                return Ok(Value::Array(arr?));
            }
            return Err("type mismatch list<struct>".into());
        }
        _ => return Err(format!("unsupported list element type {}", elem)),
    };

    let out: Result<Vec<_>, _> = vals
        .iter()
        .enumerate()
        .map(|(i, x)| encode_field(&elem_sf, x).map_err(|e| format!("[{i}]: {e}")))
        .collect();
    Ok(Value::Array(out?))
}

#[cfg(feature = "worker")]
fn encode_optional(sf: &SchemaField, elem: &str, fv: &FieldValue) -> Result<Value, String> {
    let some = |v: Value| json!({ "some": v });
    let none = json!({ "none": null });
    // Dispatch on what the model actually stored, not on the element type:
    // decode_optional produces the dedicated Optional* variant, but a model may
    // hold a present value directly (a `#[serify(transparent)]` newtype writes
    // `Option<WireName>` as a plain String).
    match fv {
        FieldValue::OptionalString(v) => return Ok(v.as_ref().map_or(none, |s| some(json!(s)))),
        FieldValue::OptionalStruct(v) => {
            return match v {
                None => Ok(none),
                Some(nested) => Ok(some(encode_field_map(nested, &sf.fields)?)),
            };
        }
        FieldValue::Null => return Ok(none),
        FieldValue::Some(inner) => {
            let inner_sf = SchemaField {
                name: sf.name.clone(),
                typ: elem.to_string(),
                fields: sf.fields.clone(),
                ..Default::default()
            };
            return Ok(some(encode_field(&inner_sf, inner)?));
        }
        _ => {}
    }
    // A present optional<T> encodes exactly as its T does.
    let inner = SchemaField {
        name: sf.name.clone(),
        typ: elem.to_string(),
        fields: sf.fields.clone(),
        ..Default::default()
    };
    Ok(some(encode_field(&inner, fv)?))
}

// Suite / Type - multi-type multi-format runner

/// Serializes a value of the type under test.
#[cfg(feature = "worker")]
pub type SerializeFn = Box<dyn Fn(&FieldValue) -> Result<Vec<u8>, String>>;
/// Deserializes bytes into a value of the type under test.
#[cfg(feature = "worker")]
pub type DeserializeFn = Box<dyn Fn(&[u8]) -> Result<FieldValue, String>>;

/// Re-derives the value from the model instance the most recent call used.
#[cfg(feature = "worker")]
pub type ModelProbeFn = Box<dyn Fn() -> Option<FieldValue>>;

/// Adapts a FieldMap serializer to the value under test, which must then be a
/// record.
#[cfg(feature = "worker")]
fn record_serializer<F>(f: F) -> SerializeFn
where
    F: Fn(&FieldMap) -> Result<Vec<u8>, String> + 'static,
{
    Box::new(move |v| match v {
        FieldValue::Struct(fm) => f(fm),
        other => Err(format!(
            "this serializer takes a record's FieldMap, but the type under test is not a \
             record ({other:?}): register it with Format::model and a SerifyModel"
        )),
    })
}

/// Adapts a FieldMap deserializer to return the value under test.
#[cfg(feature = "worker")]
fn record_deserializer<F>(f: F) -> DeserializeFn
where
    F: Fn(&[u8]) -> Result<FieldMap, String> + 'static,
{
    Box::new(move |b| f(b).map(|fm| FieldValue::Struct(Box::new(fm))))
}

/// Lets `--audit` probe the model a call actually used; otherwise a model format
/// is a pure conversion and the probes only see a FieldMap the worker never
/// touched.
#[cfg(feature = "worker")]
struct ModelHook {
    /// The model's state on entry. Unused for deserialize.
    before: Rc<RefCell<Option<FieldValue>>>,
    probe: ModelProbeFn,
}

/// A named serialization format with optional serializer and deserializer.
#[cfg(feature = "worker")]
pub struct Format {
    serializer: Option<SerializeFn>,
    deserializer: Option<DeserializeFn>,
    /// Set only by [`Format::model`]; `None` means the worker's functions speak
    /// the FieldMap directly, so the value handed to them already is the live
    /// state.
    ser_hook: Option<ModelHook>,
    deser_hook: Option<ModelHook>,
}

#[cfg(feature = "worker")]
impl Format {
    pub fn new() -> Self {
        Self {
            serializer: None,
            deserializer: None,
            ser_hook: None,
            deser_hook: None,
        }
    }

    /// Both directions in one call: `Format::pair(serialize, deserialize)`.
    pub fn pair<S, D>(serialize: S, deserialize: D) -> Self
    where
        S: Fn(&FieldMap) -> Result<Vec<u8>, String> + 'static,
        D: Fn(&[u8]) -> Result<FieldMap, String> + 'static,
    {
        Self {
            serializer: Some(record_serializer(serialize)),
            deserializer: Some(record_deserializer(deserialize)),
            ser_hook: None,
            deser_hook: None,
        }
    }

    /// Serialize direction only; the deserialize direction reports SKIPPED. For a
    /// worker whose SDK has no decoder for this type.
    pub fn serialize_only<S>(serialize: S) -> Self
    where
        S: Fn(&FieldMap) -> Result<Vec<u8>, String> + 'static,
    {
        Self {
            serializer: Some(record_serializer(serialize)),
            deserializer: None,
            ser_hook: None,
            deser_hook: None,
        }
    }

    /// The canonical worker pattern: a format whose functions speak the model
    /// `M` and never see a FieldMap. serify converts on the way in and out, so
    /// the worker registers its own codec methods directly:
    ///
    /// ```ignore
    /// Format::model::<AllTypes>()
    ///     .serializer(AllTypes::marshal)
    ///     .deserializer(AllTypes::unmarshal)
    /// ```
    ///
    /// `M` needs `#[derive(SerifyModel)]` or a hand-written impl; a sum under
    /// test is an enum deriving it. Use [`Format::new`] instead when a record
    /// has no natural struct — the audit fixtures deliberately work at FieldMap
    /// level.
    pub fn model<M: SerifyModel + 'static>() -> ModelFormat<M> {
        ModelFormat::new()
    }

    pub fn serializer<F>(mut self, f: F) -> Self
    where
        F: Fn(&FieldMap) -> Result<Vec<u8>, String> + 'static,
    {
        self.serializer = Some(record_serializer(f));
        self
    }

    pub fn deserializer<F>(mut self, f: F) -> Self
    where
        F: Fn(&[u8]) -> Result<FieldMap, String> + 'static,
    {
        self.deserializer = Some(record_deserializer(f));
        self
    }
}

#[cfg(feature = "worker")]
impl Default for Format {
    fn default() -> Self {
        Self::new()
    }
}

/// A [`Format`] under construction whose serializer takes `&M` and whose
/// deserializer returns `M`; the conversion from and to the value under test
/// happens on the way in and out. Build it with [`Format::model`] and hand it to `Type::with_format`,
/// which takes anything that converts into a `Format`.
#[cfg(feature = "worker")]
pub struct ModelFormat<M> {
    format: Format,
    _model: std::marker::PhantomData<M>,
}

#[cfg(feature = "worker")]
impl<M: SerifyModel + 'static> ModelFormat<M> {
    fn new() -> Self {
        Self {
            format: Format::new(),
            _model: std::marker::PhantomData,
        }
    }

    /// Both directions in one call, mirroring [`Format::pair`].
    pub fn pair<S, D>(serialize: S, deserialize: D) -> Self
    where
        S: Fn(&M) -> Result<Vec<u8>, String> + 'static,
        D: Fn(&[u8]) -> Result<M, String> + 'static,
    {
        Self::new().serializer(serialize).deserializer(deserialize)
    }

    pub fn serializer<F>(mut self, f: F) -> Self
    where
        F: Fn(&M) -> Result<Vec<u8>, String> + 'static,
    {
        let live: Rc<RefCell<Option<M>>> = Rc::new(RefCell::new(None));
        let before: Rc<RefCell<Option<FieldValue>>> = Rc::new(RefCell::new(None));

        let live_ser = Rc::clone(&live);
        let before_ser = Rc::clone(&before);
        self.format.serializer = Some(Box::new(move |v| {
            let m = M::from_value(v)?;
            *before_ser.borrow_mut() = Some(m.to_value());
            let out = f(&m)?;
            // Moving the model moves its Vec/String headers, not the heap
            // buffers, so anything `out` aliases stays aliased.
            *live_ser.borrow_mut() = Some(m);
            Ok(out)
        }));

        let live_probe = Rc::clone(&live);
        self.format.ser_hook = Some(ModelHook {
            before,
            probe: Box::new(move || live_probe.borrow().as_ref().map(SerifyModel::to_value)),
        });
        self
    }

    pub fn deserializer<F>(mut self, f: F) -> Self
    where
        F: Fn(&[u8]) -> Result<M, String> + 'static,
    {
        let live: Rc<RefCell<Option<M>>> = Rc::new(RefCell::new(None));

        let live_de = Rc::clone(&live);
        self.format.deserializer = Some(Box::new(move |data| {
            let m = f(data)?;
            let v = m.to_value();
            // `v` is an owned copy; only the model still views the input
            // buffer once it is flipped.
            *live_de.borrow_mut() = Some(m);
            Ok(v)
        }));

        let live_probe = Rc::clone(&live);
        self.format.deser_hook = Some(ModelHook {
            before: Rc::new(RefCell::new(None)),
            probe: Box::new(move || live_probe.borrow().as_ref().map(SerifyModel::to_value)),
        });
        self
    }
}

#[cfg(feature = "worker")]
impl<M> From<ModelFormat<M>> for Format {
    fn from(m: ModelFormat<M>) -> Self {
        m.format
    }
}

/// One data type with named formats (each holding an optional serializer and deserializer).
#[cfg(feature = "worker")]
pub struct Type {
    formats: HashMap<String, Format>,
}

#[cfg(feature = "worker")]
impl Type {
    pub fn new() -> Self {
        Self {
            formats: HashMap::new(),
        }
    }

    /// Takes a [`Format`] or a [`ModelFormat`] — anything that converts into one.
    pub fn with_format(mut self, name: impl Into<String>, f: impl Into<Format>) -> Self {
        self.formats.insert(name.into(), f.into());
        self
    }
}

#[cfg(feature = "worker")]
impl Default for Type {
    fn default() -> Self {
        Self::new()
    }
}

/// Top-level worker configuration: a map of named types.
#[cfg(feature = "worker")]
pub struct Suite {
    types: HashMap<String, Type>,
}

#[cfg(feature = "worker")]
impl Suite {
    pub fn new() -> Self {
        Self {
            types: HashMap::new(),
        }
    }

    pub fn with_type(mut self, name: impl Into<String>, t: Type) -> Self {
        self.types.insert(name.into(), t);
        self
    }
}

#[cfg(feature = "worker")]
impl Default for Suite {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(feature = "worker")]
/// The protocol revision this library speaks. The runner requires an exact
/// match and refuses to start a worker reporting anything else.
const PROTOCOL_VERSION: u32 = 3;

/// XOR every byte in `buf` with 0xFF. Calling it twice restores the original
/// content (involution).
#[cfg(feature = "worker")]
fn xor_flip(buf: &mut [u8]) {
    for b in buf.iter_mut() {
        *b ^= 0xFF;
    }
}

// field_map_diffs and detect_zero_copy are crate-private: detect_zero_copy
// XOR-flips its buffer argument in place with no synchronization, which is safe
// only because the NDJSON loop that calls it is strictly sequential.

/// Compare two FieldMaps and return the list of top-level keys that differ.
#[cfg(feature = "worker")]
pub(crate) fn field_map_diffs(before: &FieldMap, after: &FieldMap) -> Vec<String> {
    let mut diffs = Vec::new();
    for k in before.fields.keys() {
        let bv = before.fields.get(k);
        let av = after.fields.get(k);
        if bv != av {
            diffs.push(k.clone());
        }
    }
    for k in after.fields.keys() {
        if !before.fields.contains_key(k) {
            diffs.push(k.clone());
        }
    }
    diffs.sort();
    diffs
}

/// Names, in a finding, a value under test that is not a record: with no
/// fields to name, the finding is about the whole value.
#[cfg(feature = "worker")]
const ROOT_FINDING: &str = "(root)";

/// The fields that differ between two values under test.
#[cfg(feature = "worker")]
pub(crate) fn value_diffs(before: &FieldValue, after: &FieldValue) -> Vec<String> {
    match (before, after) {
        (FieldValue::Struct(b), FieldValue::Struct(a)) => field_map_diffs(b, a),
        _ if before != after => vec![ROOT_FINDING.to_string()],
        _ => vec![],
    }
}

/// Active overwrite test: XOR-flip the input buffer and report which fields
/// changed (indicating they alias the buffer). Restores original values.
#[cfg(feature = "worker")]
pub(crate) fn detect_zero_copy(v: &mut FieldValue, buf: &mut [u8]) -> Vec<String> {
    if buf.is_empty() {
        return vec![];
    }

    // Deep-clone the whole value; fields aliasing `buf` change when it is
    // flipped, and PartialEq compares FieldValue trees deeply, so nested
    // aliasing surfaces as a top-level diff.
    let snap = v.clone();

    xor_flip(buf);

    let aliased = value_diffs(&snap, v);

    // Restore pristine values (aliasing fields become owned copies).
    *v = snap;

    aliased
}

/// The environment through which the runner tells a worker where to connect,
/// and the token to send first.
#[cfg(feature = "worker")]
const ADDR_ENV: &str = "SERIFY_ADDR";
#[cfg(feature = "worker")]
const TOKEN_ENV: &str = "SERIFY_TOKEN";

/// Connect to the runner and send it the token. The protocol has a stream of
/// its own because anything the worker prints to stdout would corrupt it there.
#[cfg(feature = "worker")]
fn connect_to_runner() -> (
    std::io::BufReader<std::net::TcpStream>,
    std::io::BufWriter<std::net::TcpStream>,
) {
    let (Ok(addr), Ok(token)) = (std::env::var(ADDR_ENV), std::env::var(TOKEN_ENV)) else {
        panic!("{ADDR_ENV} and {TOKEN_ENV} are not set: a worker runs under the serify runner, which sets them");
    };
    let stream = std::net::TcpStream::connect(&addr)
        .unwrap_or_else(|e| panic!("connect to the runner at {addr}: {e}"));
    // One small message per round trip: Nagle's algorithm would hold each
    // behind the ACK of the last.
    stream.set_nodelay(true).expect("set TCP_NODELAY");
    let mut out = std::io::BufWriter::new(stream.try_clone().expect("clone the runner connection"));
    writeln!(out, "{token}")
        .and_then(|()| out.flush())
        .expect("send the token to the runner");
    (std::io::BufReader::new(stream), out)
}

/// Run the NDJSON worker protocol with a Suite, over a TCP connection to the
/// runner.
/// Supports multi-type and multi-format via the `type` and `format` fields
/// in the `bind` message.
#[cfg(feature = "worker")]
pub fn run_suite(suite: Suite) {
    let (input, mut out) = connect_to_runner();
    let mut schema = SchemaField::default();

    let mut active: Option<&Format> = None;
    let mut audit_enabled = false;

    for line in input.lines() {
        let line = line.expect("read request from the runner");
        if line.is_empty() {
            continue;
        }

        macro_rules! emit {
            ($v:expr) => {{
                writeln!(out, "{}", $v).unwrap();
                out.flush().unwrap();
            }};
        }

        let msg: Value = match serde_json::from_str(&line) {
            Ok(v) => v,
            Err(e) => {
                // Answered rather than dropped: the runner would otherwise wait
                // out its timeout.
                emit!(json!({"op": "", "status": "ERROR",
                    "error": format!("malformed request: {e}")}));
                continue;
            }
        };
        let op = msg["op"].as_str().unwrap_or("");
        let id = msg["id"].as_str().unwrap_or("").to_string();

        match op {
            "ping" => {
                emit!(json!({"op": "ping", "status": "OK",
                    "protocol_version": PROTOCOL_VERSION, "domains": {}}));
            }

            "bind" => {
                schema = parse_schema_node(&msg["schema"], "");
                let definitions = parse_definitions(&msg["definitions"]);

                let type_name = msg["type"].as_str().unwrap_or("");
                let format_name = msg["format"].as_str().unwrap_or("");

                if type_name.is_empty() {
                    emit!(json!({"op": "bind", "status": "ERROR",
                        "error": "bind requires a \"type\" field"}));
                    continue;
                }
                if format_name.is_empty() {
                    emit!(json!({"op": "bind", "status": "ERROR",
                        "error": "bind requires a \"format\" field"}));
                    continue;
                }
                active = suite
                    .types
                    .get(type_name)
                    .and_then(|t| t.formats.get(format_name));
                if active.is_none() {
                    emit!(json!({"op": "bind", "status": "SKIPPED"}));
                    continue;
                }
                let kinds = unsupported_kinds(&schema, &definitions);
                if !kinds.is_empty() {
                    active = None;
                    emit!(json!({"op": "bind", "status": "UNSUPPORTED", "kinds": kinds}));
                    continue;
                }
                set_definitions(definitions);
                audit_enabled = msg["audit"].as_bool().unwrap_or(false);

                emit!(json!({"op": "bind", "status": "OK"}));
            }

            "serialize" => {
                let Some(fmt) = active else {
                    emit!(json!({"id": id, "op": "serialize", "status": "ERROR",
                        "error": "no format configured (call bind first)"}));
                    continue;
                };
                let result = (|| -> Result<(String, Option<Value>), String> {
                    let ser = fmt
                        .serializer
                        .as_ref()
                        .ok_or_else(|| "format has no serializer".to_string())?;
                    let root = decode_value(&schema, &msg["data"])?;

                    let mut audit_map = serde_json::Map::new();

                    let before_snap = if audit_enabled {
                        Some(root.clone())
                    } else {
                        None
                    };

                    let mut b = ser(&root)?;

                    if audit_enabled {
                        // With no model, `root` already is the live state.
                        let hook = fmt.ser_hook.as_ref();
                        let current = || -> FieldValue {
                            match hook {
                                Some(h) => (h.probe)().unwrap_or_else(|| root.clone()),
                                None => root.clone(),
                            }
                        };
                        let before = match hook {
                            Some(h) => h.before.borrow().clone(),
                            None => before_snap.clone(),
                        };

                        let after = current();

                        if let Some(ref before) = before {
                            let diffs = value_diffs(before, &after);
                            if !diffs.is_empty() {
                                audit_map.insert("mutations".into(), json!(diffs));
                            }
                        }

                        // Output zero-copy: does `b` alias the model's memory?
                        if !b.is_empty() {
                            xor_flip(&mut b);
                            let flipped = current();
                            xor_flip(&mut b); // involutive: restores aliased memory too
                            let ozc = value_diffs(&after, &flipped);
                            if !ozc.is_empty() {
                                audit_map.insert("output_zero_copy_fields".into(), json!(ozc));
                            }
                        }

                        // Stability: serialize again, compare outputs.
                        match ser(&root) {
                            Ok(b2) if b2 == b => {}
                            Ok(_) => {
                                audit_map.insert("stable".into(), json!(false));
                            }
                            Err(e) => {
                                audit_map.insert("stable".into(), json!(false));
                                audit_map.insert("stable_error".into(), json!(e));
                            }
                        }
                    }

                    let hex = hex::encode(&b);

                    let audit = if audit_map.is_empty() {
                        None
                    } else {
                        Some(Value::Object(audit_map))
                    };
                    Ok((hex, audit))
                })();
                let resp = match result {
                    Ok((h, audit)) => {
                        let mut m = json!({"id": id, "op": "serialize", "status": "OK", "hex": h});
                        if let Some(a) = audit {
                            m.as_object_mut().unwrap().insert("audit".into(), a);
                        }
                        m
                    }
                    Err(e) => json!({"id": id, "op": "serialize", "status": "ERROR", "error": e}),
                };
                emit!(resp);
            }

            "deserialize" => {
                let Some(fmt) = active else {
                    emit!(json!({"id": id, "op": "deserialize", "status": "ERROR",
                        "error": "no format configured (call bind first)"}));
                    continue;
                };
                let result = (|| -> Result<(Value, Option<Value>), String> {
                    let des = fmt
                        .deserializer
                        .as_ref()
                        .ok_or_else(|| "format has no deserializer".to_string())?;
                    let h = msg["hex"].as_str().ok_or("missing hex")?;
                    let mut bytes = hex::decode(h).map_err(|e| e.to_string())?;

                    let buf_snapshot = if audit_enabled {
                        Some(bytes.clone())
                    } else {
                        None
                    };

                    let mut root = des(&bytes)?;

                    let mut audit: Option<Value> = None;
                    if audit_enabled {
                        let mut a = serde_json::Map::new();

                        // Input-buffer mutation: did the deserializer modify bytes?
                        if let Some(ref snap) = buf_snapshot {
                            if snap != &bytes {
                                a.insert("input_mutated".into(), json!(true));
                            }
                        }

                        // Runs BEFORE the stability re-call: that re-call
                        // overwrites the retained model with one built from the
                        // pristine snapshot, which never viewed `bytes` and so
                        // cannot react to the flip. Both arms restore the buffer.
                        let zc_fields = match fmt.deser_hook.as_ref() {
                            Some(h) => {
                                let snap = root.clone();
                                xor_flip(&mut bytes);
                                let flipped = (h.probe)().unwrap_or_else(|| snap.clone());
                                xor_flip(&mut bytes);
                                value_diffs(&snap, &flipped)
                            }
                            None => {
                                let zc = detect_zero_copy(&mut root, &mut bytes);
                                xor_flip(&mut bytes); // detect_zero_copy leaves it flipped
                                zc
                            }
                        };
                        if !zc_fields.is_empty() {
                            a.insert("zero_copy_fields".into(), json!(zc_fields));
                        }

                        // Deserialize stability: re-deserialize from the
                        // pristine buffer snapshot.
                        if let Some(ref snap) = buf_snapshot {
                            match des(snap) {
                                Ok(root2) if root2 == root => {}
                                Ok(_) => {
                                    a.insert("deser_stable".into(), json!(false));
                                }
                                Err(e) => {
                                    a.insert("deser_stable".into(), json!(false));
                                    a.insert("deser_stable_error".into(), json!(e));
                                }
                            }
                        }

                        if !a.is_empty() {
                            audit = Some(Value::Object(a));
                        }
                    }

                    let data = encode_value(&schema, &root)?;
                    Ok((data, audit))
                })();
                let resp = match result {
                    Ok((data, audit)) => {
                        let mut m =
                            json!({"id": id, "op": "deserialize", "status": "OK", "data": data});
                        if let Some(a) = audit {
                            m.as_object_mut().unwrap().insert("audit".into(), a);
                        }
                        m
                    }
                    Err(e) => json!({"id": id, "op": "deserialize", "status": "ERROR", "error": e}),
                };
                emit!(resp);
            }

            "exit" => std::process::exit(0),
            _ => emit!(json!({"id": id, "op": op, "status": "ERROR",
                "error": format!("unknown op {op:?}")})),
        }
    }
}

#[cfg(feature = "worker")]
#[cfg(test)]
mod tests {
    use super::*;

    // sf builds a scalar/parameterized SchemaField (no nested fields).
    fn sf(name: &str, typ: &str) -> SchemaField {
        SchemaField {
            name: name.into(),
            typ: typ.into(),
            ..Default::default()
        }
    }
    // identifier-shaped sum: a unit variant plus two single-payload variants.
    fn sum_schema() -> Vec<SchemaField> {
        vec![SchemaField {
            name: "id".into(),
            typ: "sum<balanced, numeric: uint32, name: string>".into(),
            variants: vec![
                SchemaVariant {
                    name: "balanced".into(),
                    payload: None,
                },
                SchemaVariant {
                    name: "numeric".into(),
                    payload: Some(Box::new(sf("numeric", "uint32"))),
                },
                SchemaVariant {
                    name: "name".into(),
                    payload: Some(Box::new(sf("name", "string"))),
                },
            ],
            ..Default::default()
        }]
    }

    #[test]
    fn sum_get_set_variant() {
        let wire = json!({"id": {"numeric": 42}});
        let fm = decode_field_map(&wire, &sum_schema()).unwrap();
        let (tag, val) = fm.get_variant("id").unwrap();
        assert_eq!(tag, "numeric");
        assert_eq!(val, Some(&FieldValue::U32(42)));

        // Build one from scratch and encode it.
        let mut built = FieldMap::new();
        built.set_variant("id", "name", Some(FieldValue::Str("x".into())));
        let out = encode_field_map(&built, &sum_schema()).unwrap();
        assert_eq!(out, json!({"id": {"name": "x"}}));
    }

    #[test]
    fn field_map_scalar_roundtrip() {
        let mut fm = FieldMap::new();
        fm.set_u8("a", 7);
        fm.set_u32("b", 1234);
        fm.set_u64("c", u64::MAX);
        fm.set_i64("d", -5);
        fm.set_f32("e", 1.5);
        fm.set_bool("f", true);
        fm.set_string("g", "hi".into());
        fm.set_bytes("h", vec![0xde, 0xad]);
        assert_eq!(fm.get_u8("a"), Some(7));
        assert_eq!(fm.get_u32("b"), Some(1234));
        assert_eq!(fm.get_u64("c"), Some(u64::MAX));
        assert_eq!(fm.get_i64("d"), Some(-5));
        assert_eq!(fm.get_f32("e"), Some(1.5));
        assert_eq!(fm.get_bool("f"), Some(true));
        assert_eq!(fm.get_string("g"), Some("hi"));
        assert_eq!(fm.get_bytes("h"), Some(&[0xde, 0xad][..]));
        // wrong-type access returns None, not a panic.
        assert_eq!(fm.get_u32("g"), None);
    }
    /// The vectors every library shares: decoding each wire value and encoding
    /// it back must give the value it came from.
    #[test]
    fn vectors_round_trip() {
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../vectors/vectors.json");
        let raw = std::fs::read_to_string(path).expect("read vectors.json");
        let vectors: Vec<Value> = serde_json::from_str(&raw).expect("parse vectors.json");
        for v in vectors {
            let name = v["name"].as_str().expect("vector name");
            let schema = parse_schema_node(&v["schema"], "");
            let root =
                decode_value(&schema, &v["data"]).unwrap_or_else(|e| panic!("{name}: decode: {e}"));
            let back =
                encode_value(&schema, &root).unwrap_or_else(|e| panic!("{name}: encode: {e}"));
            assert_eq!(back, v["data"], "{name} did not round-trip");
        }
    }

    /// The vectors of kinds only some libraries implement; this one implements
    /// them all.
    #[test]
    fn partial_vectors_round_trip() {
        let path = concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../vectors/partial/vectors.json"
        );
        let raw = std::fs::read_to_string(path).expect("read partial vectors.json");
        let vectors: Vec<Value> = serde_json::from_str(&raw).expect("parse partial vectors.json");
        for v in vectors {
            let name = v["name"].as_str().expect("vector name");
            let schema = parse_schema_node(&v["schema"], "");
            let definitions = parse_definitions(&v["definitions"]);
            assert!(
                unsupported_kinds(&schema, &definitions).is_empty(),
                "{name}"
            );
            set_definitions(definitions);
            let root =
                decode_value(&schema, &v["data"]).unwrap_or_else(|e| panic!("{name}: decode: {e}"));
            let back =
                encode_value(&schema, &root).unwrap_or_else(|e| panic!("{name}: encode: {e}"));
            assert_eq!(back, v["data"], "{name} did not round-trip");
        }
    }

    /// A recursive model refers to itself through a Vec, an Option<Box> or a
    /// Box in a sum payload or a field.
    #[test]
    fn derive_recursive_models() {
        #[derive(SerifyModel, Debug, PartialEq)]
        struct Tree {
            value: i32,
            children: Vec<Tree>,
        }
        #[derive(SerifyModel, Debug, PartialEq)]
        struct Pair {
            l: Box<Expr>,
            r: Box<Expr>,
        }
        #[derive(SerifyModel, Debug, PartialEq)]
        enum Expr {
            Num(i64),
            Neg(Box<Expr>),
            Add(Pair),
        }
        #[derive(SerifyModel, Debug, PartialEq)]
        struct Chain {
            v: u8,
            next: Option<Box<Chain>>,
        }
        #[derive(SerifyModel, Debug, PartialEq)]
        struct Recursive {
            tree: Tree,
            expr: Expr,
            chain: Chain,
            forest: HashMap<String, Tree>,
        }
        let path = concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../vectors/partial/vectors.json"
        );
        let vectors: Vec<Value> =
            serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap();
        let v = vectors
            .iter()
            .find(|v| v["name"] == "recursive/deep")
            .unwrap();
        let schema = parse_schema_node(&v["schema"], "");
        set_definitions(parse_definitions(&v["definitions"]));
        let m = Recursive::from_value(&decode_value(&schema, &v["data"]).unwrap()).unwrap();
        assert_eq!(
            m.expr,
            Expr::Add(Pair {
                l: Box::new(Expr::Num(1)),
                r: Box::new(Expr::Neg(Box::new(Expr::Num(-2)))),
            })
        );
        assert_eq!(m.chain.next.as_ref().unwrap().v, 2);
        assert_eq!(m.tree.children[1].children[0].value, 4);
        assert_eq!(encode_value(&schema, &m.to_value()).unwrap(), v["data"]);
    }

    /// A nested option keeps some(none) apart from none.
    #[test]
    fn derive_nested_option() {
        #[derive(SerifyModel, Debug, PartialEq)]
        struct Nested {
            n: Option<Option<u32>>,
        }
        let schema = vec![sf("n", "optional<optional<uint32>>")];
        for (wire, want) in [
            (json!({"n": {"none": null}}), None),
            (json!({"n": {"some": {"none": null}}}), Some(None)),
            (json!({"n": {"some": {"some": 7}}}), Some(Some(7))),
        ] {
            let m = Nested::from_field_map(&decode_field_map(&wire, &schema).unwrap()).unwrap();
            assert_eq!(m.n, want, "{wire}");
            assert_eq!(encode_field_map(&m.to_field_map(), &schema).unwrap(), wire);
        }
    }

    /// An int reaches a model as an `Int` and bits as a `Vec<bool>`.
    #[test]
    fn derive_int_and_bits() {
        #[derive(SerifyModel, Debug, PartialEq)]
        struct Wide {
            balance: Int,
            flags: Vec<bool>,
            ints: Vec<Int>,
            bitlists: Vec<Vec<bool>>,
            maybe: Option<Int>,
            maybe_bits: Option<Vec<bool>>,
        }
        let schema = vec![
            sf("balance", "int"),
            sf("flags", "bits"),
            sf("ints", "list<int>"),
            sf("bitlists", "list<bits>"),
            sf("maybe", "optional<int>"),
            sf("maybe_bits", "optional<bits>"),
        ];
        let wire = json!({
            "balance": "-340282366920938463463374607431768211456",
            "flags": "1011",
            "ints": ["1", "-2"],
            "bitlists": ["", "01"],
            "maybe": {"some": "7"},
            "maybe_bits": {"some": "10"},
        });
        let m = Wide::from_field_map(&decode_field_map(&wire, &schema).unwrap()).unwrap();
        assert_eq!(m.flags, vec![true, false, true, true]);
        assert_eq!(m.maybe, Some(Int::from(7u128)));
        assert_eq!(m.maybe_bits, Some(vec![true, false]));
        assert_eq!(encode_field_map(&m.to_field_map(), &schema).unwrap(), wire);
    }

    /// Each vector's schema is one the library implements, and kinds.json names
    /// what it must report missing.
    #[test]
    fn unsupported_kinds_shared() {
        let read = |file: &str| -> Vec<Value> {
            let path = format!("{}/../../vectors/{file}", env!("CARGO_MANIFEST_DIR"));
            serde_json::from_str(&std::fs::read_to_string(path).expect("read")).expect("parse")
        };
        for v in read("vectors.json") {
            let schema = parse_schema_node(&v["schema"], "");
            assert!(
                unsupported_kinds(&schema, &HashMap::new()).is_empty(),
                "{}",
                v["name"]
            );
        }
        for k in read("kinds.json") {
            let schema = parse_schema_node(&k["schema"], "");
            let want: Vec<String> =
                serde_json::from_value(k["unsupported"].clone()).expect("unsupported");
            assert_eq!(
                unsupported_kinds(&schema, &HashMap::new()),
                want,
                "{}",
                k["name"]
            );
        }
    }

    /// A sum under test is an enum deriving SerifyModel, its value the variant
    /// itself; one whose variants carry nothing is an enum<…>, held by name.
    #[test]
    fn derive_sum_and_enum_under_test() {
        #[derive(SerifyModel, Debug, PartialEq)]
        enum Shape {
            Empty,
            Circle(u32),
        }
        #[derive(SerifyModel, Debug, PartialEq)]
        enum Color {
            Red,
            Green,
        }
        let shape = SchemaField {
            typ: "sum<empty, circle: uint32>".into(),
            variants: vec![
                SchemaVariant {
                    name: "empty".into(),
                    payload: None,
                },
                SchemaVariant {
                    name: "circle".into(),
                    payload: Some(Box::new(sf("circle", "uint32"))),
                },
            ],
            ..Default::default()
        };
        for (wire, want) in [
            (json!({"circle": 9}), Shape::Circle(9)),
            (json!({"empty": null}), Shape::Empty),
        ] {
            let m = Shape::from_value(&decode_value(&shape, &wire).unwrap()).unwrap();
            assert_eq!(m, want);
            assert_eq!(encode_value(&shape, &m.to_value()).unwrap(), wire);
        }

        let color = sf("", "enum<red,green>");
        let wire = json!({"green": null});
        let m = Color::from_value(&decode_value(&color, &wire).unwrap()).unwrap();
        assert_eq!(m, Color::Green);
        assert_eq!(encode_value(&color, &m.to_value()).unwrap(), wire);
        assert!(decode_value(&color, &json!({"blue": null})).is_err());
        assert!(decode_value(&color, &json!("green")).is_err());
    }

    /// An option travels as the sum none | some(T); the bare forms fail.
    #[test]
    fn option_is_tagged() {
        let schema = vec![sf("o", "optional<uint64>")];
        let fm = decode_field_map(&json!({"o": {"some": "5"}}), &schema).unwrap();
        assert_eq!(fm.get_u64("o"), Some(5));
        assert_eq!(
            encode_field_map(&fm, &schema).unwrap(),
            json!({"o": {"some": "5"}})
        );
        let fm = decode_field_map(&json!({"o": {"none": null}}), &schema).unwrap();
        assert_eq!(
            encode_field_map(&fm, &schema).unwrap(),
            json!({"o": {"none": null}})
        );
        for bad in [
            json!({"o": "5"}),
            json!({"o": null}),
            json!({"o": {"maybe": "5"}}),
            json!({"o": {"none": "5"}}),
        ] {
            assert!(decode_field_map(&bad, &schema).is_err(), "{bad}");
        }
    }

    #[test]
    fn unknown_type_errors() {
        let schema = vec![sf("a", "u8")]; // short form no longer exists
        let wire = json!({"a": 1});
        assert!(decode_field_map(&wire, &schema).is_err());
    }

    #[test]
    fn missing_field_errors() {
        let schema = vec![sf("a", "uint32"), sf("b", "string")];
        let err = decode_field_map(&json!({"a": 5}), &schema).unwrap_err();
        assert_eq!(err, r#"field "b" is missing from the data"#);
    }

    #[test]
    fn field_not_in_the_schema_errors() {
        let schema = vec![sf("a", "uint32"), sf("b", "string")];
        let err = decode_field_map(&json!({"a": 5, "b": "x", "c": 1}), &schema).unwrap_err();
        assert_eq!(err, r#"field "c" is not in the schema"#);
    }

    #[test]
    fn unset_field_errors() {
        let schema = vec![sf("a", "uint32"), sf("b", "string")];
        let mut fm = FieldMap::new();
        fm.set_u32("a", 5);
        let err = encode_field_map(&fm, &schema).unwrap_err();
        assert_eq!(err, r#"field "b" is not set"#);
    }

    #[derive(SerifyModel, Debug, PartialEq)]
    struct Rec {
        user_id: u64,
        name: String,
        score: f32,
    }

    #[test]
    fn derive_field_map_roundtrip() {
        let mut fm = FieldMap::new();
        fm.set_u64("user_id", 42);
        fm.set_string("name", "Alice".into());
        fm.set_f32("score", 1.5);

        let r = Rec::from_field_map(&fm).expect("from_field_map");
        assert_eq!(
            r,
            Rec {
                user_id: 42,
                name: "Alice".into(),
                score: 1.5
            }
        );

        let fm2 = r.to_field_map();
        assert_eq!(fm2.get_u64("user_id"), Some(42));
        assert_eq!(fm2.get_string("name"), Some("Alice"));
        assert_eq!(fm2.get_f32("score"), Some(1.5));
    }

    #[derive(SerifyModel, Debug, PartialEq)]
    struct Addr {
        street: String,
        zip: u32,
    }

    #[derive(SerifyModel, Debug, PartialEq)]
    struct Rich {
        tags: Vec<String>,
        profile: Option<String>,
        scores: HashMap<String, u32>,
        addr: Addr,
    }

    // Exercises the derive's container/nested branches (Vec, Option, HashMap,
    // nested SerifyModel) through a full FieldMap round-trip.
    #[test]
    fn derive_containers_roundtrip() {
        let mut fm = FieldMap::new();
        fm.set_list_string("tags", vec!["a".into(), "b".into()]);
        fm.set_optional_string("profile", None);
        let mut scores = HashMap::new();
        scores.insert("math".to_string(), FieldValue::U32(95));
        fm.set_map("scores", scores);
        let mut addr = FieldMap::new();
        addr.set_string("street", "1 Main".into());
        addr.set_u32("zip", 10001);
        fm.set_struct("addr", addr);

        let want = Rich {
            tags: vec!["a".into(), "b".into()],
            profile: None,
            scores: HashMap::from([("math".to_string(), 95u32)]),
            addr: Addr {
                street: "1 Main".into(),
                zip: 10001,
            },
        };
        let r = Rich::from_field_map(&fm).expect("from_field_map");
        assert_eq!(r, want);

        // Round-trip back out and decode again — must be stable.
        let fm2 = r.to_field_map();
        let r2 = Rich::from_field_map(&fm2).expect("from_field_map 2");
        assert_eq!(r2, want);
    }
    // A sum payload is aliasing-capable, so detect_zero_copy must see through
    // the variant.
    #[test]
    fn sum_detect_zero_copy_on_payload() {
        let mut buf = vec![1u8, 2, 3, 4];
        let mut fm = FieldMap::new();
        fm.set_variant("id", "key", Some(FieldValue::Bytes(buf.clone())));

        // Rust cannot alias a Vec<u8> into the buffer without unsafe, so emulate
        // what an aliasing deserializer would look like: flipping the buffer must
        // be observable through the variant.
        let snap = fm.clone();
        for b in buf.iter_mut() {
            *b ^= 0xFF;
        }
        fm.set_variant("id", "key", Some(FieldValue::Bytes(buf.clone())));

        assert_eq!(field_map_diffs(&snap, &fm), vec!["id".to_string()]);
    }

    /// `optional<T>` for a scalar and for a nested model.
    #[test]
    fn optional_scalar_and_nested_round_trip() {
        #[derive(serify_derive::SerifyModel, Debug, PartialEq)]
        struct Inner {
            x: u32,
        }

        #[derive(serify_derive::SerifyModel, Debug, PartialEq)]
        struct Probe {
            humidity_pct: Option<f32>,
            count: Option<u64>,
            nested: Option<Inner>,
        }

        for p in [
            Probe {
                humidity_pct: Some(1.5),
                count: Some(7),
                nested: Some(Inner { x: 3 }),
            },
            Probe {
                humidity_pct: None,
                count: None,
                nested: None,
            },
        ] {
            let fm = p.to_field_map();
            let back = Probe::from_field_map(&fm).expect("from_field_map");
            assert_eq!(p, back);
        }
    }
}
