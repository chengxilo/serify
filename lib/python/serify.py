# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

"""
workerlib.py - Python workerlib for the cross-language serialization test framework.

Usage in worker:
    import sys, os
    sys.path.insert(0, os.path.join(os.path.dirname(__file__), '../../lib/python'))
    from serify import FieldMap, run
"""

from __future__ import annotations

import dataclasses
import json
import os
import re
import socket
import struct
import sys
import time
import typing
from typing import Any, Callable, Sequence, Union, cast

# A value of the type under test: a FieldMap for a record, a Variant for a sum,
# the arm's name for an enum.
SerializeFn = Callable[[Any], bytes]
DeserializeFn = Callable[[bytes], Any]
_Schema = list[dict[str, Any]]


class FieldMap:
    def __init__(self) -> None:
        self._fields: dict[str, Any] = {}

    def _field(self, key: str) -> Any:
        if key not in self._fields:
            raise KeyError(f"field {key!r} not found")
        return self._fields[key]

    def get_u8(self, key: str) -> int:           return cast(int,             self._field(key))
    def get_u16(self, key: str) -> int:          return cast(int,             self._field(key))
    def get_u32(self, key: str) -> int:          return cast(int,             self._field(key))
    def get_u64(self, key: str) -> int:          return cast(int,             self._field(key))
    def get_i8(self, key: str) -> int:           return cast(int,             self._field(key))
    def get_i16(self, key: str) -> int:          return cast(int,             self._field(key))
    def get_i32(self, key: str) -> int:          return cast(int,             self._field(key))
    def get_i64(self, key: str) -> int:          return cast(int,             self._field(key))
    def get_f32(self, key: str) -> float:        return cast(float,           self._field(key))
    def get_f64(self, key: str) -> float:        return cast(float,           self._field(key))
    def get_bool(self, key: str) -> bool:        return cast(bool,            self._field(key))
    def get_string(self, key: str) -> str:       return cast(str,             self._field(key))
    def get_bytes(self, key: str) -> bytes:      return cast(bytes,           self._field(key))
    def get_list_string(self, key: str) -> list[str]:    return cast(list[str],   self._field(key))
    def get_list_u32(self, key: str) -> list[int]:       return cast(list[int],   self._field(key))
    def get_list_u64(self, key: str) -> list[int]:       return cast(list[int],   self._field(key))
    def get_list_f32(self, key: str) -> list[float]:     return cast(list[float], self._field(key))
    def get_list_struct(self, key: str) -> list[FieldMap]:   return cast(list[FieldMap], self._field(key))
    def get_optional_string(self, key: str) -> str | None:   return cast(str | None,     self._field(key))
    def get_struct(self, key: str) -> FieldMap:               return cast(FieldMap,        self._field(key))
    def get_optional_struct(self, key: str) -> FieldMap | None: return cast(FieldMap | None, self._field(key))
    def get_map(self, key: str) -> dict[str, Any]:              return cast(dict[str, Any], self._field(key))

    def set_u8(self, key: str, v: int) -> None:           self._fields[key] = v
    def set_u16(self, key: str, v: int) -> None:          self._fields[key] = v
    def set_u32(self, key: str, v: int) -> None:          self._fields[key] = v
    def set_u64(self, key: str, v: int) -> None:          self._fields[key] = v
    def set_i8(self, key: str, v: int) -> None:           self._fields[key] = v
    def set_i16(self, key: str, v: int) -> None:          self._fields[key] = v
    def set_i32(self, key: str, v: int) -> None:          self._fields[key] = v
    def set_i64(self, key: str, v: int) -> None:          self._fields[key] = v
    def set_f32(self, key: str, v: float) -> None:        self._fields[key] = v
    def set_f64(self, key: str, v: float) -> None:        self._fields[key] = v
    def set_bool(self, key: str, v: bool) -> None:        self._fields[key] = v
    def set_string(self, key: str, v: str) -> None:       self._fields[key] = v
    def set_bytes(self, key: str, v: bytes) -> None:      self._fields[key] = v
    def set_list_string(self, key: str, v: list[str]) -> None:  self._fields[key] = v
    def set_optional_string(self, key: str, v: str | None) -> None: self._fields[key] = v
    def set_struct(self, key: str, v: FieldMap) -> None:        self._fields[key] = v
    def set_list_struct(self, key: str, v: list[FieldMap]) -> None:  self._fields[key] = v
    def set_optional_struct(self, key: str, v: FieldMap | None) -> None: self._fields[key] = v
    def set_list_u32(self, key: str, v: list[int]) -> None:    self._fields[key] = v
    def set_list_u64(self, key: str, v: list[int]) -> None:    self._fields[key] = v
    def set_list_f32(self, key: str, v: list[float]) -> None:  self._fields[key] = v
    def set_map(self, key: str, v: dict[str, Any]) -> None:   self._fields[key] = v

    def set_variant(self, key: str, tag: str, value: Any = None) -> None:
        """Store a sum value: the active variant's tag and payload (None for a unit variant)."""
        self._fields[key] = Variant(tag, value)

    def get_variant(self, key: str) -> "Variant":
        """Return the sum value stored at key."""
        v = self._field(key)
        if not isinstance(v, Variant):
            raise ValueError(f"field {key!r} is not a variant (got {type(v).__name__})")
        return v


@dataclasses.dataclass(frozen=True)
class Variant:
    """One arm of a sum: a tag and its decoded payload (None for a unit variant)."""
    tag: str
    value: Any = None


@dataclasses.dataclass(frozen=True)
class Some:
    """The present value of an option whose element is itself an option, so
    that some(none) stays apart from none: an option<option<T>> holds None,
    Some(None) or Some(x). Every other option holds its value bare."""
    value: Any


_SCALARS: tuple[str, ...] = (
    "uint8", "uint16", "uint32", "uint64", "uint128",
    "int8", "int16", "int32", "int64", "int128",
    "float32", "float64", "bool", "string", "bytes", "int", "bits", "float16", "bfloat16",
)

# Element types a list may carry: every scalar, plus a nested struct.
_LIST_ELEMS: frozenset[str] = frozenset((*_SCALARS, "struct"))

# The protocol revision this library speaks. The runner requires an exact
# match and refuses to start a worker reporting anything else.
PROTOCOL_VERSION = 3


def _find_schema_variant(sf: dict[str, Any], tag: str) -> dict[str, Any]:
    for sv in sf.get("variants") or []:
        if sv["name"] == tag:
            return cast(dict[str, Any], sv)
    raise ValueError(f"unknown variant {tag!r}")



def _hex_bytes(v: Any, n: int) -> bytes:
    b = bytes.fromhex(v)
    if len(b) != n:
        raise ValueError(f"expected {n} bytes of hex, got {v!r}")
    return b


def _bfloat16_bits(x: float) -> int:
    """x rounded to a bfloat16, ties to even: a bfloat16 is a float32's top 16
    bits. A NaN keeps the top of its payload and is made quiet."""
    (bits,) = struct.unpack("<I", struct.pack("<f", x))
    if bits & 0x7FFFFFFF > 0x7F800000:
        return int((bits >> 16) | 0x0040)
    return int((bits + 0x7FFF + ((bits >> 16) & 1)) >> 16) & 0xFFFF


