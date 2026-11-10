# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

"""Python audit worker: 7 audit formats, plus 3 model-level ones.

The `audit_model` type at the bottom injects the same faults over the same
layout through the *model* path — what real workers use.
"""
import os, struct, sys
from dataclasses import dataclass, field
_lib_dir = os.path.join(os.path.dirname(__file__), '../../../../lib/python')
if not os.path.isdir(_lib_dir):
    raise RuntimeError(f"serify library not found at {_lib_dir}; fix the relative path")
sys.path.insert(0, _lib_dir)
from serify import FieldMap, Format, Type, run_suite, serify_model  # noqa: E402

_unstable_ctr = 0
_deser_unstable_ctr = 0
_model_unstable_ctr = 0


def _marshal(fm):
    val = fm.get_u32("value")
    tag = fm.get_string("tag").encode()
    payload = fm.get_bytes("payload")
    tags = fm.get_list_string("tags")
    buf = struct.pack("<I", val)
    buf += struct.pack("<B", len(tag)) + tag
    buf += struct.pack("<I", len(payload)) + payload
    buf += struct.pack("<B", len(tags))
    for t in tags:
        b = t.encode()
        buf += struct.pack("<B", len(b)) + b
    return buf


def _unmarshal(data, copy_payload=True):
    fm = FieldMap()
    off = 0
    fm.set_u32("value", struct.unpack_from("<I", data, off)[0]); off += 4
    tlen = data[off]; off += 1
    fm.set_string("tag", data[off:off + tlen].decode()); off += tlen
    plen = struct.unpack_from("<I", data, off)[0]; off += 4
    payload = data[off:off + plen]; off += plen
    fm.set_bytes("payload", bytes(payload) if copy_payload else payload)
    tcount = data[off]; off += 1
    tags = []
    for _ in range(tcount):
        tl = data[off]; off += 1
        tags.append(data[off:off + tl].decode()); off += tl
    fm.set_list_string("tags", tags)
    return fm


def clean_ser(fm):
    return _marshal(fm)


def clean_deser(data):
    return _unmarshal(data, True)


def mutating_ser(fm):
    buf = _marshal(fm)
    fm.set_u32("value", 0)
    return buf


def unstable_ser(fm):
    global _unstable_ctr
    buf = _marshal(fm) + struct.pack("<B", _unstable_ctr)
    _unstable_ctr += 1
    return buf


def deser_unstable_deser(data):
    global _deser_unstable_ctr
    fm = _unmarshal(data, True)
    if _deser_unstable_ctr > 0:
        fm.set_u32("value", fm.get_u32("value") + 1)
    _deser_unstable_ctr += 1
    return fm


@serify_model
@dataclass
class AuditBuf:
    """`audit` with its payload in a bytearray: a FieldMap holds immutable bytes,
    so editing a payload in place needs a model that opts in to a mutable one."""
    payload: bytearray = field(default_factory=bytearray)
    tag: str = ""
    value: int = 0
    tags: list[str] = field(default_factory=list)

    def __post_init__(self):
        self.payload = bytearray(self.payload)


def value_mutating_ser(m):
    """Scrubs the payload in place after marshaling."""
    buf = _marshal_model(m)
    if m.payload:
        m.payload[0] ^= 0xFF
    return buf


def _unmarshal_buf(data):
    m = _unmarshal_model(data)
    return AuditBuf(payload=bytearray(m.payload), tag=m.tag, value=m.value, tags=m.tags)


def output_zero_copy_ser(fm):
    """Returns a bytearray and points the payload at its own bytes inside it,
    through a memoryview."""
    out = bytearray(_marshal(fm))
    off = 4 + 1 + len(fm.get_string("tag").encode()) + 4
    n = len(fm.get_bytes("payload"))
    fm.set_bytes("payload", memoryview(out)[off:off + n])
    return out


def input_mutating_deser(data):
    fm = _unmarshal(data, True)
    ba = bytearray(data)
    if ba:
        ba[0] ^= 0xFF
    return fm


# ── audit_model: the same faults through the model path ──────────────────────

@serify_model
@dataclass
class AuditModel:
    payload: bytes = b""
    tag: str = ""
    value: int = 0
    tags: list[str] = field(default_factory=list)


def _marshal_model(m):
    tag = m.tag.encode()
    buf = struct.pack("<I", m.value)
    buf += struct.pack("<B", len(tag)) + tag
    buf += struct.pack("<I", len(m.payload)) + bytes(m.payload)
    buf += struct.pack("<B", len(m.tags))
    for t in m.tags:
        b = t.encode()
        buf += struct.pack("<B", len(b)) + b
    return buf


def _unmarshal_model(data):
    off = 0
    value = struct.unpack_from("<I", data, off)[0]; off += 4
    tlen = data[off]; off += 1
    tag = data[off:off + tlen].decode(); off += tlen
    plen = struct.unpack_from("<I", data, off)[0]; off += 4
    payload = bytes(data[off:off + plen]); off += plen
    tcount = data[off]; off += 1
    tags = []
    for _ in range(tcount):
        tl = data[off]; off += 1
        tags.append(data[off:off + tl].decode()); off += tl
    return AuditModel(payload=payload, tag=tag, value=value, tags=tags)


def model_clean_ser(m):
    return _marshal_model(m)


def model_mutating_ser(m):
    buf = _marshal_model(m)
    m.value = 0
    return buf


def model_unstable_ser(m):
    """The positive control: this fault shows in the returned bytes, so it
    reports whether or not the model survives the call."""
    global _model_unstable_ctr
    buf = _marshal_model(m) + struct.pack("<B", _model_unstable_ctr)
    _model_unstable_ctr += 1
    return buf


if __name__ == '__main__':
    run_suite({"audit_model": Type(AuditModel, {
        "clean": Format(model_clean_ser, _unmarshal_model),
        "mutating": Format(model_mutating_ser, _unmarshal_model),
        "unstable": Format(model_unstable_ser, _unmarshal_model),
        "value-mutating": Format(value_mutating_ser, _unmarshal_buf, model=AuditBuf),
    }), "audit": {
        "clean": (clean_ser, clean_deser),
        "mutating": (mutating_ser, clean_deser),
        "unstable": (unstable_ser, clean_deser),
        "deser-unstable": (clean_ser, deser_unstable_deser),
        "input-mutating": (clean_ser, input_mutating_deser),
        "output-zero-copy": (output_zero_copy_ser, clean_deser),
        "value-mutating": Format(value_mutating_ser, _unmarshal_buf, model=AuditBuf),
    }})
