// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! `#[serify(with)]` bridges between serify's FieldMap and Lighthouse's SSZ
//! containers, whose lengths live in their types: a `FixedVector` holds exactly
//! its length, a `VariableList` at most its limit, and each refuses a value
//! that does not fit.

use std::ops::Deref;

use serify::{FieldMap, FieldValue, SerifyModel};
use ssz_types::typenum::Unsigned;
use ssz_types::{BitList, BitVector, FixedVector, VariableList};

pub type Bytes32 = FixedVector<u8, typenum::U32>;

/// A Vector or a List of T: built from a Vec, which it checks against its
/// length, and read as a slice.
pub trait SszList<T>: Deref<Target = [T]> + Sized {
    fn try_from_vec(v: Vec<T>) -> Result<Self, String>;
}

impl<T, N: Unsigned> SszList<T> for FixedVector<T, N> {
    fn try_from_vec(v: Vec<T>) -> Result<Self, String> {
        FixedVector::new(v).map_err(|e| format!("{e:?}"))
    }
}

impl<T, N: Unsigned> SszList<T> for VariableList<T, N> {
    fn try_from_vec(v: Vec<T>) -> Result<Self, String> {
        VariableList::new(v).map_err(|e| format!("{e:?}"))
    }
}

fn missing(key: &str) -> String {
    format!("missing {key}")
}

/// `bytes[N]` and `bytes[..N]`.
pub mod bytes {
    use super::*;

    pub fn from<L: SszList<u8>>(fm: &FieldMap, key: &str) -> Result<L, String> {
        let b = fm.get_bytes(key).ok_or_else(|| missing(key))?;
        L::try_from_vec(b.to_vec()).map_err(|e| format!("{key}: {e}"))
    }

    pub fn to<L: SszList<u8>>(fm: &mut FieldMap, key: &str, v: &L) {
        fm.set_bytes(key, v.to_vec());
    }
}

/// A Vector or List of uint64.
pub mod u64s {
    use super::*;

    pub fn from<L: SszList<u64>>(fm: &FieldMap, key: &str) -> Result<L, String> {
        let v = fm.get_list_u64(key).ok_or_else(|| missing(key))?;
        L::try_from_vec(v.clone()).map_err(|e| format!("{key}: {e}"))
    }

    pub fn to<L: SszList<u64>>(fm: &mut FieldMap, key: &str, v: &L) {
        fm.set_list_u64(key, v.to_vec());
    }
}

/// A Vector or List of 32-byte roots.
pub mod roots {
    use super::*;

    pub fn from<L: SszList<Bytes32>>(fm: &FieldMap, key: &str) -> Result<L, String> {
        let items = fm.get_list_bytes(key).ok_or_else(|| missing(key))?;
        let roots = items
            .iter()
            .enumerate()
            .map(|(i, b)| Bytes32::new(b.clone()).map_err(|e| format!("{key}[{i}]: {e:?}")))
            .collect::<Result<Vec<_>, _>>()?;
        L::try_from_vec(roots).map_err(|e| format!("{key}: {e}"))
    }

    pub fn to<L: SszList<Bytes32>>(fm: &mut FieldMap, key: &str, v: &L) {
        fm.set_list_bytes(key, v.iter().map(|r| r.to_vec()).collect());
    }
}

/// A Vector or List of containers.
pub mod containers {
    use super::*;

    pub fn from<T: SerifyModel, L: SszList<T>>(fm: &FieldMap, key: &str) -> Result<L, String> {
        let items = fm.get_list_struct(key).ok_or_else(|| missing(key))?;
        let values = items
            .iter()
            .enumerate()
            .map(|(i, item)| {
                T::from_value(&FieldValue::Struct(Box::new(item.clone())))
                    .map_err(|e| format!("{key}[{i}]: {e}"))
            })
            .collect::<Result<Vec<_>, _>>()?;
        L::try_from_vec(values).map_err(|e| format!("{key}: {e}"))
    }

    pub fn to<T: SerifyModel, L: SszList<T>>(fm: &mut FieldMap, key: &str, v: &L) {
        let items = v
            .iter()
            .map(|item| match item.to_value() {
                FieldValue::Struct(fm) => *fm,
                other => unreachable!("a container's value is a struct, got {other:?}"),
            })
            .collect();
        fm.set_list_struct(key, items);
    }
}

/// A Bitlist: `bits[..N]`.
pub mod bitlist {
    use super::*;

    pub fn from<N: Unsigned + Clone>(fm: &FieldMap, key: &str) -> Result<BitList<N>, String> {
        let bits = fm.get_list_bool(key).ok_or_else(|| missing(key))?;
        let mut out = BitList::with_capacity(bits.len()).map_err(|e| format!("{key}: {e:?}"))?;
        for (i, &bit) in bits.iter().enumerate() {
            out.set(i, bit).map_err(|e| format!("{key}[{i}]: {e:?}"))?;
        }
        Ok(out)
    }

    pub fn to<N: Unsigned + Clone>(fm: &mut FieldMap, key: &str, v: &BitList<N>) {
        fm.set_list_bool(key, v.iter().collect());
    }
}

/// A Bitvector: `bits[N]`.
pub mod bitvector {
    use super::*;

    pub fn from<N: Unsigned + Clone>(fm: &FieldMap, key: &str) -> Result<BitVector<N>, String> {
        let bits = fm.get_list_bool(key).ok_or_else(|| missing(key))?;
        if bits.len() != N::to_usize() {
            return Err(format!(
                "{key}: a Bitvector[{}] holds that many bits, got {}",
                N::to_usize(),
                bits.len()
            ));
        }
        let mut out = BitVector::new();
        for (i, &bit) in bits.iter().enumerate() {
            out.set(i, bit).map_err(|e| format!("{key}[{i}]: {e:?}"))?;
        }
        Ok(out)
    }

    pub fn to<N: Unsigned + Clone>(fm: &mut FieldMap, key: &str, v: &BitVector<N>) {
        fm.set_list_bool(key, v.iter().collect());
    }
}