def _single_tag(v: Any) -> tuple[str, Any]:
    """Read the one-key object a sum, an option or an enum travels as."""
    if not isinstance(v, dict) or len(v) != 1:
        raise ValueError(f"expected a one-key object, got {v!r}")
    tag, payload = next(iter(v.items()))
    return cast(str, tag), payload


def decode_value(root: dict[str, Any], data: Any) -> Any:
    """Decode the "data" of a request, a value of the type under test."""
    if root["type"] == "struct":
        return decode_field_map(data, root.get("fields", []))
    tmp = FieldMap()
    _decode_field(tmp, "", root["type"], root, data)
    return tmp._fields[""]


def encode_value(root: dict[str, Any], v: Any) -> Any:
    """The inverse of decode_value."""
    if root["type"] == "struct":
        if not isinstance(v, FieldMap):
            raise ValueError(f"expected a FieldMap for a record, got {type(v).__name__}")
        return encode_field_map(v, root.get("fields", []))
    return _encode_field(root["type"], root, v)


def decode_field_map(data: dict[str, Any], schema: _Schema) -> FieldMap:
    """Convert a JSON data dict to a FieldMap using the schema for type guidance."""
    names = {sf["name"] for sf in schema}
    for k in data:
        if k not in names:
            raise ValueError(f"field {k!r} is not in the schema")
    fm = FieldMap()
    for sf in schema:
        name: str = sf["name"]
        typ: str = sf["type"]
        if name not in data:
            raise ValueError(f"field {name!r} is missing from the data")
        _decode_field(fm, name, typ, sf, data[name])
    return fm


# What each ref<Name> in the bound schema stands for, from the bind message's
# definitions. The worker loop binds one schema at a time, so only the bound
# schema's definitions are ever in use.
_definitions: dict[str, dict[str, Any]] = {}


def _set_definitions(defs: dict[str, dict[str, Any]]) -> None:
    global _definitions
    _definitions = defs


def _resolve_ref(typ: str, sf: dict[str, Any]) -> tuple[str, dict[str, Any]]:
    """A ref<Name> type stands for the definition Name; any other for itself."""
    if not typ.startswith("ref<"):
        return typ, sf
    name = typ[4:-1]
    if name not in _definitions:
        raise ValueError(f"{typ} refers to a definition the bind message does not hold")
    node = _definitions[name]
    return node["type"], node


def _decode_field(fm: FieldMap, name: str, typ: str, sf: dict[str, Any], v: Any) -> None:
    typ, sf = _resolve_ref(typ, sf)
    if typ == "uint8":
        fm.set_u8(name, int(v))
    elif typ == "uint16":
        fm.set_u16(name, int(v))
    elif typ == "uint32":
        fm.set_u32(name, int(v))
    elif typ in ("uint64", "uint128"):
        fm.set_u64(name, int(v))
    elif typ == "int8":
        fm.set_i8(name, int(v))
    elif typ == "int16":
        fm.set_i16(name, int(v))
    elif typ == "int32":
        fm.set_i32(name, int(v))
    elif typ in ("int64", "int128"):
        fm.set_i64(name, int(v))
    elif typ == "float32":
        fm.set_f32(name, struct.unpack_from('<f', bytes.fromhex(v))[0])
    elif typ == "float64":
        fm.set_f64(name, struct.unpack_from('<d', bytes.fromhex(v))[0])
    elif typ == "float16":
        fm._fields[name] = struct.unpack('<e', _hex_bytes(v, 2))[0]
    elif typ == "bfloat16":
        fm._fields[name] = struct.unpack('<f', b"\x00\x00" + _hex_bytes(v, 2))[0]
    elif typ == "bool":
        fm.set_bool(name, bool(v))
    elif typ == "string":
        fm.set_string(name, str(v))
    elif typ == "bytes":
        fm.set_bytes(name, bytes.fromhex(v))
    # int: a decimal string of any size, held as a Python int.
    elif typ == "int":
        if not isinstance(v, str) or not re.fullmatch(r"-?[0-9]+", v):
            raise ValueError(f"int must be a decimal string, got {v!r}")
        fm._fields[name] = int(v)
    # bits: a string of 0 and 1, held as the list[bool] a list<bool> is.
    elif typ == "bits":
        if not isinstance(v, str) or not re.fullmatch(r"[01]*", v):
            raise ValueError(f"bits must be a string of 0 and 1, got {v!r}")
        fm._fields[name] = [c == "1" for c in v]
    elif typ == "struct":
        fm.set_struct(name, decode_field_map(v, sf.get("fields", [])))
    elif typ.startswith("list<"):
        fm._fields[name] = _decode_list(typ[5:-1], sf.get("fields", []), v)
    # Held as the list it travels as; the order is the runner's to ignore.
    elif typ.startswith(("set<", "bag<")):
        fm._fields[name] = _decode_list(typ[4:-1], sf.get("fields", []), v)
    elif sf.get("key"):
        fm._fields[name] = _decode_entries(sf, v)
    elif typ.startswith("optional<"):
        elem_type = typ[9:-1]
        tag, v = _single_tag(v)
        if tag not in ("none", "some"):
            raise ValueError(f"an option is none or some, not {tag!r}")
        if tag == "none":
            if v is not None:
                raise ValueError(f"option none carries {v!r}, not null")
            fm._fields[name] = None
        elif elem_type.startswith("optional<"):
            tmp = FieldMap()
            _decode_field(tmp, name, elem_type, sf, v)
            fm._fields[name] = Some(tmp._fields[name])
        elif elem_type == "struct":
            fm.set_optional_struct(name, decode_field_map(v, sf.get("fields", [])))
        else:
            tmp = FieldMap()
            _decode_field(tmp, name, elem_type, {"name": name, "type": elem_type}, v)
            fm._fields[name] = tmp._fields[name]
    elif typ.startswith("array<"):
        # An array<T,N> is a list whose length the schema fixes, so it shares
        # _decode_list outright and adds only the length check.
        elem_type, n = _split_array_type(typ)
        out = _decode_list(elem_type, sf.get("fields", []), v)
        if len(out) != n:
            raise ValueError(f"array {name}: expected {n} elements, got {len(out)}")
        fm._fields[name] = out
    # enum<a,b,c>: {arm: null} on the wire, like a sum's unit arm, held as the
    # arm's name; the arms live in the type, so a worker can map the name onto
    # an ordinal for its byte layout.
    elif typ.startswith("enum<"):
        arm, payload = _single_tag(v)
        if payload is not None:
            raise ValueError(f"enum arm {arm!r} carries {payload!r}, not null")
        if arm not in [a.strip() for a in typ[5:-1].split(",")]:
            raise ValueError(f"{arm!r} is not an arm of {typ}")
        fm.set_string(name, arm)
    # sum<a, b: T>: {tag: payload} on the wire (payload null for a unit
    # variant); the payload is decoded per the variant's own schema.
    elif typ.startswith("sum<"):
        tag, payload = _single_tag(v)
        sv = _find_schema_variant(sf, tag)
        psf = sv.get("payload")
        if psf is None:
            if payload is not None:
                raise ValueError(f"variant {tag!r} carries nothing, got {payload!r}")
            fm.set_variant(name, tag, None)
        else:
            tmp = FieldMap()
            _decode_field(tmp, psf["name"], psf["type"], psf, payload)
            fm.set_variant(name, tag, tmp._fields[psf["name"]])
    elif typ.startswith("map<"):
        _, val_type = _split_map_types(typ)
        fm._fields[name] = _decode_map(val_type, sf.get("fields", []), v)
    else:
        # Silently skipping an unrecognised type would leave the field absent
        # from the FieldMap and surface far downstream as a missing value.
        raise ValueError(f"unknown type {typ!r}")


