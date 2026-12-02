# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

"""`Stake` mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
container. An `int` reaches the model as a Python int and `bits` as the
list[bool] a list<bool> is; the layout is at the top of cases/stake.serify.
"""

import struct
from dataclasses import dataclass

from serify import serify_model
from wire import take

UINT256_BYTES = 32
FLAG_COUNT = 8


def pack_bits(bits: "list[bool]", delimited: bool) -> bytes:
    """Least-significant first; a Bitlist adds one more 1 bit after the last,
    which carries its length."""
    n = len(bits)
    out = bytearray(n // 8 + 1 if delimited else (n + 7) // 8)
    for i, bit in enumerate(bits):
        if bit:
            out[i // 8] |= 1 << (i % 8)
    if delimited:
        out[n // 8] |= 1 << (n % 8)
    return bytes(out)


def unpack_bits(b: bytes, n: int) -> "list[bool]":
    return [b[i // 8] & (1 << (i % 8)) != 0 for i in range(n)]


def unpack_bitlist(b: bytes) -> "list[bool]":
    """A Bitlist's length is the position of its highest set bit, which must
    sit in the last byte."""
    if not b or b[-1] == 0:
        raise ValueError("committee: a Bitlist must end in a byte holding its delimiter bit")
    return unpack_bits(b, 8 * (len(b) - 1) + b[-1].bit_length() - 1)


@serify_model
@dataclass
class Stake:
    validator: int
    balance: int
    delta: int
    committee: "list[bool]"
    flags: "list[bool]"

    def marshal(self) -> bytes:
        if len(self.flags) != FLAG_COUNT:
            raise ValueError(f"flags: want {FLAG_COUNT} bits, got {len(self.flags)}")
        committee = pack_bits(self.committee, True)
        return (
            struct.pack("<Q", self.validator)
            + self.balance.to_bytes(UINT256_BYTES, "little", signed=False)
            + self.delta.to_bytes(UINT256_BYTES, "little", signed=True)
            + struct.pack("<I", len(committee))
            + committee
            + pack_bits(self.flags, False)
        )

    @classmethod
    def unmarshal(cls, data: bytes) -> "Stake":
        (validator,) = struct.unpack_from("<Q", take(data, 0, 8))
        balance = int.from_bytes(take(data, 8, UINT256_BYTES), "little", signed=False)
        delta = int.from_bytes(take(data, 40, UINT256_BYTES), "little", signed=True)
        (n,) = struct.unpack_from("<I", take(data, 72, 4))
        committee = unpack_bitlist(take(data, 76, n))
        flags = unpack_bits(take(data, 76 + n, 1), FLAG_COUNT)
        if len(data) != 77 + n:
            raise ValueError(f"{len(data) - 77 - n} trailing bytes")
        return cls(validator, balance, delta, committee, flags)
