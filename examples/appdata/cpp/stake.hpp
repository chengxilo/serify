// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Stake mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
// container. An int reaches the model as a serify::Int, which converts to
// fixed-width bytes and nothing else, and bits as the ListBool a list<bool> is;
// the layout is at the top of cases/stake.serify.

#pragma once

#include "serify.hpp"
#include "wire.hpp"

#include <cstdint>
#include <stdexcept>
#include <string>
#include <vector>

struct Stake {
    uint64_t validator{};
    serify::Int balance;
    serify::Int delta;
    serify::ListBool committee;
    serify::ListBool flags;
};

SERIFY_TO(Stake,
    SERIFY_FIELD(validator, u64)
    SERIFY_FIELD(balance, int)
    SERIFY_FIELD(delta, int)
    SERIFY_FIELD(committee, bits)
    SERIFY_FIELD(flags, bits)
)

SERIFY_FROM(Stake,
    SERIFY_FROM_FIELD(validator, u64)
    SERIFY_FROM_FIELD(balance, int)
    SERIFY_FROM_FIELD(delta, int)
    SERIFY_FROM_FIELD(committee, bits)
    SERIFY_FROM_FIELD(flags, bits)
)

constexpr size_t kUint256Bytes = 32;
constexpr size_t kFlagCount = 8;

// Least-significant first; a Bitlist adds one more 1 bit after the last, which
// carries its length.
inline std::vector<uint8_t> pack_bits(const serify::ListBool& bits, bool delimited) {
    const size_t n = bits.size();
    std::vector<uint8_t> out(delimited ? n / 8 + 1 : (n + 7) / 8);
    for (size_t i = 0; i < n; ++i)
        if (bits[i]) out[i / 8] |= static_cast<uint8_t>(1u << (i % 8));
    if (delimited) out[n / 8] |= static_cast<uint8_t>(1u << (n % 8));
    return out;
}

inline serify::ListBool unpack_bits(const std::vector<uint8_t>& b, size_t n) {
    serify::ListBool out(n);
    for (size_t i = 0; i < n; ++i) out[i] = (b[i / 8] >> (i % 8)) & 1;
    return out;
}

// A Bitlist's length is the position of its highest set bit, which must sit in
// the last byte.
inline serify::ListBool unpack_bitlist(const std::vector<uint8_t>& b) {
    if (b.empty() || b.back() == 0)
        throw std::runtime_error("committee: a Bitlist must end in a byte holding its delimiter bit");
    size_t high = 7;
    while (!((b.back() >> high) & 1)) --high;
    return unpack_bits(b, 8 * (b.size() - 1) + high);
}

inline std::vector<uint8_t> stake_marshal(const Stake& s) {
    if (s.flags.size() != kFlagCount)
        throw std::runtime_error("flags: want 8 bits, got " + std::to_string(s.flags.size()));
    std::vector<uint8_t> out;
    put_le<uint64_t>(out, s.validator, 8);
    auto balance = s.balance.to_le_bytes(kUint256Bytes, false);
    auto delta = s.delta.to_le_bytes(kUint256Bytes, true);
    out.insert(out.end(), balance.begin(), balance.end());
    out.insert(out.end(), delta.begin(), delta.end());
    auto committee = pack_bits(s.committee, true);
    put_len_prefixed(out, committee.data(), committee.size());
    auto flags = pack_bits(s.flags, false);
    out.insert(out.end(), flags.begin(), flags.end());
    return out;
}

inline Stake stake_unmarshal(const std::vector<uint8_t>& data) {
    size_t off = 0;
    Stake s;
    s.validator = take_le<uint64_t>(data, off, 8);
    need_bytes(data, off, 2 * kUint256Bytes);
    auto at = [&](size_t n) {
        std::vector<uint8_t> b(data.begin() + static_cast<std::ptrdiff_t>(off),
                               data.begin() + static_cast<std::ptrdiff_t>(off + n));
        off += n;
        return b;
    };
    s.balance = serify::Int::from_le_bytes(at(kUint256Bytes), false);
    s.delta = serify::Int::from_le_bytes(at(kUint256Bytes), true);
    s.committee = unpack_bitlist(take_len_prefixed(data, off));
    need_bytes(data, off, 1);
    s.flags = unpack_bits(at(1), kFlagCount);
    if (off != data.size()) throw std::runtime_error(std::to_string(data.size() - off) + " trailing bytes");
    return s;
}