def _split_array_type(typ: str) -> tuple[str, int]:
    """Return (elem_type, N) from 'array<uint8,4>'."""
    inner = typ[6:-1]
    elem, _, count = inner.rpartition(",")
    return elem.strip(), int(count.strip())


def _entry_schemas(sf: dict[str, Any]) -> tuple[dict[str, Any], dict[str, Any]]:
    """The schemas of an entry's key and value, named "k" and "v"."""
    _, val_type = _split_map_types(sf["type"])
    return {**sf["key"], "name": "k"}, {"name": "v", "type": val_type, "fields": sf.get("fields", [])}


def _decode_entries(sf: dict[str, Any], v: Any) -> "list[tuple[Any, Any]]":
    """An omap, or a map whose key no JSON object can carry, travels as
    [key, value] entries and is held as a list of (key, value) pairs, in order."""
    key_sf, val_sf = _entry_schemas(sf)
    out = []
    for i, pair in enumerate(v):
        if not isinstance(pair, list) or len(pair) != 2:
            raise ValueError(f"[{i}]: an entry is a [key, value] pair, got {pair!r}")
        tmp = FieldMap()
        _decode_field(tmp, "k", key_sf["type"], key_sf, pair[0])
        _decode_field(tmp, "v", val_sf["type"], val_sf, pair[1])
        out.append((tmp._fields["k"], tmp._fields["v"]))
    return out


def _encode_entries(sf: dict[str, Any], v: Any) -> "list[list[Any]]":
    key_sf, val_sf = _entry_schemas(sf)
    return [[_encode_field(key_sf["type"], key_sf, k), _encode_field(val_sf["type"], val_sf, x)] for k, x in v]


def _split_map_types(typ: str) -> tuple[str, str]:
    """Return (key_type, val_type) from 'map<string,uint32>' or 'omap<…>'."""
    inner = typ[typ.index("<") + 1:-1]
    depth = 0
    for i, ch in enumerate(inner):
        if ch in ("<", "["): depth += 1
        elif ch in (">", "]"): depth -= 1
        elif ch == "," and depth == 0:
            return inner[:i].strip(), inner[i+1:].strip()
    return "", inner.strip()


_KINDS = frozenset({
    "uint8", "uint16", "uint32", "uint64", "uint128", "int8", "int16", "int32", "int64", "int128",
    "float32", "float64", "bool", "string", "bytes", "struct", "optional", "list", "array", "map",
    "enum", "sum", "int", "bits", "float16", "bfloat16", "set", "bag", "omap", "ref",
})
"""Every kind this library implements: the names a schema type string starts with."""


def _split_top_level(s: str) -> list[str]:
    """Split on every comma not nested inside <> or []."""
    parts, depth, start = [], 0, 0
    for i, ch in enumerate(s):
        if ch in ("<", "["): depth += 1
        elif ch in (">", "]"): depth -= 1
        elif ch == "," and depth == 0:
            parts.append(s[start:i])
            start = i + 1
    parts.append(s[start:])
    return parts


def _unsupported_kinds(schema: dict[str, Any]) -> list[str]:
    """Every kind in the schema this library does not implement, sorted.

    An unknown kind's parameters are not looked into, since nothing here knows
    their shape.
    """
    missing: set[str] = set()

    def typ(t: str) -> None:
        base, bracket, inner = t.partition("<")
        if base not in _KINDS:
            missing.add(base)
            return
        if not bracket or base in ("enum", "sum", "ref"):
            return
        params = _split_top_level(inner.removesuffix(">"))
        for p in params[:1] if base == "array" else params:
            typ(p.strip())

    def field(sf: dict[str, Any]) -> None:
        typ(sf["type"])
        for f in sf.get("fields") or []:
            field(f)
        for v in sf.get("variants") or []:
            if v.get("payload"):
                field(v["payload"])
        if sf.get("key"):
            field(sf["key"])

    field(schema)
    return sorted(missing)


def _decode_map(val_type: str, nested_schema: _Schema, obj: dict[str, Any]) -> dict[str, Any]:
    """Decode a JSON object into a dict of FieldMap-compatible values.

    Every value goes through _decode_field, so a map supports exactly the value
    types a bare field does. This used to be its own chain of type tests that
    silently fell through to the raw JSON for anything it did not name.
    """
    if val_type not in _LIST_ELEMS:
        raise ValueError(f"unsupported map value type {val_type!r}")
    if val_type == "struct":
        return {k: decode_field_map(item, nested_schema) for k, item in obj.items()}

    sf = {"name": "v", "type": val_type, "fields": nested_schema}
    result: dict[str, Any] = {}
    for k, item in obj.items():
        tmp = FieldMap()
        try:
            _decode_field(tmp, "v", val_type, sf, item)
        except Exception as exc:
            raise ValueError(f"[{k!r}]: {exc}") from exc
        result[k] = tmp._fields["v"]
    return result


def _decode_list(elem_type: str, nested_schema: _Schema, arr: list[Any]) -> Any:
    """Decode every element through _decode_field, so a list supports exactly the
    element types a bare field does.

    This used to be its own chain of type tests, which silently fell through to
    `list(arr)` for anything it did not name — so a `list<float64>` handed the
    worker the raw hex strings instead of floats, with no error anywhere.
    """
    elem_type, elem_sf = _resolve_ref(elem_type, {"fields": nested_schema})
    nested_schema = elem_sf.get("fields", [])
    if elem_type not in _LIST_ELEMS:
        raise ValueError(f"unsupported list element type {elem_type!r}")
    if elem_type == "struct":
        return [decode_field_map(item, nested_schema) for item in arr]

    sf = {"name": "e", "type": elem_type, "fields": nested_schema}
    out = []
    for i, item in enumerate(arr):
        tmp = FieldMap()
        try:
            _decode_field(tmp, "e", elem_type, sf, item)
        except Exception as exc:
            raise ValueError(f"[{i}]: {exc}") from exc
        out.append(tmp._fields["e"])
    return out


def encode_field_map(fm: FieldMap, schema: _Schema) -> dict[str, Any]:
    """Convert a FieldMap back to a JSON-serializable dict using the schema."""
    out: dict[str, Any] = {}
    for sf in schema:
        name: str = sf["name"]
        if name not in fm._fields:
            raise ValueError(f"field {name!r} is not set")
        out[name] = _encode_field(sf["type"], sf, fm._fields[name])
    return out


