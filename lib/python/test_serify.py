# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

"""Unit tests for the @serify_model decorator and FieldMap.

This module deliberately uses ``from __future__ import annotations`` so that
every type hint is a string (forward reference). Resolving them requires a
working typing.get_type_hints path in serify._get_type_hints — a regression
test for the bug where the ``typing`` module was never imported and resolution
always silently fell back to raw ``__annotations__``.
"""

from __future__ import annotations

from dataclasses import dataclass, field

import pytest

from serify import (FieldMap, Format, Type, Variant, _detect_zero_copy, _resolve_registered,
                    decode_field_map, decode_value, encode_field_map, encode_value, serify_model)


@serify_model
@dataclass
class Money:
    amount: int
    currency: str


@serify_model
@dataclass
class User:
    user_id: int
    name: str
    active: bool
    score: float
    email: str = field(default="", metadata={"serify": "email_addr"})
    balance: Money = None  # type: ignore[assignment]
    tags: list[str] = field(default_factory=list)
    limits: dict[str, int] = field(default_factory=dict)


def make_user() -> User:
    return User(
        user_id=42,
        name="Dana",
        active=True,
        score=1.5,
        email="dana@example.com",
        balance=Money(amount=1999, currency="USD"),
        tags=["a", "b"],
        limits={"daily": 10, "monthly": 300},
    )


def test_forward_refs_resolve():
    # With future annotations, hints are strings; the nested model and builtins
    # must still resolve to real types instead of falling back to raw strings.
    from serify import _get_type_hints

    hints = _get_type_hints(User)
    assert hints["user_id"] is int
    assert hints["balance"] is Money
    assert hints["tags"] == list[str]


def test_decode_of_data_missing_a_field_raises() -> None:
    schema = [{"name": "a", "type": "uint32"}, {"name": "b", "type": "string"}]
    with pytest.raises(ValueError, match="field 'b' is missing from the data"):
        decode_field_map({"a": 5}, schema)


def test_decode_of_data_with_a_field_not_in_the_schema_raises() -> None:
    schema = [{"name": "a", "type": "uint32"}, {"name": "b", "type": "string"}]
    with pytest.raises(ValueError, match="field 'c' is not in the schema"):
        decode_field_map({"a": 5, "b": "x", "c": 1}, schema)


def test_encode_of_a_field_map_missing_a_field_raises() -> None:
    schema = [{"name": "a", "type": "uint32"}, {"name": "b", "type": "string"}]
    fm = FieldMap()
    fm.set_u32("a", 5)
    with pytest.raises(ValueError, match="field 'b' is not set"):
        encode_field_map(fm, schema)


@pytest.mark.parametrize("getter", ["get_u32", "get_list_u32", "get_struct", "get_optional_string", "get_map"])
def test_getter_of_a_missing_field_raises(getter: str) -> None:
    with pytest.raises(KeyError, match="field 'gone' not found"):
        getattr(FieldMap(), getter)("gone")


def test_optional_getter_returns_none_for_a_present_none() -> None:
    fm = FieldMap()
    fm.set_optional_string("note", None)
    assert fm.get_optional_string("note") is None


def test_model_with_a_field_the_field_map_lacks_raises() -> None:
    fm = FieldMap()
    fm.set_u64("amount", 5)
    with pytest.raises(KeyError, match="field 'currency' not found"):
        Money.from_field_map(fm)


def test_model_with_an_unsupported_field_type_raises() -> None:
    @serify_model
    @dataclass
    class Stamp:
        at: complex

    with pytest.raises(TypeError, match="unsupported field type"):
        Stamp(at=1j).to_field_map()


def test_model_with_none_in_a_field_that_is_not_optional_raises() -> None:
    with pytest.raises(ValueError, match="field 'currency' is None, but its type .* is not optional"):
        Money(amount=5, currency=None).to_field_map()  # type: ignore[arg-type]


def test_round_trip_scalars_and_rename():
    u = make_user()
    fm = u.to_field_map()

    assert fm.get_i64("user_id") == 42
    assert fm.get_string("name") == "Dana"
    assert fm.get_bool("active") is True
    assert fm.get_f64("score") == 1.5
    # Renamed via field metadata.
    assert fm.get_string("email_addr") == "dana@example.com"

    back = User.from_field_map(fm)
    assert back == u


def test_nested_struct_maps_to_field_map():
    fm = make_user().to_field_map()
    nested = fm.get_struct("balance")
    assert isinstance(nested, FieldMap)
    assert nested.get_i64("amount") == 1999
    assert nested.get_string("currency") == "USD"


def test_dict_maps_to_map():
    fm = make_user().to_field_map()
    assert fm.get_map("limits") == {"daily": 10, "monthly": 300}


def test_list_string_round_trip():
    fm = make_user().to_field_map()
    assert fm.get_list_string("tags") == ["a", "b"]
    assert User.from_field_map(fm).tags == ["a", "b"]