def _encode_field(typ: str, sf: dict[str, Any], v: Any) -> Any:
    typ, sf = _resolve_ref(typ, sf)
    if typ in ("uint8", "uint16", "uint32", "int8", "int16", "int32", "bool", "string"):
        return v
    if typ in ("uint64", "uint128", "int64", "int128", "int"):
        return str(v)
    if typ == "bits":
        return "".join("1" if b else "0" for b in v)
    if typ == "float32":
        return struct.pack('<f', v).hex()
    if typ == "float64":
        return struct.pack('<d', v).hex()
    if typ == "float16":
        return struct.pack('<e', v).hex()
    if typ == "bfloat16":
        return _bfloat16_bits(v).to_bytes(2, "little").hex()
    if typ == "bytes":
        return cast(bytes, v).hex()
    if typ == "struct":
        return encode_field_map(v, sf.get("fields", []))
    if typ.startswith("list<"):
        return _encode_list(typ[5:-1], sf.get("fields", []), v)
    if typ.startswith(("set<", "bag<")):
        return _encode_list(typ[4:-1], sf.get("fields", []), v)
    if sf.get("key"):
        return _encode_entries(sf, v)
    if typ.startswith("optional<"):
        elem_type = typ[9:-1]
        if v is None:
            return {"none": None}
        if elem_type.startswith("optional<"):
            if not isinstance(v, Some):
                raise ValueError(f"expected a Some for a nested option, got {type(v).__name__}")
            return {"some": _encode_field(elem_type, sf, v.value)}
        if elem_type == "struct":
            return {"some": encode_field_map(v, sf.get("fields", []))}
        return {"some": _encode_field(elem_type, {"name": "", "type": elem_type}, v)}
    if typ.startswith("array<"):
        elem_type, _ = _split_array_type(typ)
        return _encode_list(elem_type, sf.get("fields", []), v)
    if typ.startswith("enum<"):
        return {v: None}
    if typ.startswith("sum<"):
        if not isinstance(v, Variant):
            raise ValueError(f"expected a Variant for sum, got {type(v).__name__}")
        sv = _find_schema_variant(sf, v.tag)
        psf = sv.get("payload")
        if psf is None:
            return {v.tag: None}
        return {v.tag: _encode_field(psf["type"], psf, v.value)}
    if typ.startswith("map<"):
        _, val_type = _split_map_types(typ)
        return _encode_map(val_type, sf.get("fields", []), v)
    # Mirror of _decode_field: passing an unrecognised type through untouched
    # puts the wrong shape on the wire with nothing reported anywhere.
    raise ValueError(f"unknown type {typ!r}")


def _encode_map(val_type: str, nested_schema: _Schema, m: dict[str, Any]) -> dict[str, Any]:
    """Inverse of _decode_map: every value goes back out through _encode_field,
    so the two directions cannot cover different value types.

    Keys stay sorted: the wire form has to be deterministic, and two workers that
    disagree on key order produce different bytes for identical data.
    """
    if val_type not in _LIST_ELEMS:
        raise ValueError(f"unsupported map value type {val_type!r}")
    if val_type == "struct":
        return {k: encode_field_map(m[k], nested_schema) for k in sorted(m.keys())}

    sf = {"name": "v", "type": val_type, "fields": nested_schema}
    return {k: _encode_field(val_type, sf, m[k]) for k in sorted(m.keys())}


def _encode_list(elem_type: str, nested_schema: _Schema, arr: Any) -> Any:
    """Inverse of _decode_list: every element goes back out through
    _encode_field, so the two directions cannot cover different element types."""
    elem_type, elem_sf = _resolve_ref(elem_type, {"fields": nested_schema})
    nested_schema = elem_sf.get("fields", [])
    if elem_type not in _LIST_ELEMS:
        raise ValueError(f"unsupported list element type {elem_type!r}")
    if elem_type == "struct":
        return [encode_field_map(item, nested_schema) for item in arr]

    sf = {"name": "e", "type": elem_type, "fields": nested_schema}
    return [_encode_field(elem_type, sf, x) for x in arr]


def serify_model(cls: type | None = None, *, rename: dict[str, str] | None = None) -> Any:
    """
    Class decorator that augments a @dataclass with to_field_map() and
    from_field_map() methods.  Field names are used as schema keys unless
    overridden with `rename` or per-field `metadata={"serify": "key"}`.

    Usage:
        from dataclasses import dataclass, field

        @serify_model
        @dataclass
        class User:
            user_id: int
            name: str
            email: str = field(default="", metadata={"serify": "email_addr"})
    """

    def _wrap(cls: type) -> type:
        return _apply_serify_model(cls, rename or {})

    if cls is None:
        return _wrap
    return _wrap(cls)


def _apply_serify_model(cls: type, rename_map: dict[str, str]) -> type:
    """Augment *cls* with to_field_map / from_field_map."""
    import dataclasses as _dc

    _fields = list(_dc.fields(cls))
    if not _fields:
        raise TypeError(f"{cls.__name__}: serify_model requires a dataclass with fields")

    hints = _get_type_hints(cls)

    triples: list[tuple[str, str, type]] = []
    for fld in _fields:
        py_name = fld.name
        key = rename_map.get(py_name)
        if key is None:
            key = fld.metadata.get("serify", py_name)
        hint = hints.get(py_name, str)
        triples.append((py_name, key, hint))

    def _to_field_map(self: Any) -> FieldMap:
        fm = FieldMap()
        for py_name, key, hint in triples:
            _set_fm(fm, key, getattr(self, py_name), hint)
        return fm

    def _from_field_map(fm: FieldMap) -> Any:
        kwargs: dict[str, Any] = {}
        for py_name, key, hint in triples:
            kwargs[py_name] = _get_fm(fm, key, hint)
        return cls(**kwargs)

    # Attaching methods to an arbitrary class is dynamic by nature; the cast
    # keeps that honest rather than pretending `type` declares these.
    cls_any = cast(Any, cls)
    cls_any.to_field_map = _to_field_map
    cls_any.from_field_map = staticmethod(_from_field_map)
    return cls


# Helpers to get type hints, handling forward refs
def _get_type_hints(cls: type) -> dict[str, Any]:
    """Return resolved type hints dict for *cls*."""
    # Built-in types that may appear as bare names
    g = {
        "FieldMap": FieldMap,
    }
    # localns: keep the class's own module globals for user-defined forward
    # refs while making FieldMap resolvable without an import.
    return typing.get_type_hints(cls, localns=g)


# Map python type → (FieldMap setter, FieldMap getter, optional inner type)
def _type_info(hint: Any) -> tuple[str, Any]:
    """Return (kind, extra) where kind is one of:
       u8/u16/u32/u64/i8/i16/i32/i64/f32/f64/bool/string/bytes
       list_scalar/optional_string
       struct/list_struct/optional_struct/map

    `extra` is deliberately Any: it is a class for struct/list_struct/sum, an
    inner type hint for optionals, and None otherwise — a union a caller reads
    reflectively (`.from_field_map`, etc.), not something a static type helps.
    """
    origin = getattr(hint, "__origin__", None)
    args: tuple[Any, ...] = getattr(hint, "__args__", ())

    # Scalars
    if hint is int or hint == "int":
        return ("int64", None)
    if hint is float:
        return ("float64", None)
    if hint is bool:
        return ("bool", None)
    if hint is str:
        return ("string", None)
    if hint is bytes:
        return ("bytes", None)
    if hint is bytearray:
        return ("bytearray", None)

    # Map of known types
    _kind_map = {
        "int": "int64", "float": "float64", "bool": "bool", "str": "string", "bytes": "bytes",
        "bytearray": "bytearray",
    }
    if isinstance(hint, str) and hint.lower() in _kind_map:
        return (_kind_map[hint.lower()], None)

    # sum: a union of dataclasses. Checked before the optional branch, which
    # claims every union mentioning None.
    arms = _sum_arms(hint)
    if arms is not None:
        return ("sum", arms)

    # Optional (Union[X, None] / X | None)
    if _is_union_with_none(hint):
        inner = _unwrap_optional(args)
        kind, _ = _type_info(inner)
        if kind == "struct":
            return ("optional_struct", inner)
        elif kind == "string":
            return ("optional_string", None)
        else:
            return ("optional_string", inner)

    # list[X]
    if origin is list:
        if not args:
            raise TypeError("list needs an element type, as list[int]")
        inner = args[0]
        if isinstance(inner, type) and hasattr(inner, "from_field_map"):
            return ("list_struct", inner)
        if inner in (str, int, float, bool, bytes):
            # One kind for every scalar element type: a Python hint cannot say
            # which width `list[int]` means — the schema does — and the FieldMap
            # stores the list as-is either way.
            return ("list_scalar", None)
        raise ValueError(f"unsupported list element type {inner!r}")

    # dict[str, X] → map
    if origin is dict:
        if len(args) != 2:
            raise TypeError("dict needs a key and a value type, as dict[str, int]")
        return ("map", args[1])

    # Struct: any class with from_field_map
    if isinstance(hint, type) and hasattr(hint, "from_field_map"):
        return ("struct", hint)

    raise TypeError(f"unsupported field type {hint!r}")


def _is_union_with_none(hint: Any) -> bool:
    """Check if hint is Union[..., None]."""
    args = getattr(hint, "__args__", ())
    return type(None) in args  # noqa: E721


def _unwrap_optional(args: tuple[Any, ...]) -> Any:
    """Return first non-None type from union args."""
    for a in args:
        if a is not type(None):  # noqa: E721
            return a
    return None


# sum: a union of dataclasses is Python's sum type
#
# `Channel = Silent | Sms | Push | Invoice` says everything the binding needs, so
# a `sum` field needs no converter and no registration — the union names the
# arms and each arm's own dataclass fields give its payload. This mirrors what
# the Rust derive does with a native `enum`; the arity rule is identical, because
# a serify `sum` is a sum-of-products:
#
#     0 fields  -> a unit variant, no payload
#     1 field   -> that field's value is the payload
#     N fields  -> the payload is a struct holding the N fields


def _sum_arms(hint: Any) -> tuple[Any, ...] | None:
    """Return the arm classes if *hint* is a union of dataclasses, else None.

    `str | None` is an `optional<string>`, not a sum type, so any union
    mentioning None is rejected here and handled by the optional branch.
    """
    args = getattr(hint, "__args__", ())
    if len(args) < 2 or type(None) in args:  # noqa: E721
        return None
    if not all(dataclasses.is_dataclass(a) for a in args):
        return None
    return args


def _arm_tag(arm: type) -> str:
    """Schema tag for an arm: its class name in snake_case, or an explicit
    `serify_tag` class attribute when the two cannot agree."""
    explicit = arm.__dict__.get("serify_tag")
    if explicit is not None:
        return cast(str, explicit)
    out = []
    for i, ch in enumerate(arm.__name__):
        if ch.isupper():
            if i:
                out.append("_")
            out.append(ch.lower())
        else:
            out.append(ch)
    return "".join(out)


def _arm_by_tag(arms: tuple[Any, ...], tag: str) -> type:
    for arm in arms:
        if _arm_tag(arm) == tag:
            return cast(type, arm)
    known = ", ".join(_arm_tag(a) for a in arms)
    raise ValueError(f"unknown variant {tag!r} (declared: {known})")


def _set_sum(fm: FieldMap, key: str, val: Any, arms: tuple[Any, ...]) -> None:
    """Write the active arm as a Variant. The wire encoding of the payload is
    driven by the schema, so this only has to hand over the right Python value."""
    arm = type(val)
    if arm not in arms:
        known = ", ".join(a.__name__ for a in arms)
        raise ValueError(f"{key}: {arm.__name__} is not one of {known}")

    flds = dataclasses.fields(arm)
    if not flds:
        fm.set_variant(key, _arm_tag(arm), None)          # unit variant
    elif len(flds) == 1:
        payload = getattr(val, flds[0].name)
        # A single payload that is itself a model travels as a struct.
        hint = _get_type_hints(arm).get(flds[0].name)
        if isinstance(hint, type) and hasattr(hint, "to_field_map"):
            payload = hint.to_field_map(payload)
        fm.set_variant(key, _arm_tag(arm), payload)
    else:
        payload = FieldMap()                              # N fields -> a struct
        hints = _get_type_hints(arm)
        for f in flds:
            _set_fm(payload, f.metadata.get("serify", f.name), getattr(val, f.name),
                    hints.get(f.name, str))
        fm.set_variant(key, _arm_tag(arm), payload)


def _get_sum(fm: FieldMap, key: str, arms: tuple[Any, ...]) -> Any:
    """Rebuild the active arm from a Variant."""
    var = fm.get_variant(key)
    arm = _arm_by_tag(arms, var.tag)

    flds = dataclasses.fields(arm)
    if not flds:
        return arm()
    if len(flds) == 1:
        hint = _get_type_hints(arm).get(flds[0].name)
        if isinstance(hint, type) and hasattr(hint, "from_field_map") and isinstance(var.value, FieldMap):
            return arm(hint.from_field_map(var.value))
        return arm(var.value)
    if not isinstance(var.value, FieldMap):
        raise ValueError(f"{key}: variant {var.tag!r} needs a struct payload")
    hints = _get_type_hints(arm)
    return arm(**{
        f.name: _get_fm(var.value, f.metadata.get("serify", f.name), hints.get(f.name, str))
        for f in flds
    })


# _type_info kind → FieldMap accessor suffix (set_u64/get_u64 etc.).
_ACCESSOR_SUFFIX = {
    "uint8": "u8", "uint16": "u16", "uint32": "u32", "uint64": "u64",
    "int8": "i8", "int16": "i16", "int32": "i32", "int64": "i64",
    "float32": "f32", "float64": "f64",
}