def test_large_int_precision():
    # Values beyond 2^53 must survive exactly (Python ints are arbitrary
    # precision; nothing in the model path may route them through float).
    u = make_user()
    u.user_id = 18446744073709551615
    fm = u.to_field_map()
    assert fm.get_u64("user_id") == 18446744073709551615
    assert User.from_field_map(fm).user_id == 18446744073709551615



def sum_schema():
    """A sum carrying a bytes payload — the shape zero-copy detection must see."""
    return [{
        "name": "channel",
        "type": "sum<silent, receipt: bytes>",
        "fields": [],
        "variants": [
            {"name": "silent"},
            {"name": "receipt", "payload": {"name": "receipt", "type": "bytes", "fields": []}},
        ],
    }]


def test_sum_detect_zero_copy_on_payload():
    # A deserializer that aliases the input buffer into a sum bytes payload
    # must be reported. Before _collect_bytes_snaps grew a Variant branch the
    # walker never descended into the variant and this returned [].
    buf = bytearray(b"\x01\x02\x03\x04")
    fm = FieldMap()
    fm.set_variant("channel", "receipt", memoryview(buf))  # aliased, not copied

    assert _detect_zero_copy(fm, buf) == ["channel"]


def test_sum_detect_zero_copy_ignores_owned_payload():
    # The mirror image: a payload that copied out of the buffer is not aliasing
    # and must stay silent, or every correct worker would be warned at.
    buf = bytearray(b"\x01\x02\x03\x04")
    fm = FieldMap()
    fm.set_variant("channel", "receipt", bytes(buf))  # copied

    assert _detect_zero_copy(fm, buf) == []


def test_vectors():
    """The vectors every library shares: decoding each wire value and encoding
    it back must give the value it came from."""
    import json
    import pathlib

    path = pathlib.Path(__file__).parent.parent / "vectors" / "vectors.json"
    for v in json.loads(path.read_text(encoding="utf-8")):
        root = decode_value(v["schema"], v["data"])
        assert encode_value(v["schema"], root) == v["data"], f"{v['name']} did not round-trip"


def test_partial_vectors():
    """The vectors of kinds only some libraries implement: each whose kinds this
    one implements round-trips."""
    import json
    import pathlib

    from serify import _set_definitions, _unsupported_kinds

    path = pathlib.Path(__file__).parent.parent / "vectors" / "partial" / "vectors.json"
    ran = 0
    for v in json.loads(path.read_text(encoding="utf-8")):
        if _unsupported_kinds(v["schema"]):
            continue
        _set_definitions(v.get("definitions") or {})
        root = decode_value(v["schema"], v["data"])
        assert encode_value(v["schema"], root) == v["data"], f"{v['name']} did not round-trip"
        ran += 1
    assert ran > 0, "int and bits are implemented, so their vectors run"


def test_unsupported_kinds():
    """Each vector's schema is one the library implements, and kinds.json names
    what it must report missing."""
    import json
    import pathlib

    from serify import _unsupported_kinds

    root = pathlib.Path(__file__).parent.parent / "vectors"
    for v in json.loads((root / "vectors.json").read_text(encoding="utf-8")):
        assert _unsupported_kinds(v["schema"]) == [], v["name"]
    for k in json.loads((root / "kinds.json").read_text(encoding="utf-8")):
        assert _unsupported_kinds(k["schema"]) == k["unsupported"], k["name"]


def test_floats_arrive_as_floats():
    """A float in a list or map must reach the worker as a float.

    _decode_list and _decode_map used to fall through to the raw JSON, handing
    the worker the hex a float travels as. That round-trips unchanged, so only a
    look at the decoded value catches it.
    """
    import struct as _struct

    one_half = _struct.pack("<d", 1.5).hex()
    fm = decode_field_map(
        {"l": [one_half], "m": {"a": one_half}},
        [{"name": "l", "type": "list<float64>"}, {"name": "m", "type": "map<string,float64>"}],
    )
    assert fm._fields["l"] == [1.5]
    assert fm._fields["m"] == {"a": 1.5}


def test_list_rejects_unknown_elem_type():
    """An unsupported element type must raise, not pass the raw JSON through."""
    try:
        decode_field_map({"v": [1, 2]}, [{"name": "v", "type": "list<nope>"}])
    except ValueError as exc:
        assert "nope" in str(exc)
    else:
        raise AssertionError("expected ValueError for list<nope>")


def test_map_rejects_unknown_value_type():
    try:
        decode_field_map({"m": {"a": 1}}, [{"name": "m", "type": "map<string,nope>"}])
    except ValueError as exc:
        assert "nope" in str(exc)
    else:
        raise AssertionError("expected ValueError for map<string,nope>")


def test_unknown_field_type_raises_both_directions():
    """A type the library does not know must fail loudly, not silently.

    Decoding used to fall off the chain (leaving the field absent from the
    FieldMap) and encoding used to `return v` untouched. Both surface far
    downstream as a missing or wrong value rather than as "this library does not
    know that type" — which is exactly what happened to every library's audit
    walker when `sum` was added.
    """
    schema = [{"name": "v", "type": "nope"}]
    try:
        decode_field_map({"v": 1}, schema)
    except ValueError as exc:
        assert "nope" in str(exc)
    else:
        raise AssertionError("expected ValueError decoding an unknown type")

    fm = FieldMap()
    fm.set_u32("v", 1)
    try:
        encode_field_map(fm, schema)
    except ValueError as exc:
        assert "nope" in str(exc)
    else:
        raise AssertionError("expected ValueError encoding an unknown type")