def _set_fm(fm: FieldMap, key: str, val: Any, hint: Any) -> None:
    """Set *val* into *fm* at *key* based on *hint*."""
    kind, extra = _type_info(hint)
    if kind == "optional_string":
        fm.set_optional_string(key, val)
        return
    if kind == "optional_struct":
        fm.set_optional_struct(key, extra.to_field_map(val) if val is not None else None)
        return
    if val is None:
        raise ValueError(f"field {key!r} is None, but its type {hint!r} is not optional")
    if kind in ("uint8", "uint16", "uint32", "uint64", "int8", "int16", "int32", "int64"):
        getattr(fm, f"set_{_ACCESSOR_SUFFIX[kind]}")(key, int(val))
    elif kind in ("float32", "float64"):
        getattr(fm, f"set_{_ACCESSOR_SUFFIX[kind]}")(key, val)
    elif kind in ("bool", "string"):
        getattr(fm, f"set_{kind}")(key, val)
    elif kind == "bytes":
        fm.set_bytes(key, bytes(val))
    elif kind == "bytearray":
        # Held, not copied: --audit looks for a serializer that writes to it.
        fm.set_bytes(key, val)
    elif kind == "list_scalar":
        fm._fields[key] = list(val)
    elif kind == "struct":
        fm.set_struct(key, extra.to_field_map(val))
    elif kind == "list_struct":
        fm.set_list_struct(key, [extra.to_field_map(x) for x in val])
    elif kind == "map":
        _set_map_fm(fm, key, val, extra)
    elif kind == "sum":
        _set_sum(fm, key, val, extra)
    else:
        raise TypeError(f"field {key!r}: unsupported field type {hint!r}")


def _set_map_fm(fm: FieldMap, key: str, val: Any, val_hint: Any) -> None:
    """Set a map<K,V> field, handling str→FieldValue conversion."""
    if not isinstance(val, dict):
        raise TypeError(f"field {key!r} is a map, but holds {type(val).__name__}")
    fm.set_map(key, {str(k): _map_val(v, val_hint) for k, v in val.items()})


def _map_val(v: Any, val_hint: Any) -> Any:
    """Convert a Python value to a FieldMap-compatible value for map storage."""
    if isinstance(val_hint, type) and hasattr(val_hint, "to_field_map"):
        return val_hint.to_field_map(v)
    if val_hint is int:
        return int(v)
    if val_hint is float:
        return float(v)
    if val_hint is bool:
        return bool(v)
    if val_hint is bytes:
        return v if isinstance(v, (bytes, bytearray)) else bytes(v)
    return v


def _get_fm(fm: FieldMap, key: str, hint: Any) -> Any:
    """Get value from *fm* at *key* based on *hint*."""
    kind, extra = _type_info(hint)
    if kind in ("uint8", "uint16", "uint32", "uint64", "int8", "int16", "int32", "int64", "float32", "float64"):
        return getattr(fm, f"get_{_ACCESSOR_SUFFIX[kind]}")(key)
    if kind == "bool":
        return fm.get_bool(key)
    if kind == "string":
        return fm.get_string(key)
    if kind in ("bytes", "bytearray"):
        return fm.get_bytes(key)
    if kind == "list_scalar":
        return list(fm._field(key))
    if kind == "optional_string":
        return fm.get_optional_string(key)
    if kind == "struct":
        return extra.from_field_map(fm.get_struct(key))
    if kind == "list_struct":
        return [extra.from_field_map(x) for x in fm.get_list_struct(key)]
    if kind == "optional_struct":
        inner = fm.get_optional_struct(key)
        return extra.from_field_map(inner) if inner is not None else None
    if kind == "map":
        return _get_map_fm(fm, key, extra)
    if kind == "sum":
        return _get_sum(fm, key, extra)
    raise TypeError(f"field {key!r}: unsupported field type {hint!r}")


def _get_map_fm(fm: FieldMap, key: str, val_hint: Any) -> dict[str, Any]:
    """Read map<K,V> from FieldMap and convert back to Python dict."""
    raw = fm.get_map(key)
    out: dict[str, Any] = {}
    for k, v in raw.items():
        out[k] = _unmap_val(v, val_hint)
    return out


def _unmap_val(v: Any, val_hint: Any) -> Any:
    """Convert a FieldMap-compatible value back to Python."""
    if isinstance(val_hint, type) and hasattr(val_hint, "from_field_map"):
        if not isinstance(v, FieldMap):
            raise TypeError(f"a map value of {val_hint.__name__} must be a struct, got {type(v).__name__}")
        return val_hint.from_field_map(v)
    return v


def _collect_bytes_snaps(fm: FieldMap, snaps: list[tuple[FieldMap, str, Any]]) -> None:
    """Walk fm recursively; append (fm, key, clone) for every bytes/bytearray/memoryview
    field and for whole list_string / map-with-bytes fields."""
    for key in sorted(fm._fields.keys()):
        val = fm._fields[key]
        if isinstance(val, (bytes, bytearray, memoryview)):
            snaps.append((fm, key, bytes(val)))
        elif isinstance(val, FieldMap):
            _collect_bytes_snaps(val, snaps)
        elif isinstance(val, list):
            # list<string> — snapshot whole list if strings present
            if val and isinstance(val[0], str):
                snaps.append((fm, key, list(val)))
            else:
                for item in val:
                    if isinstance(item, FieldMap):
                        _collect_bytes_snaps(item, snaps)
        elif isinstance(val, dict):
            # map<K,V> — snapshot whole map if values are bytes/bytearray
            if any(isinstance(v, (bytes, bytearray, memoryview)) for v in val.values()):
                snaps.append((fm, key, {k: bytes(v) if isinstance(v, (bytes, bytearray, memoryview)) else v for k, v in val.items()}))
            else:
                for item in val.values():
                    if isinstance(item, FieldMap):
                        _collect_bytes_snaps(item, snaps)
        elif isinstance(val, Variant):
            # The variant itself cannot alias, but its payload can: snapshot the
            # whole field so a zero-copy payload shows up as a change.
            if isinstance(val.value, (bytes, bytearray, memoryview)):
                snaps.append((fm, key, Variant(val.tag, bytes(val.value))))
            elif isinstance(val.value, FieldMap):
                _collect_bytes_snaps(val.value, snaps)


def _dict_diffs(before: dict[str, Any] | None, after: dict[str, Any]) -> list[str]:
    """Return sorted list of top-level keys that differ between two dicts."""
    if before is None:
        return []
    diffs: list[str] = []
    for k in sorted(set(before.keys()) | set(after.keys())):
        bv = before.get(k)
        av = after.get(k)
        if bv != av:
            diffs.append(k)
    return diffs


# Names, in a finding, a value under test that is not a record: with no fields
# to name, the finding is about the whole value.
_ROOT_FINDING = "(root)"


def _audit_view(schema: dict[str, Any], root: Any) -> dict[str, Any]:
    """The encoded value under test as the dict the audit diffs: a record's
    fields, or any other value as a single entry."""
    enc = encode_value(schema, root)
    return cast(dict[str, Any], enc) if schema["type"] == "struct" else {_ROOT_FINDING: enc}


def _detect_root_zero_copy(root: Any, buf: bytearray) -> tuple[Any, list[str]]:
    """_detect_zero_copy for any value under test. Returns the value as the
    probe restored it."""
    if isinstance(root, FieldMap):
        return root, _detect_zero_copy(root, buf)
    view = FieldMap()
    view._fields[_ROOT_FINDING] = root
    zc = _detect_zero_copy(view, buf)
    return view._fields[_ROOT_FINDING], zc


def _detect_zero_copy(fm: FieldMap, buf: bytearray) -> list[str]:
    """XOR-flip buf; report any FieldMap fields that change (aliasing)."""
    if not buf:
        return []

    snaps: list[tuple[FieldMap, str, Any]] = []
    _collect_bytes_snaps(fm, snaps)

    for i in range(len(buf)):
        buf[i] ^= 0xFF

    aliased: list[str] = []
    for target_fm, key, orig in snaps:
        cur = target_fm._fields.get(key)
        if isinstance(orig, bytes):
            if isinstance(cur, (bytes, bytearray, memoryview)) and bytes(cur) != orig:
                aliased.append(key)
        elif isinstance(orig, Variant):
            if isinstance(cur, Variant) and bytes(cur.value) != orig.value:
                aliased.append(key)
        elif cur != orig:
            aliased.append(key)

    for target_fm, key, orig in snaps:
        target_fm._fields[key] = orig

    return aliased


def run(serialize_fn: SerializeFn, deserialize_fn: DeserializeFn) -> None:
    """Single-type worker: handles whatever type/format the runner asks for."""
    _run_loop(lambda _type, _format: (serialize_fn, deserialize_fn))


def _snapshot(v: Any) -> Any:
    """A deep copy of a FieldMap, or of one of its values, with every mutable
    buffer frozen to bytes. A model hands its bytearray fields to its FieldMap
    as the same objects, so a baseline that kept them would change with the
    model and hide an in-place edit."""
    if isinstance(v, FieldMap):
        out = FieldMap()
        for k, x in v._fields.items():
            out._fields[k] = _snapshot(x)
        return out
    if isinstance(v, (bytearray, memoryview)):
        return bytes(v)
    if isinstance(v, list):
        return [_snapshot(x) for x in v]
    if isinstance(v, dict):
        return {k: _snapshot(x) for k, x in v.items()}
    if isinstance(v, Variant):
        return Variant(v.tag, _snapshot(v.value))
    if isinstance(v, Some):
        return Some(_snapshot(v.value))
    return v


class Format:
    """One named format: a serializer, and optionally a deserializer.

    Under a `Type` that carries a model, the functions speak that model and
    never see a FieldMap — serify converts on the way in and out:

        Format(LedgerEntry.marshal, LedgerEntry.unmarshal)

    Under a `Type` with no model, they take and return the value under test
    itself: the FieldMap for a record, which is what a record with no natural
    class needs (the audit fixtures mutate a FieldMap on purpose), and the
    Variant, or the arm's name, for a sum or an enum under test.
    """

    def __init__(self, serializer: Any, deserializer: Any = None, *, model: type | None = None) -> None:
        self.serializer = serializer
        self.deserializer = deserializer
        # A format may speak its own class, overriding its Type's: one type's
        # formats need not share a model.
        self.model = model

    def _bind(self, model: type | None) -> tuple[SerializeFn | None, DeserializeFn | None]:
        """Wrap the worker's functions into the FieldMap-typed pair the run loop
        calls. With no model the functions already are that pair."""
        ser, deser = self.serializer, self.deserializer
        if self.model is not None:
            model = self.model

        if model is None:
            return cast("SerializeFn | None", ser), cast("DeserializeFn | None", deser)

        from_fm = model.from_field_map  # type: ignore[attr-defined]

        # The wrappers retain the instance each call used so --audit can read the
        # model live, not a FieldMap the worker never touched.
        state: dict[str, Any] = {"ser_model": None, "ser_before": None, "deser_model": None}

        def _serialize(fm: Any) -> bytes:
            if not isinstance(fm, FieldMap):
                raise ValueError(
                    f"model {model.__name__} is a record class, but the type under test is "
                    f"not a record: register it with no model, its functions taking the "
                    f"{type(fm).__name__}")
            m = from_fm(fm)
            state["ser_before"] = _snapshot(m.to_field_map())
            out = ser(m)
            state["ser_model"] = m
            return cast(bytes, out)

        def _deserialize(data: bytes) -> FieldMap:
            m = deser(data)
            fm = m.to_field_map()
            state["deser_model"] = m
            return cast(FieldMap, fm)

        def _probe(key: str) -> Callable[[], FieldMap | None]:
            def probe() -> FieldMap | None:
                m = state[key]
                return m.to_field_map() if m is not None else None
            return probe

        _serialize.serify_model_before = lambda: state["ser_before"]  # type: ignore[attr-defined]
        _serialize.serify_model_probe = _probe("ser_model")           # type: ignore[attr-defined]
        _deserialize.serify_model_probe = _probe("deser_model")       # type: ignore[attr-defined]

        return (
            _serialize if ser is not None else None,
            _deserialize if deser is not None else None,
        )


class Type:
    """One data type: a model and its named formats.

    `model` is the class the format functions speak — anything with
    `from_field_map`/`to_field_map`, which `@serify_model` generates. Pass
    None to register functions taking the value under test itself instead.
    """

    def __init__(self, model: type | None, formats: dict[str, Format]) -> None:
        self.model = model
        self.formats = formats

    def _resolve(self, format_name: str) -> tuple[SerializeFn | None, DeserializeFn | None] | None:
        fmt = self.formats.get(format_name)
        if fmt is None:
            return None
        return fmt._bind(self.model)


# A registered type is either a Type, or the plain nested dict of
# (serialize, deserialize) tuples that workers used before Type existed.
_Registered = Union["Type", dict[str, Union[tuple[SerializeFn, DeserializeFn], "Format"]]]


def _resolve_registered(
    types: dict[str, _Registered], type_name: str, format_name: str
) -> tuple[SerializeFn | None, DeserializeFn | None] | None:
    """Look one (type, format) up across both registration spellings.

    Separate from run_suite so it can be tested without a runner: an unresolved
    (type, format) is reported SKIPPED, so a registration shape this function
    silently fails to understand produces a *green* conformance run made
    entirely of SKIPs. Nothing downstream can tell that apart from a worker
    that legitimately does not implement the type.
    """
    entry = types.get(type_name)
    if entry is None:
        return None
    if isinstance(entry, Type):
        return entry._resolve(format_name)
    got = entry.get(format_name)
    if isinstance(got, Format):
        return got._bind(None)
    return got


def run_suite(types: dict[str, _Registered]) -> None:
    """Multi-type worker. `types` maps a type name to a `Type`, or to the older
    format-name -> (serialize, deserialize) dict, which still works. A (type,
    format) that is not registered is reported to the runner as SKIPPED rather
    than failing the run."""
    _run_loop(lambda t, f: _resolve_registered(types, t, f))