# run_suite accepts a Type carrying a model, and also the older
# format -> (serialize, deserialize) dict that the test fixtures still use.
# A conformance run passes under either spelling, so the difference between
# "both shapes work" and "one silently resolves to nothing" is only visible
# here.


@serify_model
@dataclass
class _Rec:
    n: int = 0


def _rec_schema():
    return [{"name": "n", "type": "uint32"}]


def _marshal(r: _Rec) -> bytes:
    return r.n.to_bytes(4, "little")


def _unmarshal(data: bytes) -> _Rec:
    return _Rec(n=int.from_bytes(data[:4], "little"))


def test_type_with_model_binds_through_the_model():
    """The registered functions speak _Rec; serify does both conversions."""
    t = Type(_Rec, {"binary": Format(_marshal, _unmarshal)})
    ser, deser = t._resolve("binary")

    fm = FieldMap()
    fm.set_u32("n", 7)
    assert ser(fm) == (7).to_bytes(4, "little")

    out = deser((9).to_bytes(4, "little"))
    assert isinstance(out, FieldMap)
    assert encode_field_map(out, _rec_schema()) == {"n": 9}


def test_type_without_model_passes_the_field_map_through():
    """model=None is the path for a type with no natural class: the functions
    are already FieldMap-typed and must not be wrapped."""
    def ser(fm: FieldMap) -> bytes:
        return fm.get_u32("n").to_bytes(4, "little")

    def deser(data: bytes) -> FieldMap:
        fm = FieldMap()
        fm.set_u32("n", int.from_bytes(data[:4], "little"))
        return fm

    t = Type(None, {"binary": Format(ser, deser)})
    got_ser, got_deser = t._resolve("binary")
    assert got_ser is ser, "a model-less Format must hand back the function unwrapped"
    assert got_deser is deser


def test_format_without_deserializer_reports_none():
    """A serialize-only format must yield None, not a wrapper that calls None."""
    t = Type(_Rec, {"binary": Format(_marshal)})
    ser, deser = t._resolve("binary")
    assert ser is not None
    assert deser is None, "no deserializer registered, so the pair's second half must be None"


def test_unknown_format_and_type_resolve_to_none():
    t = Type(_Rec, {"binary": Format(_marshal, _unmarshal)})
    assert t._resolve("json") is None


def test_run_suite_resolves_both_registration_shapes():
    """The Type spelling and the older nested-dict spelling must both resolve.

    This is the test that a conformance run cannot replace. An unresolved
    (type, format) is reported SKIPPED, so dropping either branch yields a run
    of all-SKIP cells that still exits 0 — measured: 40 SKIP, 0 FAIL, exit 0.
    """
    as_type = {"rec": Type(_Rec, {"binary": Format(_marshal, _unmarshal)})}
    as_dict = {"rec": {"binary": (lambda fm: b"", lambda data: FieldMap())}}

    for name, types in (("Type", as_type), ("dict", as_dict)):
        pair = _resolve_registered(types, "rec", "binary")
        assert pair is not None, f"{name} registration resolved to nothing"
        ser, deser = pair
        assert ser is not None and deser is not None, f"{name} registration lost a direction"

    assert _resolve_registered(as_type, "rec", "json") is None
    assert _resolve_registered(as_type, "nope", "binary") is None
    assert _resolve_registered(as_dict, "nope", "binary") is None


def test_option_and_enum_are_tagged():
    """An option travels as the sum none | some(T) and an enum as {arm: null};
    the bare forms fail."""
    schema = [{"name": "o", "type": "optional<uint64>"}, {"name": "e", "type": "enum<red,green>"}]
    for wire in ({"o": {"some": "5"}, "e": {"green": None}}, {"o": {"none": None}, "e": {"red": None}}):
        assert encode_field_map(decode_field_map(wire, schema), schema) == wire
    for bad in (
        {"o": "5", "e": {"red": None}},
        {"o": None, "e": {"red": None}},
        {"o": {"maybe": "5"}, "e": {"red": None}},
        {"o": {"none": None}, "e": "red"},
        {"o": {"none": None}, "e": {"blue": None}},
    ):
        with pytest.raises(ValueError):
            decode_field_map(bad, schema)


def test_sum_under_test_reaches_model_less_functions_as_a_variant():
    """A sum under test travels bare: functions with no model take the Variant."""
    schema = {"type": "sum<empty, circle: uint32>", "variants": [
        {"name": "empty"}, {"name": "circle", "payload": {"name": "circle", "type": "uint32"}}]}
    root = decode_value(schema, {"circle": 9})
    assert isinstance(root, Variant) and (root.tag, root.value) == ("circle", 9)
    assert encode_value(schema, root) == {"circle": 9}