def _run_loop(
    resolve: Callable[[str, str], tuple[SerializeFn | None, DeserializeFn | None] | None],
) -> None:
    serialize_fn: SerializeFn | None = None
    deserialize_fn: DeserializeFn | None = None

    requests, responses = _connect_to_runner()

    def emit(obj: dict[str, Any]) -> None:
        responses.write(json.dumps(obj) + '\n')
        responses.flush()

    schema: dict[str, Any] = {}
    audit_enabled: bool = False
    for line in requests:
        line = line.strip()
        if not line:
            continue
        try:
            msg: dict[str, Any] = json.loads(line)
        except json.JSONDecodeError as e:
            # Answered rather than dropped: the runner would otherwise wait out
            # its timeout.
            emit({"op": "", "status": "ERROR", "error": f"malformed request: {e}"})
            continue

        op: str = msg.get("op", "")
        msg_id: str = msg.get("id", "")

        if op == "ping":
            emit({"op": "ping", "status": "OK", "protocol_version": PROTOCOL_VERSION, "domains": {}})

        elif op == "bind":
            schema = msg["schema"]
            _set_definitions(msg.get("definitions") or {})
            audit_enabled = msg.get("audit", False)
            pair = resolve(msg.get("type", ""), msg.get("format", ""))
            if pair is None:
                serialize_fn = deserialize_fn = None
                emit({"op": "bind", "status": "SKIPPED"})
                continue
            kinds = _unsupported_kinds(schema)
            if kinds:
                serialize_fn = deserialize_fn = None
                emit({"op": "bind", "status": "UNSUPPORTED", "kinds": kinds})
                continue
            serialize_fn, deserialize_fn = pair
            emit({"op": "bind", "status": "OK"})

        elif op == "serialize":
            try:
                if serialize_fn is None:
                    raise RuntimeError("serialize before a successful bind")
                fm = decode_value(schema, msg["data"])

                before = _audit_view(schema, fm) if audit_enabled else None

                b = serialize_fn(fm)
                hex_str = b.hex()

                audit: dict[str, Any] = {}
                if audit_enabled:
                    # With no model, `fm` already is the live state.
                    probe = getattr(serialize_fn, "serify_model_probe", None)

                    def _current() -> dict[str, Any]:
                        if probe is not None:
                            got = probe()
                            if got is not None:
                                return _audit_view(schema, got)
                        return _audit_view(schema, fm)

                    model_before = getattr(serialize_fn, "serify_model_before", None)
                    if model_before is not None and model_before() is not None:
                        before = _audit_view(schema, model_before())

                    # Mutation: compare the state before/after serialization.
                    after = _current()
                    diffs = _dict_diffs(before, after)
                    if diffs:
                        audit["mutations"] = diffs

                    # Output zero-copy: does returned buffer alias model fields?
                    # Only a mutable return type (bytearray/memoryview) can be
                    # flipped in place; immutable bytes cannot alias mutably, so
                    # there is nothing to detect for them.
                    if isinstance(b, (bytearray, memoryview)) and len(b) > 0:
                        for i in range(len(b)):
                            b[i] ^= 0xFF
                        after_flip = _current()
                        for i in range(len(b)):
                            b[i] ^= 0xFF  # restore
                        ozc = _dict_diffs(after, after_flip)
                        if ozc:
                            audit["output_zero_copy_fields"] = ozc

                    # Stability: serialize again, compare output.
                    try:
                        b2 = serialize_fn(fm)
                    except Exception as e:
                        audit["stable"] = False
                        audit["stable_error"] = str(e)
                    else:
                        if hex_str != b2.hex():
                            audit["stable"] = False

                resp: dict[str, Any] = {"id": msg_id, "op": "serialize", "status": "OK", "hex": hex_str}
                if audit:
                    resp["audit"] = audit
                emit(resp)
            except Exception as e:
                emit({"id": msg_id, "op": "serialize", "status": "ERROR", "error": str(e)})

        elif op == "deserialize":
            try:
                if deserialize_fn is None:
                    raise RuntimeError("deserialize before a successful bind")
                raw = bytes.fromhex(msg["hex"])
                buf = bytearray(raw)
                buf_snapshot = bytes(buf) if audit_enabled else None

                fm = deserialize_fn(bytes(buf))

                daudit: dict[str, Any] = {}
                if audit_enabled:
                    # Input-buffer mutation.
                    if buf_snapshot != bytes(buf):
                        daudit["input_mutated"] = True

                    # Zero-copy: XOR-flip buffer, check what moved with it. Runs
                    # BEFORE the stability re-call: that re-call overwrites the
                    # retained model with one built from the pristine snapshot,
                    # which never viewed `buf` and so cannot react to the flip.
                    dprobe = getattr(deserialize_fn, "serify_model_probe", None)
                    if dprobe is not None:
                        snap = _audit_view(schema, fm)
                        for i in range(len(buf)):
                            buf[i] ^= 0xFF
                        flipped = dprobe()
                        zc = _dict_diffs(snap, _audit_view(schema, flipped)) if flipped is not None else []
                        for i in range(len(buf)):
                            buf[i] ^= 0xFF  # restore
                    else:
                        fm, zc = _detect_root_zero_copy(fm, buf)
                    if zc:
                        daudit["zero_copy_fields"] = zc

                    # Deserialize stability: re-deserialize from a fresh clone.
                    if buf_snapshot is not None:
                        try:
                            fm2 = deserialize_fn(buf_snapshot)
                        except Exception as e:
                            daudit["deser_stable"] = False
                            daudit["deser_stable_error"] = str(e)
                        else:
                            if _dict_diffs(_audit_view(schema, fm), _audit_view(schema, fm2)):
                                daudit["deser_stable"] = False

                data = encode_value(schema, fm)
                resp = {"id": msg_id, "op": "deserialize", "status": "OK", "data": data}
                if daudit:
                    resp["audit"] = daudit
                emit(resp)
            except Exception as e:
                emit({"id": msg_id, "op": "deserialize", "status": "ERROR", "error": str(e)})

        elif op == "exit":
            sys.exit(0)

        else:
            emit({"id": msg_id, "op": op, "status": "ERROR", "error": f"unknown op {op!r}"})


_ADDR_ENV = 'SERIFY_ADDR'
_TOKEN_ENV = 'SERIFY_TOKEN'


def _connect_to_runner() -> tuple[typing.TextIO, typing.TextIO]:
    """Connect to the runner and send it the token: the protocol has a stream
    of its own because anything the worker prints to stdout would corrupt it
    there."""
    addr, token = os.environ.get(_ADDR_ENV), os.environ.get(_TOKEN_ENV)
    if not addr or not token:
        raise RuntimeError(
            f'{_ADDR_ENV} and {_TOKEN_ENV} are not set: a worker runs under the serify runner, which sets them')
    host, _, port = addr.rpartition(':')
    sock = socket.create_connection((host, int(port)))
    # One small message per round trip: Nagle's algorithm would hold each
    # behind the ACK of the last.
    sock.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
    requests = sock.makefile('r', encoding='utf-8', newline='\n')
    responses = sock.makefile('w', encoding='utf-8', newline='\n')
    responses.write(token + '\n')
    responses.flush()
    return requests, responses
