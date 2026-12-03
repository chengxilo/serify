// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

#pragma once
// workerlib.hpp - C++ single-header workerlib for the cross-language serialization framework.
// Usage: #include "workerlib.hpp"  then implement serialize/deserialize and call serify::run().

#include <algorithm>
#include <array>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <iostream>
#include <map>
#include <unordered_map>
#include <memory>
#include <optional>
#include <set>
#include <sstream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <tuple>
#include <variant>
#if __cplusplus >= 202002L
#include <span>
#endif
#include <type_traits>
#include <vector>

// The protocol travels over TCP. MinGW does not read the pragma: link with
// -lws2_32 there.
#ifdef _WIN32
#ifndef NOMINMAX
#define NOMINMAX
#endif
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#ifndef NOGDI
#define NOGDI
#endif
#include <winsock2.h>
#include <ws2tcpip.h>
#pragma comment(lib, "ws2_32.lib")
#else
#include <netdb.h>
#include <netinet/in.h>
#include <netinet/tcp.h>
#include <sys/socket.h>
#include <unistd.h>
#endif

namespace serify {

// Forward declarations for recursive types

class FieldMap;
using StructPtr   = std::shared_ptr<FieldMap>;
using ListStruct  = std::vector<StructPtr>;

// FieldValue variant

using Bytes      = std::vector<uint8_t>;
using ListString = std::vector<std::string>;
// A list<uint8> is byte-for-byte a Bytes, and std::variant cannot hold the same
// alternative twice, so the two share one alternative rather than colliding.
using ListU8     = Bytes;
using ListU16    = std::vector<uint16_t>;
using ListU32    = std::vector<uint32_t>;
using ListU64    = std::vector<uint64_t>;
using ListU128   = std::vector<unsigned __int128>;
using ListI8     = std::vector<int8_t>;
using ListI16    = std::vector<int16_t>;
using ListI32    = std::vector<int32_t>;
using ListI64    = std::vector<int64_t>;
using ListI128   = std::vector<__int128>;
using ListF32    = std::vector<float>;
using ListF64    = std::vector<double>;
using ListBool   = std::vector<bool>;
using ListBytes  = std::vector<Bytes>;

// u128/i128: __int128 is a GCC/Clang extension with no std::stoull /
// std::to_string, so serify_u128_from_str / serify_u128_to_str below do the
// decimal conversion by hand. uint64_t would truncate every value above 2^64.
using u128 = unsigned __int128;
using i128 = __int128;

// An integer of any size, the value of a schema `int`. serify takes no
// big-integer dependency (docs/spec/idl.md, Decision 6): a codec needs bytes,
// not arithmetic, so an Int converts to and from fixed-width two's-complement
// bytes and decimal text, and nothing more.
class Int {
public:
    Int() = default;

    bool negative() const { return neg_; }

    // Parses decimal text, with an optional leading '-'.
    static Int parse(const std::string& s) {
        bool neg = !s.empty() && s[0] == '-';
        std::string digits = neg ? s.substr(1) : s;
        if (digits.empty() || digits.find_first_not_of("0123456789") != std::string::npos)
            throw std::runtime_error("\"" + s + "\" is not a decimal integer");
        std::vector<uint8_t> mag;
        for (char d : digits) {
            uint32_t carry = (uint32_t)(d - '0');
            for (auto it = mag.rbegin(); it != mag.rend(); ++it) {
                uint32_t x = (uint32_t)*it * 10 + carry;
                *it = (uint8_t)x;
                carry = x >> 8;
            }
            for (; carry; carry >>= 8) mag.insert(mag.begin(), (uint8_t)carry);
        }
        return Int(neg, std::move(mag));
    }

    // Writes decimal text.
    std::string to_string() const {
        if (mag_.empty()) return "0";
        std::vector<uint8_t> rest = mag_;
        std::string digits;
        while (!rest.empty()) {
            uint32_t rem = 0;
            for (auto& b : rest) {
                uint32_t x = (rem << 8) | b;
                b = (uint8_t)(x / 10);
                rem = x % 10;
            }
            digits.push_back((char)('0' + rem));
            size_t first = 0;
            while (first < rest.size() && rest[first] == 0) first++;
            rest.erase(rest.begin(), rest.begin() + (long)first);
        }
        if (neg_) digits.push_back('-');
        return std::string(digits.rbegin(), digits.rend());
    }

    // Reads little-endian bytes; with is_signed, as two's complement.
    static Int from_le_bytes(const std::vector<uint8_t>& le, bool is_signed) {
        std::vector<uint8_t> be(le.rbegin(), le.rend());
        if (is_signed && !be.empty() && (be[0] & 0x80)) return Int(true, negate(be));
        return Int(false, std::move(be));
    }

    // Writes exactly width little-endian bytes; with is_signed, as two's
    // complement. Throws when the value does not fit.
    std::vector<uint8_t> to_le_bytes(size_t width, bool is_signed) const {
        auto too_big = [&] {
            return std::runtime_error(to_string() + " does not fit in " + std::to_string(width) +
                                      (is_signed ? " signed" : "") + " bytes");
        };
        if (neg_ && !is_signed) throw std::runtime_error(to_string() + " is negative, so it has no unsigned bytes");
        if (mag_.size() > width) throw too_big();
        std::vector<uint8_t> be(width - mag_.size(), 0);
        be.insert(be.end(), mag_.begin(), mag_.end());
        if (neg_) be = negate(be);
        bool top_set = !be.empty() && (be[0] & 0x80);
        if (is_signed && top_set != neg_) throw too_big();
        return std::vector<uint8_t>(be.rbegin(), be.rend());
    }

    bool operator==(const Int& o) const { return neg_ == o.neg_ && mag_ == o.mag_; }
    bool operator!=(const Int& o) const { return !(*this == o); }

private:
    Int(bool neg, std::vector<uint8_t> mag) : mag_(std::move(mag)) {
        size_t first = 0;
        while (first < mag_.size() && mag_[first] == 0) first++;
        mag_.erase(mag_.begin(), mag_.begin() + (long)first);
        neg_ = neg && !mag_.empty();
    }

    // Two's-complement negation of a big-endian byte string, at its own width.
    static std::vector<uint8_t> negate(std::vector<uint8_t> b) {
        for (auto& x : b) x = (uint8_t)~x;
        for (auto it = b.rbegin(); it != b.rend(); ++it)
            if (++*it != 0) break;
        return b;
    }

    bool neg_ = false;
    std::vector<uint8_t> mag_; // big-endian, no leading zero byte; empty for zero
};

using ListInt  = std::vector<Int>;
using ListBits = std::vector<std::vector<bool>>;

// A read-only view of bytes owned elsewhere: std::span<const uint8_t> where the
// standard has it, a pointer and a length otherwise. A model field of this type
// (or std::string_view) holds a view rather than a copy, which is what a
// zero-copy decoder does; --audit then reports it.
#if __cplusplus >= 202002L
using BytesView = std::span<const uint8_t>;
#else
struct BytesView {
    const uint8_t* ptr = nullptr;
    size_t len = 0;
    BytesView() = default;
    BytesView(const uint8_t* p, size_t n) : ptr(p), len(n) {}
    const uint8_t* data() const { return ptr; }
    size_t size() const { return len; }
    bool empty() const { return len == 0; }
    const uint8_t* begin() const { return ptr; }
    const uint8_t* end() const { return ptr + len; }
    uint8_t operator[](size_t i) const { return ptr[i]; }
};
#endif

// Decimal <-> 128-bit conversion. The standard library provides neither for
// __int128, so both directions are done by hand.
inline u128 serify_u128_from_str(const std::string& s) {
    u128 n = 0;
    for (char c : s) {
        if (c < '0' || c > '9') throw std::runtime_error("invalid u128: " + s);
        n = n * 10 + (u128)(c - '0');
    }
    return n;
}

inline i128 serify_i128_from_str(const std::string& s) {
    bool neg = !s.empty() && s[0] == '-';
    u128 mag = serify_u128_from_str(neg ? s.substr(1) : s);
    // Negate in the unsigned domain so that the most negative value (-2^127,
    // whose magnitude does not fit in i128) round-trips correctly.
    return neg ? (i128)(~mag + 1) : (i128)mag;
}

inline std::string serify_u128_to_str(u128 n) {
    if (n == 0) return "0";
    std::string out;
    while (n > 0) { out += char('0' + (int)(n % 10)); n /= 10; }
    std::reverse(out.begin(), out.end());
    return out;
}

inline std::string serify_i128_to_str(i128 n) {
    if (n < 0) {
        u128 mag = ~(u128)n + 1;   // works for -2^127 too
        return "-" + serify_u128_to_str(mag);
    }
    return serify_u128_to_str((u128)n);
}


// The present value of an option whose element is itself an option, so that
// some(none) stays apart from none: an option<option<T>> holds std::monostate
// (none) or a SomePtr whose value is the inner option. Every other option holds
// its value bare. Behind a shared_ptr, as a Variant's payload is, so FieldValue
// is not recursive.
struct Some;
using SomePtr = std::shared_ptr<Some>;

// An omap's entries, or a map's whose key no JSON object can carry (a record,
// say), in order. Behind a shared_ptr for the same reason as SomePtr.
struct Entries;
using EntriesPtr = std::shared_ptr<Entries>;

// A sum carried as another sum's payload. Behind a shared_ptr, as a Variant's
// own payload is, so FieldValue is not recursive.
struct Variant;
using VariantPtr = std::shared_ptr<Variant>;

using FieldValue = std::variant<
    uint8_t, uint16_t, uint32_t, uint64_t,
    int8_t,  int16_t,  int32_t,  int64_t,
    u128,    i128,
    float,   double,
    bool,
    std::string,
    Bytes,
    ListString,
    ListU16,
    ListU32,
    ListU64,
    ListU128,
    ListI8,
    ListI16,
    ListI32,
    ListI64,
    ListI128,
    ListF32,
    ListF64,
    ListBool,
    ListBytes,
    std::optional<std::string>,
    StructPtr,                          // struct
    ListStruct,                         // list<struct>
    std::optional<StructPtr>,           // optional<struct>
    // A null optional<T> for every T with no std::optional alternative of its
    // own; otherwise an optional<uint32> has nowhere to put "no value".
    std::monostate,                     // null
    SomePtr,                            // optional<optional<T>>, present
    Int,                                // int
    ListInt,                            // list<int>
    ListBits,                           // list<bits>; a bits is a ListBool
    EntriesPtr,                         // omap<K,V>, or map<K,V> with any other K
    VariantPtr                          // a sum as a sum's payload
>;

struct Entries {
    std::vector<std::pair<FieldValue, FieldValue>> items;
};

struct Some {
    FieldValue value;
};

// Map fields are stored separately to avoid recursive variant definition.
//
// unordered_map, not map: a schema `map<K,V>` is unordered and the format
// decides entry order (docs/protocol.md § Maps). A worker whose format is
// canonical over maps sorts explicitly, as every other language must.
using MapStore = std::unordered_map<std::string, FieldValue>;

// One arm of a sum: a tag and its decoded payload (null for a unit variant).
// The payload is held behind a shared_ptr so Variant does not have to be one of
// FieldValue's alternatives, which would make the variant recursive.
struct Variant {
    std::string tag;
    std::shared_ptr<FieldValue> value;

    bool is_unit() const { return value == nullptr; }
    template<typename T> T payload() const {
        if (!value) throw std::runtime_error("variant \"" + tag + "\" has no payload");
        return std::get<T>(*value);
    }
};

// FieldMap

class FieldMap {
    std::map<std::string, FieldValue> _f;
    std::map<std::string, MapStore>  _maps;
    std::map<std::string, Variant>   _variants;
public:
    template<typename T> T get(const std::string& k) const {
        auto it = _f.find(k);
        if (it == _f.end()) throw std::runtime_error("field not found: " + k);
        return std::get<T>(it->second);
    }
    template<typename T> const T& ref(const std::string& k) const {
        auto it = _f.find(k);
        if (it == _f.end()) throw std::runtime_error("field not found: " + k);
        return std::get<T>(it->second);
    }
    template<typename T> void set(const std::string& k, T v) { _f[k] = std::move(v); }
    bool has(const std::string& k) const {
        return _f.count(k) > 0 || _maps.count(k) > 0 || _variants.count(k) > 0;
    }
    bool has_map(const std::string& k) const { return _maps.count(k) > 0; }
    bool has_variant(const std::string& k) const { return _variants.count(k) > 0; }
    const std::map<std::string, FieldValue>& raw() const { return _f; }
    // Store an already-built FieldValue, for the codec paths that carry a value
    // whose alternative is only known at run time (a list element, say).
    void set_raw(const std::string& k, FieldValue v) { _f[k] = std::move(v); }
    const std::map<std::string, MapStore>& maps() const { return _maps; }
    const std::map<std::string, Variant>& variants() const { return _variants; }

    uint8_t  get_u8 (const std::string& k) const { return get<uint8_t>(k); }
    uint16_t get_u16(const std::string& k) const { return get<uint16_t>(k); }
    uint32_t get_u32(const std::string& k) const { return get<uint32_t>(k); }
    uint64_t get_u64(const std::string& k) const { return get<uint64_t>(k); }
    u128 get_u128(const std::string& k) const { return get<u128>(k); }
    i128 get_i128(const std::string& k) const { return get<i128>(k); }
    int8_t   get_i8 (const std::string& k) const { return get<int8_t>(k); }
    int16_t  get_i16(const std::string& k) const { return get<int16_t>(k); }
    int32_t  get_i32(const std::string& k) const { return get<int32_t>(k); }
    int64_t  get_i64(const std::string& k) const { return get<int64_t>(k); }
    float    get_f32(const std::string& k) const { return get<float>(k); }
    double   get_f64(const std::string& k) const { return get<double>(k); }
    bool     get_bool(const std::string& k) const { return get<bool>(k); }
    std::string get_string(const std::string& k) const { return get<std::string>(k); }
    Bytes       get_bytes(const std::string& k)  const { return get<Bytes>(k); }
    ListString  get_list_string(const std::string& k) const { return get<ListString>(k); }
    // Views into this FieldMap's own storage, for view-typed model fields. They
    // are valid only while this FieldMap lives and the field is not replaced.
    std::string_view get_string_view(const std::string& k) const { return ref<std::string>(k); }
    BytesView get_bytes_view(const std::string& k) const {
        auto& b = ref<Bytes>(k);
        return BytesView(b.data(), b.size());
    }
    std::vector<std::string_view> get_list_string_view(const std::string& k) const {
        auto& l = ref<ListString>(k);
        return std::vector<std::string_view>(l.begin(), l.end());
    }
    ListU8      get_list_u8(const std::string& k) const { return get<ListU8>(k); }
    ListU16     get_list_u16(const std::string& k) const { return get<ListU16>(k); }
    ListU32     get_list_u32(const std::string& k) const { return get<ListU32>(k); }
    ListU64     get_list_u64(const std::string& k) const { return get<ListU64>(k); }
    ListU128    get_list_u128(const std::string& k) const { return get<ListU128>(k); }
    ListI8      get_list_i8(const std::string& k) const { return get<ListI8>(k); }
    ListI16     get_list_i16(const std::string& k) const { return get<ListI16>(k); }
    ListI32     get_list_i32(const std::string& k) const { return get<ListI32>(k); }
    ListI64     get_list_i64(const std::string& k) const { return get<ListI64>(k); }
    ListI128    get_list_i128(const std::string& k) const { return get<ListI128>(k); }
    ListF32     get_list_f32(const std::string& k) const { return get<ListF32>(k); }
    ListF64     get_list_f64(const std::string& k) const { return get<ListF64>(k); }
    ListBool    get_list_bool(const std::string& k) const { return get<ListBool>(k); }
    Int         get_int(const std::string& k) const { return get<Int>(k); }
    // A bits is held as the ListBool a list<bool> is.
    ListBool    get_bits(const std::string& k) const { return get<ListBool>(k); }
    ListBytes   get_list_bytes(const std::string& k) const { return get<ListBytes>(k); }
    std::optional<std::string> get_optional_string(const std::string& k) const {
        return get<std::optional<std::string>>(k);
    }
    StructPtr get_struct(const std::string& k) const { return get<StructPtr>(k); }
    ListStruct get_list_struct(const std::string& k) const { return get<ListStruct>(k); }
    std::optional<StructPtr> get_optional_struct(const std::string& k) const {
        return get<std::optional<StructPtr>>(k);
    }

    void set_u8 (const std::string& k, uint8_t v)  { _f[k] = v; }
    void set_u16(const std::string& k, uint16_t v) { _f[k] = v; }
    void set_u32(const std::string& k, uint32_t v) { _f[k] = v; }
    void set_u64(const std::string& k, uint64_t v) { _f[k] = v; }
    void set_u128(const std::string& k, u128 v) { _f[k] = v; }
    void set_list_u128(const std::string& k, ListU128 v) { _f[k] = std::move(v); }
    void set_list_i128(const std::string& k, ListI128 v) { _f[k] = std::move(v); }
    void set_i128(const std::string& k, i128 v) { _f[k] = v; }
    void set_i8 (const std::string& k, int8_t v)   { _f[k] = v; }
    void set_i16(const std::string& k, int16_t v)  { _f[k] = v; }
    void set_i32(const std::string& k, int32_t v)  { _f[k] = v; }
    void set_i64(const std::string& k, int64_t v)  { _f[k] = v; }
    void set_f32(const std::string& k, float v)    { _f[k] = v; }
    void set_f64(const std::string& k, double v)   { _f[k] = v; }
    void set_bool(const std::string& k, bool v)    { _f[k] = v; }
    void set_string(const std::string& k, std::string v) { _f[k] = std::move(v); }
    void set_bytes(const std::string& k, Bytes v)        { _f[k] = std::move(v); }
    void set_list_string(const std::string& k, ListString v) { _f[k] = std::move(v); }
    // A view-typed model field is stored as a copy: the FieldMap always owns.
    void set_string_view(const std::string& k, std::string_view v) { _f[k] = std::string(v); }
    void set_bytes_view(const std::string& k, BytesView v) { _f[k] = Bytes(v.begin(), v.end()); }
    void set_list_string_view(const std::string& k, const std::vector<std::string_view>& v) {
        _f[k] = ListString(v.begin(), v.end());
    }
    void set_list_u8(const std::string& k, ListU8 v) { _f[k] = std::move(v); }
    void set_list_u16(const std::string& k, ListU16 v) { _f[k] = std::move(v); }
    void set_list_u32(const std::string& k, ListU32 v) { _f[k] = std::move(v); }
    void set_list_u64(const std::string& k, ListU64 v) { _f[k] = std::move(v); }
    void set_list_i8(const std::string& k, ListI8 v) { _f[k] = std::move(v); }
    void set_list_i16(const std::string& k, ListI16 v) { _f[k] = std::move(v); }
    void set_list_i32(const std::string& k, ListI32 v) { _f[k] = std::move(v); }
    void set_list_i64(const std::string& k, ListI64 v) { _f[k] = std::move(v); }
    void set_list_f32(const std::string& k, ListF32 v) { _f[k] = std::move(v); }
    void set_list_f64(const std::string& k, ListF64 v) { _f[k] = std::move(v); }
    void set_list_bool(const std::string& k, ListBool v) { _f[k] = std::move(v); }
    void set_int(const std::string& k, Int v) { _f[k] = std::move(v); }
    void set_bits(const std::string& k, ListBool v) { _f[k] = std::move(v); }
    void set_list_bytes(const std::string& k, ListBytes v) { _f[k] = std::move(v); }
    void set_optional_string(const std::string& k, std::optional<std::string> v) { _f[k] = std::move(v); }
    void set_struct(const std::string& k, StructPtr v) { _f[k] = std::move(v); }
    void set_list_struct(const std::string& k, ListStruct v) { _f[k] = std::move(v); }
    void set_optional_struct(const std::string& k, std::optional<StructPtr> v) { _f[k] = std::move(v); }
    void set_map(const std::string& k, MapStore v) { _maps[k] = std::move(v); }
    const MapStore& get_map(const std::string& k) const {
        static const MapStore empty;
        auto it = _maps.find(k);
        return it != _maps.end() ? it->second : empty;
    }

    // Store a sum value: the active variant's tag and payload.
    void set_variant(const std::string& k, std::string tag, FieldValue v) {
        _variants[k] = Variant{std::move(tag), std::make_shared<FieldValue>(std::move(v))};
    }
    // Store a unit variant (no payload).
    void set_variant(const std::string& k, std::string tag) {
        _variants[k] = Variant{std::move(tag), nullptr};
    }
    // Return the sum value stored at k.
    const Variant& get_variant(const std::string& k) const {
        auto it = _variants.find(k);
        if (it == _variants.end()) throw std::runtime_error("sum field not found: " + k);
        return it->second;
    }
};

// Simple JSON value type (enough for our protocol)

struct Json {
    // Raw is a number this writer must emit exactly as spelled. JSON's only
    // number is the double, which cannot hold a 64-bit integer: max uint64
    // rounds up to 2^64 and comes back out of range. A worker with a u64 or i64
    // field builds one of these from the integer's own decimal form instead.
    enum Kind { Null, Bool, Number, String_, Array, Object, Raw } kind;
    bool b{};
    double num{};
    std::string str;
    std::vector<Json> arr;
    std::vector<std::pair<std::string,Json>> obj;

    static Json null_()            { return {Null}; }
    static Json bool_(bool b)      { Json j{Bool}; j.b = b; return j; }
    static Json num_(double n)     { Json j{Number}; j.num = n; return j; }
    static Json str_(std::string s){ Json j{String_}; j.str = std::move(s); return j; }
    static Json arr_()             { return {Array}; }
    static Json obj_()             { return {Object}; }
    static Json raw_(std::string text){ Json j{Raw}; j.str = std::move(text); return j; }

    void push(Json v) { arr.push_back(std::move(v)); }
    void set(std::string k, Json v) { obj.push_back({std::move(k), std::move(v)}); }

    const Json* get(const std::string& k) const {
        for (auto& p : obj) if (p.first == k) return &p.second;
        return nullptr;
    }
    std::string as_str() const { return str; }
    double as_num() const { return num; }
    // The other half of Raw. The parser keeps every number's source text here,
    // so a field whose value does not survive a double can be read from the
    // token rather than from `num`.
    const std::string& as_token() const { return str; }
    bool as_bool() const { return b; }
    bool is_null() const { return kind == Null; }
    bool is_obj()  const { return kind == Object; }
    bool is_arr()  const { return kind == Array; }
};

// JSON serializer

static void json_write(std::ostream& o, const Json& j) {
    switch (j.kind) {
        case Json::Null:   o << "null"; break;
        case Json::Raw:    o << j.str; break;
        case Json::Bool:   o << (j.b ? "true" : "false"); break;
        case Json::Number: {
            // A whole number prints as an integer so it does not come out as
            // "1e+06", but only when it actually fits: converting a double
            // outside long long's range is undefined, and customer's max
            // float32 (3.4e38) is outside it. Negative zero compares equal to
            // 0 but would print without its sign, so it takes the float path.
            constexpr double kLLMax = 9223372036854775808.0; // 2^63, exclusive
            if (j.num > -kLLMax && j.num < kLLMax && j.num == (double)(long long)j.num && !std::signbit(j.num)) {
                o << (long long)j.num;
                break;
            }
            // Default ostream precision is 6 significant digits, which silently
            // rounds anything needing more: max float32 went out as
            // 3.40282e+38 and came back a different float32. 17 is what an
            // IEEE-754 double needs to round-trip.
            const auto saved = o.precision(17);
            o << j.num;
            o.precision(saved);
            break;
        }
        case Json::String_: {
            o << '"';
            for (unsigned char c : j.str) {
                if (c == '"')  o << "\\\"";
                else if (c == '\\') o << "\\\\";
                else if (c == '\n') o << "\\n";
                else if (c == '\r') o << "\\r";
                else if (c == '\t') o << "\\t";
                else if (c < 0x20) { o << "\\u00"; char buf[3]; snprintf(buf,3,"%02x",c); o << buf; }
                else o << (char)c;
            }
            o << '"';
            break;
        }
        case Json::Array:
            o << '[';
            for (size_t i = 0; i < j.arr.size(); i++) {
                if (i) o << ',';
                json_write(o, j.arr[i]);
            }
            o << ']';
            break;
        case Json::Object:
            o << '{';
            for (size_t i = 0; i < j.obj.size(); i++) {
                if (i) o << ',';
                json_write(o, Json::str_(j.obj[i].first));
                o << ':';
                json_write(o, j.obj[i].second);
            }
            o << '}';
            break;
    }
}

static void emit(std::ostream& out, const Json& j) {
    json_write(out, j);
    out << '\n';
    out.flush();
}

namespace detail {

#ifdef _WIN32
using socket_t = SOCKET;
constexpr socket_t invalid_socket = INVALID_SOCKET;
inline void close_socket(socket_t s) { closesocket(s); }
#else
using socket_t = int;
constexpr socket_t invalid_socket = -1;
inline void close_socket(socket_t s) { ::close(s); }
#endif

// A stream buffer over the connection to the runner, so the run loop reads and
// writes it as it would std::cin and std::cout.
class SocketBuf : public std::streambuf {
public:
    explicit SocketBuf(socket_t s) : s_(s) {
        setg(in_, in_, in_);
        setp(out_, out_ + sizeof out_);
    }
    SocketBuf(const SocketBuf&) = delete;
    SocketBuf& operator=(const SocketBuf&) = delete;
    ~SocketBuf() override {
        sync();
        close_socket(s_);
    }

protected:
    int_type underflow() override {
        auto n = ::recv(s_, in_, static_cast<int>(sizeof in_), 0);
        if (n <= 0) return traits_type::eof();
        setg(in_, in_, in_ + n);
        return traits_type::to_int_type(in_[0]);
    }
    int_type overflow(int_type c) override {
        if (sync() != 0) return traits_type::eof();
        if (!traits_type::eq_int_type(c, traits_type::eof())) {
            *pptr() = traits_type::to_char_type(c);
            pbump(1);
        }
        return traits_type::not_eof(c);
    }
    int sync() override {
        for (const char* p = pbase(); p < pptr();) {
            auto n = ::send(s_, p, static_cast<int>(pptr() - p), 0);
            if (n <= 0) return -1;
            p += n;
        }
        setp(out_, out_ + sizeof out_);
        return 0;
    }

private:
    socket_t s_;
    char in_[1 << 16];
    char out_[1 << 16];
};

constexpr const char* addr_env = "SERIFY_ADDR";
constexpr const char* token_env = "SERIFY_TOKEN";

// connect_to_runner connects to the runner the environment names. The protocol
// has a stream of its own because anything the worker prints to stdout would
// corrupt it there.
inline socket_t connect_to_runner(const std::string& addr) {
#ifdef _WIN32
    WSADATA wsa;
    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) throw std::runtime_error("WSAStartup failed");
#endif
    auto sep = addr.rfind(':');
    std::string host = addr.substr(0, sep), port = addr.substr(sep + 1);
    addrinfo hints{};
    hints.ai_family = AF_UNSPEC;
    hints.ai_socktype = SOCK_STREAM;
    addrinfo* res = nullptr;
    if (getaddrinfo(host.c_str(), port.c_str(), &hints, &res) != 0)
        throw std::runtime_error("resolve the runner address " + addr);
    socket_t s = ::socket(res->ai_family, res->ai_socktype, res->ai_protocol);
    bool connected = s != invalid_socket && ::connect(s, res->ai_addr, static_cast<int>(res->ai_addrlen)) == 0;
    freeaddrinfo(res);
    if (!connected) {
        if (s != invalid_socket) close_socket(s);
        throw std::runtime_error("connect to the runner at " + addr);
    }
    // One small message per round trip: Nagle's algorithm would hold each
    // behind the ACK of the last.
    int one = 1;
    setsockopt(s, IPPROTO_TCP, TCP_NODELAY, reinterpret_cast<const char*>(&one), sizeof one);
    return s;
}

} // namespace detail

// JSON parser (minimal, enough for protocol messages)

// parse_hex4 reads the 4 hex digits of a \uXXXX escape. On entry p points at the
// 'u'; on exit it points at the last hex digit, so the caller's p++ moves past it.
inline uint32_t parse_hex4(const char*& p) {
    uint32_t v = 0;
    for (int i = 0; i < 4; i++) {
        char c = *(++p);
        v <<= 4;
        if      (c >= '0' && c <= '9') v |= (uint32_t)(c - '0');
        else if (c >= 'a' && c <= 'f') v |= (uint32_t)(c - 'a' + 10);
        else if (c >= 'A' && c <= 'F') v |= (uint32_t)(c - 'A' + 10);
        else throw std::runtime_error("invalid \\u escape");
    }
    return v;
}

inline void append_utf8(std::string& s, uint32_t cp) {
    if (cp < 0x80) {
        s += (char)cp;
    } else if (cp < 0x800) {
        s += (char)(0xC0 | (cp >> 6));
        s += (char)(0x80 | (cp & 0x3F));
    } else if (cp < 0x10000) {
        s += (char)(0xE0 | (cp >> 12));
        s += (char)(0x80 | ((cp >> 6) & 0x3F));
        s += (char)(0x80 | (cp & 0x3F));
    } else {
        s += (char)(0xF0 | (cp >> 18));
        s += (char)(0x80 | ((cp >> 12) & 0x3F));
        s += (char)(0x80 | ((cp >> 6) & 0x3F));
        s += (char)(0x80 | (cp & 0x3F));
    }
}

// Parser reads one JSON text and throws on anything that is not one: a
// decoder built on it must reject a truncated or malformed document rather
// than return the part it could read.
struct Parser {
    const char* p;
    const char* end;

    [[noreturn]] void fail(const std::string& what) const {
        throw std::runtime_error("invalid JSON: " + what);
    }

    void skip_ws() { while (p < end && (*p==' '||*p=='\t'||*p=='\n'||*p=='\r')) p++; }

    void expect(char c, const char* what) {
        skip_ws();
        if (p >= end || *p != c) fail(what);
        p++;
    }

    void literal(const char* word) {
        const size_t n = std::strlen(word);
        if (static_cast<size_t>(end - p) < n || std::memcmp(p, word, n) != 0) fail("unknown literal");
        p += n;
    }

    std::string parse_string() {
        if (p >= end || *p != '"') fail("expected a string");
        p++;
        std::string s;
        for (;; p++) {
            if (p >= end) fail("unterminated string");
            if (*p == '"') { p++; return s; }
            if (*p != '\\') { s += *p; continue; }
            if (++p >= end) fail("unterminated string");
            switch (*p) {
                case '"': s+='"'; break; case '\\': s+='\\'; break;
                case '/': s+='/'; break;
                case 'b': s+='\b'; break; case 'f': s+='\f'; break;
                case 'n': s+='\n'; break; case 'r': s+='\r'; break;
                case 't': s+='\t'; break;
                case 'u': {
                    // \uXXXX -> UTF-8. Go's encoding/json escapes <, > and &
                    // this way by default, so schema types arrive as
                    // "optional\u003cstring\u003e"; dropping the escape here
                    // mangles every composite type name.
                    if (end - p < 5) fail("unterminated string");
                    uint32_t cp = parse_hex4(p);
                    if (cp >= 0xD800 && cp <= 0xDBFF && p + 6 < end &&
                        *(p + 1) == '\\' && *(p + 2) == 'u') {
                        p += 2;                       // step onto the low surrogate's 'u'
                        uint32_t lo = parse_hex4(p);
                        cp = 0x10000 + ((cp - 0xD800) << 10) + (lo - 0xDC00);
                    }
                    append_utf8(s, cp);
                    break;
                }
                default: fail(std::string("invalid escape \\") + *p);
            }
        }
    }

    Json parse() {
        skip_ws();
        if (p >= end) fail("unexpected end of input");
        switch (*p) {
            case '"': return Json::str_(parse_string());
            case 'n': literal("null"); return Json::null_();
            case 't': literal("true"); return Json::bool_(true);
            case 'f': literal("false"); return Json::bool_(false);
            case '[': {
                p++; auto j = Json::arr_();
                skip_ws();
                if (p < end && *p == ']') { p++; return j; }
                for (;;) {
                    j.push(parse());
                    skip_ws();
                    if (p < end && *p == ',') { p++; continue; }
                    expect(']', "expected , or ] in an array");
                    return j;
                }
            }
            case '{': {
                p++; auto j = Json::obj_();
                skip_ws();
                if (p < end && *p == '}') { p++; return j; }
                for (;;) {
                    skip_ws();
                    auto k = parse_string();
                    expect(':', "expected : after an object key");
                    j.set(std::move(k), parse());
                    skip_ws();
                    if (p < end && *p == ',') { p++; continue; }
                    expect('}', "expected , or } in an object");
                    return j;
                }
            }
        }
        return parse_number();
    }

    bool digits() {
        const char* from = p;
        while (p < end && *p >= '0' && *p <= '9') p++;
        return p != from;
    }

    Json parse_number() {
        const char* start = p;
        if (p < end && *p == '-') p++;
        if (p < end && *p == '0') p++;
        else if (!digits()) fail(p < end ? std::string("unexpected character ") + *p : "expected a digit");
        if (p < end && *p == '.') {
            p++;
            if (!digits()) fail("expected a digit after .");
        }
        if (p < end && (*p == 'e' || *p == 'E')) {
            p++;
            if (p < end && (*p == '+' || *p == '-')) p++;
            if (!digits()) fail("expected a digit in the exponent");
        }
        Json j = Json::num_(0);
        j.str.assign(start, static_cast<size_t>(p - start)); // the undamaged token
        j.num = std::strtod(j.str.c_str(), nullptr);
        return j;
    }
};



static Json parse_json(const std::string& s) {
    Parser par{s.data(), s.data()+s.size()};
    Json j = par.parse();
    par.skip_ws();
    if (par.p != par.end) par.fail("trailing characters after the value");
    return j;
}

// Hex utilities

static std::string to_hex(const uint8_t* data, size_t len) {
    static const char* h = "0123456789abcdef";
    std::string s(len*2, '0');
    for (size_t i=0;i<len;i++) { s[2*i]=h[data[i]>>4]; s[2*i+1]=h[data[i]&0xf]; }
    return s;
}
static std::vector<uint8_t> from_hex(const std::string& s) {
    std::vector<uint8_t> out(s.size()/2);
    for (size_t i=0;i<out.size();i++) {
        auto nibble=[](char c)->uint8_t{
            return c>='0'&&c<='9'?c-'0':c>='a'&&c<='f'?c-'a'+10:c-'A'+10;
        };
        out[i]=(nibble(s[2*i])<<4)|nibble(s[2*i+1]);
    }
    return out;
}

// SchemaField - carries nested fields for struct types

struct SchemaField;

// One arm of a sum: a tag and its payload schema (empty for a unit variant).
struct SchemaVariant {
    std::string name;
    std::vector<SchemaField> payload; // 0 or 1 element; a vector keeps SchemaField incomplete here
};

struct SchemaField {
    std::string name, type;
    std::vector<SchemaField> fields; // nested schema for struct / list[struct] / optional[struct]
    std::vector<SchemaVariant> variants; // arms of a sum<...>; empty otherwise
    std::map<std::string, std::string> tags;
    // The key's own schema, for a map or an omap that travels as [key, value]
    // entries: 0 or 1 element, as a SchemaVariant's payload is.
    std::vector<SchemaField> key;

    const SchemaVariant& find_variant(const std::string& tag) const {
        for (auto& sv : variants) if (sv.name == tag) return sv;
        throw std::runtime_error("unknown variant \"" + tag + "\"");
    }
};

static std::vector<SchemaField> parse_schema_fields(const Json& arr);

// Parses one schema node: a named field, or, named "", the type under test.
static SchemaField parse_schema_node(const Json& f, std::string name) {
    SchemaField sf;
    sf.name = std::move(name);
    auto* tp = f.get("type");
    if (!tp) throw std::runtime_error("schema node \"" + sf.name + "\" has no type");
    sf.type = tp->as_str();
    if (auto* fl = f.get("fields")) sf.fields = parse_schema_fields(*fl);
    if (auto* vs = f.get("variants")) {
        if (vs->is_arr()) {
            for (auto& v : vs->arr) {
                SchemaVariant sv;
                if (auto* nm = v.get("name")) sv.name = nm->as_str();
                if (auto* pl = v.get("payload"); pl && pl->is_obj()) {
                    auto* pn = pl->get("name");
                    sv.payload.push_back(parse_schema_node(*pl, pn ? pn->as_str() : ""));
                }
                sf.variants.push_back(std::move(sv));
            }
        }
    }
    if (auto* k = f.get("key"); k && k->is_obj()) sf.key.push_back(parse_schema_node(*k, "k"));
    if (auto* tg = f.get("tags")) {
        for (auto& kv : tg->obj) sf.tags[kv.first] = kv.second.as_str();
    }
    return sf;
}

static std::vector<SchemaField> parse_schema_fields(const Json& arr) {
    std::vector<SchemaField> result;
    if (!arr.is_arr()) return result;
    for (auto& f : arr.arr) {
        auto* nm = f.get("name");
        result.push_back(parse_schema_node(f, nm ? nm->as_str() : ""));
    }
    return result;
}

// Splits on every comma not nested inside <> or [].
static std::vector<std::string> serify_split_top_level(const std::string& s) {
    std::vector<std::string> parts;
    int depth = 0;
    size_t start = 0;
    for (size_t i = 0; i < s.size(); i++) {
        char c = s[i];
        if (c == '<' || c == '[') depth++;
        else if (c == '>' || c == ']') depth--;
        else if (c == ',' && depth == 0) { parts.push_back(s.substr(start, i - start)); start = i + 1; }
    }
    parts.push_back(s.substr(start));
    return parts;
}

static std::string serify_trim(const std::string& s) {
    size_t b = s.find_first_not_of(' '), e = s.find_last_not_of(' ');
    return b == std::string::npos ? "" : s.substr(b, e - b + 1);
}

static void serify_collect_unsupported(const std::string& t, std::set<std::string>& missing) {
    // Every kind this library implements: the names a schema type string starts with.
    static const std::set<std::string> kKinds = {
        "uint8", "uint16", "uint32", "uint64", "uint128", "int8", "int16", "int32", "int64", "int128",
        "float32", "float64", "bool", "string", "bytes", "struct", "optional", "list", "array", "map",
        "enum", "sum", "int", "bits", "float16", "bfloat16", "set", "bag", "omap", "ref",
    };
    size_t open = t.find('<');
    std::string base = open == std::string::npos ? t : t.substr(0, open);
    if (!kKinds.count(base)) { missing.insert(base); return; }
    if (open == std::string::npos || base == "enum" || base == "sum" || base == "ref") return;
    size_t end = !t.empty() && t.back() == '>' ? t.size() - 1 : t.size();
    auto params = serify_split_top_level(t.substr(open + 1, end - open - 1));
    if (base == "array") params.resize(1);
    for (auto& p : params) serify_collect_unsupported(serify_trim(p), missing);
}

static void serify_collect_unsupported(const SchemaField& sf, std::set<std::string>& missing) {
    serify_collect_unsupported(sf.type, missing);
    for (auto& f : sf.fields) serify_collect_unsupported(f, missing);
    for (auto& v : sf.variants)
        for (auto& p : v.payload) serify_collect_unsupported(p, missing);
    for (auto& k : sf.key) serify_collect_unsupported(k, missing);
}

// Every kind in the schema this library does not implement, sorted. An unknown
// kind's parameters are not looked into, since nothing here knows their shape.
static std::vector<std::string> unsupported_kinds(const SchemaField& schema) {
    std::set<std::string> missing;
    serify_collect_unsupported(schema, missing);
    return {missing.begin(), missing.end()};
}

// The one-key object a sum, an option or an enum travels as.
static const std::pair<std::string, Json>& serify_single_tag(const Json& el) {
    if (!el.is_obj() || el.obj.size() != 1) {
        std::ostringstream os;
        json_write(os, el);
        throw std::runtime_error("expected a one-key object, got " + os.str());
    }
    return el.obj[0];
}

// Is `arm` one of enum<a,b,c>'s arms?
static bool serify_enum_has_arm(const std::string& t, const std::string& arm) {
    for (auto& a : serify_split_top_level(t.substr(5, t.size() - 6)))
        if (serify_trim(a) == arm) return true;
    return false;
}

// Split "array<T,N>" into its element type and length.
static std::pair<std::string, size_t> serify_split_array(const std::string& t) {
    std::string inner = t.substr(6, t.size() - 7);
    size_t comma = inner.rfind(',');
    if (comma == std::string::npos)
        throw std::runtime_error("array type " + t + " has no length");
    std::string elem = inner.substr(0, comma);
    while (!elem.empty() && elem.back() == ' ') elem.pop_back();
    return {elem, (size_t)std::stoul(inner.substr(comma + 1))};
}

// Element types a list may carry: every scalar, plus a nested struct.
static bool serify_is_list_elem(const std::string& e) {
    static const std::set<std::string> kElems = {
        "uint8", "uint16", "uint32", "uint64", "uint128",
        "int8", "int16", "int32", "int64", "int128",
        "float32", "float64", "bool", "string", "bytes", "int", "bits", "float16", "bfloat16",
        "struct",
    };
    return kElems.count(e) > 0;
}

// Decode / Encode - forward declarations

// Value type of a map<K,V> type string. The comma has to be found at nesting
// depth 0: a map's value may itself be parameterized (map<string, list<uint8>>),
// so scanning for the first plain comma splits the wrong one.
inline std::string map_value_type(const std::string& t) {
    size_t open = t.find('<'); // "map<" or "omap<"
    std::string inner = t.substr(open + 1, t.size() - open - 2);
    int depth=0; size_t comma=std::string::npos;
    for (size_t i=0;i<inner.size();i++) {
        if (inner[i]=='<'||inner[i]=='[') depth++;
        else if (inner[i]=='>'||inner[i]==']') depth--;
        else if (inner[i]==','&&depth==0) { comma=i; break; }
    }
    std::string v=(comma==std::string::npos)?inner:inner.substr(comma+1);
    while(!v.empty()&&v.front()==' ') v.erase(0,1);
    while(!v.empty()&&v.back()==' ') v.pop_back();
    return v;
}

static FieldMap decode_field_map(const Json& data, const std::vector<SchemaField>& schema);
static Json encode_field_map(const FieldMap& fm, const std::vector<SchemaField>& schema);

// What each ref<Name> in the bound schema stands for, from the bind message's
// definitions. The worker loop binds one schema at a time, so only the bound
// schema's definitions are ever in use.
inline std::map<std::string, SchemaField>& serify_definitions() {
    static std::map<std::string, SchemaField> defs;
    return defs;
}

// Makes defs, a bind message's definitions object, what refs resolve against.
inline void set_definitions(const Json* defs) {
    auto& d = serify_definitions();
    d.clear();
    if (defs && defs->is_obj())
        for (auto& [name, node] : defs->obj) d[name] = parse_schema_node(node, "");
}

// A node whose type is ref<Name> stands for the definition Name, under its own
// name: scratch holds it then. Any other node stands for itself.
inline const SchemaField& serify_resolve_ref(const SchemaField& sf, SchemaField& scratch) {
    if (sf.type.rfind("ref<", 0) != 0) return sf;
    auto it = serify_definitions().find(sf.type.substr(4, sf.type.size() - 5));
    if (it == serify_definitions().end())
        throw std::runtime_error(sf.type + " refers to a definition the bind message does not hold");
    scratch = it->second;
    scratch.name = sf.name;
    return scratch;
}

// list<ref<Name>> as the list of the definition's type, carrying its fields.
inline SchemaField serify_list_of_ref(const SchemaField& sf, size_t prefix) {
    SchemaField elem;
    elem.type = sf.type.substr(prefix, sf.type.size() - prefix - 1);
    SchemaField scratch;
    const SchemaField& def = serify_resolve_ref(elem, scratch);
    SchemaField lsf = sf;
    lsf.type = sf.type.substr(0, prefix) + def.type + ">";
    lsf.fields = def.fields;
    lsf.variants = def.variants;
    return lsf;
}

// The schemas of an entry's key and value, named "k" and "v".
inline std::pair<SchemaField, SchemaField> serify_entry_schemas(const SchemaField& sf) {
    SchemaField ksf = sf.key.at(0);
    ksf.name = "k";
    SchemaField vsf;
    vsf.name = "v";
    vsf.type = map_value_type(sf.type);
    vsf.fields = sf.fields;
    return {ksf, vsf};
}

// 16-bit floats. A float16 is rounded by hand, the way the Go and Rust libraries
// do it; a bfloat16 is a float32's top 16 bits.

inline uint16_t serify_half_bits(const std::string& hex) {
    auto b = from_hex(hex);
    if (b.size() != 2) throw std::runtime_error("expected 2 bytes of hex, got \"" + hex + "\"");
    return (uint16_t)(b[0] | b[1] << 8);
}

inline std::string serify_half_hex(uint16_t bits) {
    uint8_t b[2] = {(uint8_t)bits, (uint8_t)(bits >> 8)};
    return to_hex(b, 2);
}

inline uint64_t serify_round_shift(uint64_t m, unsigned s) {
    if (s > 63) return 0;
    uint64_t q = m >> s, rem = m & ((uint64_t(1) << s) - 1), half = uint64_t(1) << (s - 1);
    return rem > half || (rem == half && (q & 1)) ? q + 1 : q;
}

// f rounded to the nearest float16, ties to even; a NaN is made quiet.
inline uint16_t serify_float16_bits(float f) {
    double d = f;
    uint64_t b; memcpy(&b, &d, 8);
    uint16_t sign = (uint16_t)((b >> 63) << 15);
    int exp = (int)((b >> 52) & 0x7ff);
    uint64_t mant = b & ((uint64_t(1) << 52) - 1);
    uint16_t inf = sign | 0x7c00;
    if (exp == 0x7ff) return mant == 0 ? inf : (uint16_t)(inf | (mant >> 42) | 0x200);
    if (exp == 0) return sign;
    uint64_t m = mant | uint64_t(1) << 52;
    int e = exp - 1023 + 15;
    if (e <= 0) return (uint16_t)(sign | serify_round_shift(m, (unsigned)(42 + 1 - e)));
    uint64_t r = serify_round_shift(m, 42);
    if (r == uint64_t(1) << 11) { r >>= 1; e++; }
    return e >= 31 ? inf : (uint16_t)(sign | e << 10 | (r & 0x3ff));
}

// The value a float16 holds, exactly.
inline float serify_float16_value(uint16_t bits) {
    int e = (bits >> 10) & 0x1f, m = bits & 0x3ff;
    double x;
    if (e == 31 && m == 0) x = INFINITY;
    else if (e == 31) { uint64_t b = uint64_t(0x7ff) << 52 | uint64_t(m) << 42; memcpy(&x, &b, 8); }
    else x = e == 0 ? std::ldexp((double)m, -24) : std::ldexp((double)(m | 0x400), e - 25);
    return (float)((bits & 0x8000) ? -x : x);
}

// f rounded to the nearest bfloat16, ties to even; a NaN is made quiet.
inline uint16_t serify_bfloat16_bits(float f) {
    uint32_t bits; memcpy(&bits, &f, 4);
    if ((bits & 0x7fffffff) > 0x7f800000) return (uint16_t)((bits >> 16) | 0x0040);
    return (uint16_t)((bits + 0x7fff + ((bits >> 16) & 1)) >> 16);
}

// The value a bfloat16 holds, exactly.
inline float serify_bfloat16_value(uint16_t bits) {
    uint32_t b = uint32_t(bits) << 16;
    float f; memcpy(&f, &b, 4);
    return f;
}

// bits travel as a string of 0 and 1, and are held as the ListBool a
// list<bool> is.
inline ListBool serify_bits_from_str(const std::string& s) {
    if (s.find_first_not_of("01") != std::string::npos)
        throw std::runtime_error("bits must be a string of 0 and 1, got \"" + s + "\"");
    ListBool out;
    for (char c : s) out.push_back(c == '1');
    return out;
}

inline std::string serify_bits_to_str(const ListBool& b) {
    std::string out;
    for (bool bit : b) out.push_back(bit ? '1' : '0');
    return out;
}

static FieldMap decode_field_map(const Json& data, const std::vector<SchemaField>& schema) {
    FieldMap fm;
    for (auto& node : schema) {
        SchemaField scratch;
        const SchemaField& sf = serify_resolve_ref(node, scratch);
        auto* el = data.get(sf.name);
        if (!el) continue;
        auto& n = sf.name; auto& t = sf.type;
        if (t=="uint8")       fm.set_u8(n,(uint8_t)el->as_num());
        else if (t=="uint16") fm.set_u16(n,(uint16_t)el->as_num());
        else if (t=="uint32") fm.set_u32(n,(uint32_t)el->as_num());
        else if (t=="uint64")  fm.set_u64(n,(uint64_t)std::stoull(el->as_str()));
        else if (t=="uint128") fm.set_u128(n, serify_u128_from_str(el->as_str()));
        else if (t=="int8")  fm.set_i8(n,(int8_t)el->as_num());
        else if (t=="int16") fm.set_i16(n,(int16_t)el->as_num());
        else if (t=="int32") fm.set_i32(n,(int32_t)el->as_num());
        else if (t=="int64")  fm.set_i64(n,(int64_t)std::stoll(el->as_str()));
        else if (t=="int128") fm.set_i128(n, serify_i128_from_str(el->as_str()));
        else if (t=="float32") {
            auto b=from_hex(el->as_str()); uint32_t bits; memcpy(&bits,b.data(),4);
            float f; memcpy(&f,&bits,4); fm.set_f32(n,f);
        }
        else if (t=="float64") {
            auto b=from_hex(el->as_str()); uint64_t bits; memcpy(&bits,b.data(),8);
            double d; memcpy(&d,&bits,8); fm.set_f64(n,d);
        }
        // float16 and bfloat16 are held as the float that holds every value of
        // either exactly.
        else if (t=="float16")  fm.set_f32(n, serify_float16_value(serify_half_bits(el->as_str())));
        else if (t=="bfloat16") fm.set_f32(n, serify_bfloat16_value(serify_half_bits(el->as_str())));
        else if (t=="bool")   fm.set_bool(n,el->as_bool());
        else if (t=="string") fm.set_string(n,el->as_str());
        else if (t=="bytes")  fm.set_bytes(n,from_hex(el->as_str()));
        else if (t=="int")    fm.set_raw(n, Int::parse(el->as_str()));
        else if (t=="bits")   fm.set_raw(n, serify_bits_from_str(el->as_str()));
        else if (t=="struct") {
            fm.set_struct(n, std::make_shared<FieldMap>(decode_field_map(*el, sf.fields)));
        }
        else if (t.rfind("list<ref<",0)==0) {
            Json holder = Json::obj_();
            holder.set(n, *el);
            FieldMap tmp = decode_field_map(holder, std::vector<SchemaField>{serify_list_of_ref(sf, 5)});
            fm.set_raw(n, tmp.raw().at(n));
        }
        // Held as the list it travels as; the order is the runner's to ignore.
        else if (t.rfind("set<",0)==0 || t.rfind("bag<",0)==0) {
            SchemaField lsf = sf; lsf.type = "list<" + t.substr(4);
            Json holder = Json::obj_();
            holder.set(n, *el);
            FieldMap tmp = decode_field_map(holder, std::vector<SchemaField>{lsf});
            fm.set_raw(n, tmp.raw().at(n));
        }
        else if (!sf.key.empty()) {
            auto [ksf, vsf] = serify_entry_schemas(sf);
            auto entries = std::make_shared<Entries>();
            for (auto& pair : el->arr) {
                if (!pair.is_arr() || pair.arr.size() != 2)
                    throw std::runtime_error("an entry is a [key, value] pair");
                Json holder = Json::obj_();
                holder.set("k", pair.arr[0]);
                holder.set("v", pair.arr[1]);
                FieldMap tmp = decode_field_map(holder, std::vector<SchemaField>{ksf, vsf});
                entries->items.emplace_back(tmp.raw().at("k"), tmp.raw().at("v"));
            }
            fm.set_raw(n, entries);
        }
        else if (t.rfind("list<",0)==0) {
            // Every element is decoded through this same function, as a one-field
            // record, so a list supports exactly the element types a bare field
            // does.
            std::string elem = t.substr(5, t.size()-6);
            if (!serify_is_list_elem(elem))
                throw std::runtime_error("unsupported list element type \"" + elem + "\"");

            if (elem=="struct") {
                ListStruct v;
                for (auto& item:el->arr)
                    v.push_back(std::make_shared<FieldMap>(decode_field_map(item, sf.fields)));
                fm.set_list_struct(n,v);
            } else {
                SchemaField esf; esf.name = "e"; esf.type = elem; esf.fields = sf.fields;
                std::vector<SchemaField> eschema{esf};
                std::vector<FieldValue> vals;
                vals.reserve(el->arr.size());
                for (auto& item : el->arr) {
                    Json holder = Json::obj_();
                    holder.set("e", item);
                    FieldMap tmp = decode_field_map(holder, eschema);
                    vals.push_back(tmp.raw().at("e"));
                }
                // Pack the decoded elements into the vector for this element type.
                #define SERIFY_PACK_LIST(LIST_T, SCALAR_T)                       \
                    { LIST_T out; out.reserve(vals.size());                      \
                      for (auto& fv : vals) out.push_back(std::get<SCALAR_T>(fv)); \
                      fm.set<LIST_T>(n, std::move(out)); }
                if      (elem=="uint8")   SERIFY_PACK_LIST(ListU8,   uint8_t)
                else if (elem=="uint16")  SERIFY_PACK_LIST(ListU16,  uint16_t)
                else if (elem=="uint32")  SERIFY_PACK_LIST(ListU32,  uint32_t)
                else if (elem=="uint64")  SERIFY_PACK_LIST(ListU64,  uint64_t)
                else if (elem=="uint128") SERIFY_PACK_LIST(ListU128, u128)
                else if (elem=="int8")    SERIFY_PACK_LIST(ListI8,   int8_t)
                else if (elem=="int16")   SERIFY_PACK_LIST(ListI16,  int16_t)
                else if (elem=="int32")   SERIFY_PACK_LIST(ListI32,  int32_t)
                else if (elem=="int64")   SERIFY_PACK_LIST(ListI64,  int64_t)
                else if (elem=="int128")  SERIFY_PACK_LIST(ListI128, i128)
                else if (elem=="float32" || elem=="float16" || elem=="bfloat16") SERIFY_PACK_LIST(ListF32, float)
                else if (elem=="float64") SERIFY_PACK_LIST(ListF64,  double)
                else if (elem=="bool")    SERIFY_PACK_LIST(ListBool, bool)
                else if (elem=="string")  SERIFY_PACK_LIST(ListString, std::string)
                else if (elem=="bytes")   SERIFY_PACK_LIST(ListBytes, Bytes)
                else if (elem=="int")     SERIFY_PACK_LIST(ListInt, Int)
                else if (elem=="bits")    SERIFY_PACK_LIST(ListBits, ListBool)
                #undef SERIFY_PACK_LIST
            }
        }
        else if (t.rfind("optional<",0)==0) {
            // string and struct have their own std::optional alternatives; every
            // other element type decodes through the scalar path and carries a
            // null as std::monostate.
            std::string elem = t.substr(9, t.size()-10);
            auto& [tag, payload] = serify_single_tag(*el);
            if (tag != "none" && tag != "some")
                throw std::runtime_error("an option is none or some, not \"" + tag + "\"");
            if (tag == "none" && !payload.is_null())
                throw std::runtime_error("option none carries a value, not null");
            el = &payload;
            if (tag == "none") {
                if (elem=="string") fm.set_optional_string(n,std::nullopt);
                else if (elem=="struct") fm.set_optional_struct(n,std::nullopt);
                else fm.set_raw(n, std::monostate{});
            } else if (elem.rfind("optional<",0)==0) {
                SchemaField isf; isf.name = n; isf.type = elem; isf.fields = sf.fields;
                Json holder = Json::obj_();
                holder.set(n, *el);
                FieldMap tmp = decode_field_map(holder, std::vector<SchemaField>{isf});
                fm.set_raw(n, std::make_shared<Some>(Some{tmp.raw().at(n)}));
            } else if (elem=="string") {
                fm.set_optional_string(n,el->as_str());
            } else if (elem=="struct") {
                fm.set_optional_struct(n,std::make_shared<FieldMap>(decode_field_map(*el,sf.fields)));
            } else {
                SchemaField isf; isf.name = n; isf.type = elem; isf.fields = sf.fields;
                Json holder = Json::obj_();
                holder.set(n, *el);
                FieldMap tmp = decode_field_map(holder, std::vector<SchemaField>{isf});
                fm.set_raw(n, tmp.raw().at(n));
            }
        }
        else if (t.rfind("array<",0)==0) {
            // An array<T,N> is a list whose length the schema fixes, so it shares
            // the list branch outright and adds only the length check.
            auto [elem, want] = serify_split_array(t);
            if (el->arr.size() != want)
                throw std::runtime_error("array " + n + ": expected " + std::to_string(want) +
                                         " elements, got " + std::to_string(el->arr.size()));
            SchemaField lsf; lsf.name = n; lsf.type = "list<" + elem + ">"; lsf.fields = sf.fields;
            Json holder = Json::obj_();
            holder.set(n, *el);
            FieldMap tmp = decode_field_map(holder, std::vector<SchemaField>{lsf});
            fm.set_raw(n, tmp.raw().at(n));
        }
        // enum<a,b,c>: {arm: null}, like a sum's unit arm, held as the arm's
        // name.
        else if (t.rfind("enum<",0)==0) {
            auto& [arm, payload] = serify_single_tag(*el);
            if (!payload.is_null())
                throw std::runtime_error("enum arm \"" + arm + "\" carries a value, not null");
            if (!serify_enum_has_arm(t, arm))
                throw std::runtime_error("\"" + arm + "\" is not an arm of " + t);
            fm.set_string(n, arm);
        }
        // sum<a, b: T>: {tag: payload} on the wire (payload null for a unit
        // variant). The payload is decoded through the variant's own schema by
        // re-entering this function with a one-field schema.
        else if (t.rfind("sum<",0)==0) {
            auto& [tag, arm_payload] = serify_single_tag(*el);
            auto& sv  = sf.find_variant(tag);
            if (sv.payload.empty()) {
                if (!arm_payload.is_null())
                    throw std::runtime_error("variant \"" + tag + "\" carries nothing, got a value");
                fm.set_variant(n, tag);
            }
            else {
                auto& psf = sv.payload[0];
                Json wrapper = Json::obj_();
                wrapper.set(psf.name, arm_payload);
                FieldMap tmp = decode_field_map(wrapper, sv.payload);
                if (tmp.has_variant(psf.name))
                    fm.set_variant(n, tag, FieldValue(std::make_shared<Variant>(tmp.get_variant(psf.name))));
                else if (!tmp.raw().count(psf.name))
                    throw std::runtime_error("variant \"" + tag +
                                             "\": unsupported payload type " + psf.type);
                else
                    fm.set_variant(n, tag, tmp.raw().at(psf.name));
            }
        }
        else if (t.rfind("map<",0)==0) {
            std::string valType = map_value_type(t);

            MapStore m;
            for (auto& kv : el->obj) {
                if (valType=="string") m[kv.first]=kv.second.as_str();
                else if (valType=="uint32"||valType=="uint16"||valType=="uint8") m[kv.first]=(uint32_t)kv.second.as_num();
                else if (valType=="uint64")  m[kv.first]=(uint64_t)std::stoull(kv.second.as_str());
                else if (valType=="uint128") m[kv.first]=serify_u128_from_str(kv.second.as_str());
                else if (valType=="int32"||valType=="int16"||valType=="int8") m[kv.first]=(int32_t)kv.second.as_num();
                else if (valType=="int64")  m[kv.first]=(int64_t)std::stoll(kv.second.as_str());
                else if (valType=="int128") m[kv.first]=serify_i128_from_str(kv.second.as_str());
                else if (valType=="float32") {
                    auto b=from_hex(kv.second.as_str()); uint32_t bits; memcpy(&bits,b.data(),4);
                    float f; memcpy(&f,&bits,4); m[kv.first]=f;
                }
                else if (valType=="float64") {
                    auto b=from_hex(kv.second.as_str()); uint64_t bits; memcpy(&bits,b.data(),8);
                    double d; memcpy(&d,&bits,8); m[kv.first]=d;
                }
                else if (valType=="float16") m[kv.first]=serify_float16_value(serify_half_bits(kv.second.as_str()));
                else if (valType=="bfloat16") m[kv.first]=serify_bfloat16_value(serify_half_bits(kv.second.as_str()));
                else if (valType=="bool") m[kv.first]=kv.second.as_bool();
                else if (valType=="bytes") m[kv.first]=from_hex(kv.second.as_str());
                else if (valType=="int") m[kv.first]=Int::parse(kv.second.as_str());
                else if (valType=="bits") m[kv.first]=serify_bits_from_str(kv.second.as_str());
                else if (valType=="struct")
                    m[kv.first]=std::make_shared<FieldMap>(decode_field_map(kv.second,sf.fields));
                else m[kv.first]=kv.second.as_str();
            }
            fm.set_map(n,std::move(m));
        }
        // Falling off the chain would leave the field absent from the FieldMap,
        // surfacing far downstream as a missing value.
        else throw std::runtime_error("unknown type \"" + t + "\"");
    }
    return fm;
}

static Json encode_field_map(const FieldMap& fm, const std::vector<SchemaField>& schema) {
    auto out = Json::obj_();
    for (auto& node : schema) {
        SchemaField scratch;
        const SchemaField& sf = serify_resolve_ref(node, scratch);
        if (!fm.has(sf.name)) continue;
        auto& n=sf.name; auto& t=sf.type;
        // sum values live in a separate container. Inverse of the decode
        // branch: a Variant becomes {tag: payload}.
        if (t.rfind("sum<",0)==0) {
            auto& var = fm.get_variant(n);
            auto& sv  = sf.find_variant(var.tag);
            auto obj  = Json::obj_();
            if (sv.payload.empty() || var.is_unit()) obj.set(var.tag, Json::null_());
            else {
                auto& psf = sv.payload[0];
                FieldMap tmp;
                if (auto* inner = std::get_if<VariantPtr>(var.value.get())) {
                    if ((*inner)->is_unit()) tmp.set_variant(psf.name, (*inner)->tag);
                    else tmp.set_variant(psf.name, (*inner)->tag, *(*inner)->value);
                } else {
                    tmp.set(psf.name, *var.value);
                }
                obj.set(var.tag, *encode_field_map(tmp, sv.payload).get(psf.name));
            }
            out.set(n, obj);
            continue;
        }
        if (!sf.key.empty()) {
            auto [ksf, vsf] = serify_entry_schemas(sf);
            auto arr = Json::arr_();
            for (auto& [k, x] : std::get<EntriesPtr>(fm.raw().at(n))->items) {
                FieldMap tmp; tmp.set_raw("k", k); tmp.set_raw("v", x);
                Json one = encode_field_map(tmp, std::vector<SchemaField>{ksf, vsf});
                auto pair = Json::arr_();
                pair.push(*one.get("k"));
                pair.push(*one.get("v"));
                arr.push(pair);
            }
            out.set(n, arr);
            continue;
        }
        if (t.rfind("list<ref<",0)==0) {
            SchemaField lsf = serify_list_of_ref(sf, 5);
            FieldMap tmp; tmp.set_raw(n, fm.raw().at(n));
            out.set(n, *encode_field_map(tmp, std::vector<SchemaField>{lsf}).get(n));
            continue;
        }
        if (t.rfind("set<",0)==0 || t.rfind("bag<",0)==0) {
            SchemaField lsf = sf; lsf.type = "list<" + t.substr(4);
            FieldMap tmp; tmp.set_raw(n, fm.raw().at(n));
            out.set(n, *encode_field_map(tmp, std::vector<SchemaField>{lsf}).get(n));
            continue;
        }
        // Map fields live in a separate container.
        if (t.rfind("map<",0)==0) {
            auto& m = fm.maps().at(n);
            std::string valType = map_value_type(t);

            auto obj=Json::obj_();
            for (auto& [mk,mv] : m) {
                if (valType=="string") obj.set(mk,Json::str_(std::get<std::string>(mv)));
                else if (valType=="uint32"||valType=="uint16"||valType=="uint8") obj.set(mk,Json::num_(std::get<uint32_t>(mv)));
                else if (valType=="uint64")  obj.set(mk,Json::str_(std::to_string(std::get<uint64_t>(mv))));
                else if (valType=="uint128") obj.set(mk,Json::str_(serify_u128_to_str(std::get<u128>(mv))));
                else if (valType=="int32"||valType=="int16"||valType=="int8") obj.set(mk,Json::num_(std::get<int32_t>(mv)));
                else if (valType=="int64")  obj.set(mk,Json::str_(std::to_string(std::get<int64_t>(mv))));
                else if (valType=="int128") obj.set(mk,Json::str_(serify_i128_to_str(std::get<i128>(mv))));
                else if (valType=="float32") {
                    float f=std::get<float>(mv); uint32_t bits; memcpy(&bits,&f,4);
                    uint8_t b[4]; for(int i=0;i<4;i++) b[i]=(bits>>(i*8))&0xff;
                    obj.set(mk,Json::str_(to_hex(b,4)));
                }
                else if (valType=="float64") {
                    double d=std::get<double>(mv); uint64_t bits; memcpy(&bits,&d,8);
                    uint8_t b[8]; for(int i=0;i<8;i++) b[i]=(bits>>(i*8))&0xff;
                    obj.set(mk,Json::str_(to_hex(b,8)));
                }
                else if (valType=="float16") obj.set(mk,Json::str_(serify_half_hex(serify_float16_bits(std::get<float>(mv)))));
                else if (valType=="bfloat16") obj.set(mk,Json::str_(serify_half_hex(serify_bfloat16_bits(std::get<float>(mv)))));
                else if (valType=="bool") obj.set(mk,Json::bool_(std::get<bool>(mv)));
                else if (valType=="bytes") {
                    auto& bv=std::get<Bytes>(mv);
                    obj.set(mk,Json::str_(to_hex(bv.data(),bv.size())));
                }
                else if (valType=="int") obj.set(mk,Json::str_(std::get<Int>(mv).to_string()));
                else if (valType=="bits") obj.set(mk,Json::str_(serify_bits_to_str(std::get<ListBool>(mv))));
                else if (valType=="struct") {
                    auto& sp=std::get<StructPtr>(mv);
                    obj.set(mk, sp ? encode_field_map(*sp, sf.fields) : Json::null_());
                }
                else obj.set(mk,Json::str_(std::get<std::string>(mv)));
            }
            out.set(n,obj);
            continue;
        }

        auto& v=fm.raw().at(n);
        if (t.rfind("enum<",0)==0) {
            auto obj = Json::obj_();
            obj.set(std::get<std::string>(v), Json::null_());
            out.set(n, obj);
        }
        else if (t=="uint8")  out.set(n,Json::num_(std::get<uint8_t>(v)));
        else if (t=="uint16") out.set(n,Json::num_(std::get<uint16_t>(v)));
        else if (t=="uint32") out.set(n,Json::num_(std::get<uint32_t>(v)));
        else if (t=="uint64")  out.set(n,Json::str_(std::to_string(std::get<uint64_t>(v))));
        else if (t=="uint128") out.set(n,Json::str_(serify_u128_to_str(std::get<u128>(v))));
        else if (t=="int8")  out.set(n,Json::num_(std::get<int8_t>(v)));
        else if (t=="int16") out.set(n,Json::num_(std::get<int16_t>(v)));
        else if (t=="int32") out.set(n,Json::num_(std::get<int32_t>(v)));
        else if (t=="int64")  out.set(n,Json::str_(std::to_string(std::get<int64_t>(v))));
        else if (t=="int128") out.set(n,Json::str_(serify_i128_to_str(std::get<i128>(v))));
        else if (t=="float32") {
            float f=std::get<float>(v); uint32_t bits; memcpy(&bits,&f,4);
            uint8_t b[4]; for(int i=0;i<4;i++) b[i]=(bits>>(i*8))&0xff;
            out.set(n,Json::str_(to_hex(b,4)));
        }
        else if (t=="float64") {
            double d=std::get<double>(v); uint64_t bits; memcpy(&bits,&d,8);
            uint8_t b[8]; for(int i=0;i<8;i++) b[i]=(bits>>(i*8))&0xff;
            out.set(n,Json::str_(to_hex(b,8)));
        }
        else if (t=="float16")  out.set(n,Json::str_(serify_half_hex(serify_float16_bits(std::get<float>(v)))));
        else if (t=="bfloat16") out.set(n,Json::str_(serify_half_hex(serify_bfloat16_bits(std::get<float>(v)))));
        else if (t=="bool")   out.set(n,Json::bool_(std::get<bool>(v)));
        else if (t=="string") out.set(n,Json::str_(std::get<std::string>(v)));
        else if (t=="bytes") {
            auto& bv=std::get<Bytes>(v);
            out.set(n,Json::str_(to_hex(bv.data(),bv.size())));
        }
        else if (t=="int")  out.set(n,Json::str_(std::get<Int>(v).to_string()));
        else if (t=="bits") out.set(n,Json::str_(serify_bits_to_str(std::get<ListBool>(v))));
        else if (t=="struct") {
            auto& sp=std::get<StructPtr>(v);
            out.set(n, sp ? encode_field_map(*sp, sf.fields) : Json::null_());
        }
        else if (t.rfind("list<",0)==0) {
            // Inverse of the decode branch: every element goes back out through
            // encode_field_map as a one-field record, so the two directions
            // cannot cover different element types.
            std::string elem = t.substr(5, t.size()-6);
            if (!serify_is_list_elem(elem))
                throw std::runtime_error("unsupported list element type \"" + elem + "\"");

            Json arr = Json::arr_();
            if (elem=="struct") {
                for (auto& sp:std::get<ListStruct>(v))
                    arr.push(sp ? encode_field_map(*sp, sf.fields) : Json::null_());
            } else {
                SchemaField esf; esf.name = "e"; esf.type = elem; esf.fields = sf.fields;
                std::vector<SchemaField> eschema{esf};
                // Unpack the typed vector back into per-element FieldValues.
                std::vector<FieldValue> vals;
                #define SERIFY_UNPACK_LIST(LIST_T)                                \
                    { auto& xs = std::get<LIST_T>(v);                             \
                      vals.reserve(xs.size());                                    \
                      for (auto x : xs) vals.push_back(FieldValue(x)); }
                if      (elem=="uint8")   SERIFY_UNPACK_LIST(ListU8)
                else if (elem=="uint16")  SERIFY_UNPACK_LIST(ListU16)
                else if (elem=="uint32")  SERIFY_UNPACK_LIST(ListU32)
                else if (elem=="uint64")  SERIFY_UNPACK_LIST(ListU64)
                else if (elem=="uint128") SERIFY_UNPACK_LIST(ListU128)
                else if (elem=="int8")    SERIFY_UNPACK_LIST(ListI8)
                else if (elem=="int16")   SERIFY_UNPACK_LIST(ListI16)
                else if (elem=="int32")   SERIFY_UNPACK_LIST(ListI32)
                else if (elem=="int64")   SERIFY_UNPACK_LIST(ListI64)
                else if (elem=="int128")  SERIFY_UNPACK_LIST(ListI128)
                else if (elem=="float32" || elem=="float16" || elem=="bfloat16") SERIFY_UNPACK_LIST(ListF32)
                else if (elem=="float64") SERIFY_UNPACK_LIST(ListF64)
                else if (elem=="bool")    SERIFY_UNPACK_LIST(ListBool)
                #undef SERIFY_UNPACK_LIST
                else if (elem=="string") {
                    auto& xs = std::get<ListString>(v);
                    vals.reserve(xs.size());
                    for (auto& x : xs) vals.push_back(FieldValue(x));
                } else if (elem=="bytes") {
                    auto& xs = std::get<ListBytes>(v);
                    vals.reserve(xs.size());
                    for (auto& x : xs) vals.push_back(FieldValue(x));
                } else if (elem=="int") {
                    for (auto& x : std::get<ListInt>(v)) vals.push_back(FieldValue(x));
                } else if (elem=="bits") {
                    for (auto& x : std::get<ListBits>(v)) vals.push_back(FieldValue(ListBool(x)));
                }
                for (auto& fv : vals) {
                    FieldMap tmp; tmp.set_raw("e", fv);
                    Json one = encode_field_map(tmp, eschema);
                    if (auto* got = one.get("e")) arr.push(*got);
                }
            }
            out.set(n,arr);
        }
        else if (t.rfind("optional<",0)==0) {
            std::string elem = t.substr(9, t.size()-10);
            auto none = Json::obj_();
            none.set("none", Json::null_());
            auto some = [](Json x) { auto o = Json::obj_(); o.set("some", std::move(x)); return o; };
            if (elem=="string") {
                auto& opt=std::get<std::optional<std::string>>(v);
                out.set(n, opt ? some(Json::str_(*opt)) : none);
            } else if (elem=="struct") {
                auto& opt=std::get<std::optional<StructPtr>>(v);
                if (!opt || !*opt) out.set(n, none);
                else out.set(n, some(encode_field_map(**opt, sf.fields)));
            } else if (std::holds_alternative<std::monostate>(v)) {
                out.set(n, none);
            } else if (elem.rfind("optional<",0)==0) {
                SchemaField isf; isf.name = n; isf.type = elem; isf.fields = sf.fields;
                FieldMap tmp; tmp.set_raw(n, std::get<SomePtr>(v)->value);
                Json one = encode_field_map(tmp, std::vector<SchemaField>{isf});
                out.set(n, some(*one.get(n)));
            } else {
                SchemaField isf; isf.name = n; isf.type = elem; isf.fields = sf.fields;
                FieldMap tmp; tmp.set_raw(n, v);
                Json one = encode_field_map(tmp, std::vector<SchemaField>{isf});
                out.set(n, some(*one.get(n)));
            }
        }
        else if (t.rfind("array<",0)==0) {
            auto [elem, _want] = serify_split_array(t);
            SchemaField lsf; lsf.name = n; lsf.type = "list<" + elem + ">"; lsf.fields = sf.fields;
            FieldMap tmp; tmp.set_raw(n, v);
            Json one = encode_field_map(tmp, std::vector<SchemaField>{lsf});
            if (auto* got = one.get(n)) out.set(n, *got);
        }
        // Mirror of the decode chain: emitting nothing for an unrecognised type
        // drops the field from the response with nothing reported.
        else throw std::runtime_error("unknown type \"" + t + "\"");
    }
    return out;
}

// run()

// The protocol revision this library speaks. The runner requires an exact
// match and refuses to start a worker reporting anything else.
static const int PROTOCOL_VERSION = 3;

// Audit helpers. They live in `detail`, not `serify`: detect_zero_copy_cpp
// mutates its buffer argument in place with no synchronization, which is safe
// only because the NDJSON loop that calls it is strictly sequential.
namespace detail {

// in_variant marks a snapshot taken from a sum payload rather than a plain
// bytes field, so the comparison knows where to read the current value from.
struct ByteSnap { FieldMap* fm; std::string key; Bytes orig; bool in_variant = false; };

inline void collect_byte_snaps(FieldMap& fm, std::vector<ByteSnap>& snaps) {
    for (auto& [k, v] : fm.raw()) {
        if (auto* b = std::get_if<Bytes>(&v)) {
            snaps.push_back({&fm, k, *b});
        } else if (auto* sp = std::get_if<StructPtr>(&v)) {
            collect_byte_snaps(**sp, snaps);
        } else if (auto* ls = std::get_if<ListStruct>(&v)) {
            for (auto& item : *ls) collect_byte_snaps(*item, snaps);
        } else if (auto* os = std::get_if<std::optional<StructPtr>>(&v)) {
            if (*os) collect_byte_snaps(***os, snaps);
        }
    }
    // Also walk map fields (stored separately).
    for (auto& [mk, m] : fm.maps()) {
        for (auto& [k, mv] : m) {
            if (auto* nested = std::get_if<StructPtr>(&mv))
                collect_byte_snaps(**nested, snaps);
        }
    }
    // …and sum fields, likewise stored separately. The variant itself cannot
    // alias, but its payload can: snapshot the payload so a zero-copy variant
    // shows up as a change.
    for (auto& [k, var] : fm.variants()) {
        if (!var.value) continue;
        if (auto* b = std::get_if<Bytes>(var.value.get())) {
            snaps.push_back({&fm, k, *b, /*in_variant=*/true});
        } else if (auto* sp = std::get_if<StructPtr>(var.value.get())) {
            collect_byte_snaps(**sp, snaps);
        }
    }
}

inline std::vector<std::string> dict_diffs(const Json& before, const Json& after) {
    std::vector<std::string> diffs;
    std::set<std::string> keys;
    if (before.is_obj()) for (auto& [k,_] : before.obj) keys.insert(k);
    if (after.is_obj())  for (auto& [k,_] : after.obj) keys.insert(k);
    for (auto& k : keys) {
        auto* bv = before.get(k);
        auto* av = after.get(k);
        // Compare via JSON serialisation.
        std::ostringstream bs, as;
        if (bv) json_write(bs, *bv);
        if (av) json_write(as, *av);
        if (bs.str() != as.str()) diffs.push_back(k);
    }
    return diffs;
}

inline std::vector<std::string> detect_zero_copy_cpp(FieldMap& fm, std::vector<uint8_t>& buf) {
    if (buf.empty()) return {};
    std::vector<ByteSnap> snaps;
    collect_byte_snaps(fm, snaps);
    for (auto& b : buf) b ^= 0xFF;
    std::vector<std::string> aliased;
    for (auto& s : snaps) {
        const Bytes* v = nullptr;
        if (s.in_variant) {
            auto& var = s.fm->get_variant(s.key);
            if (var.value) v = std::get_if<Bytes>(var.value.get());
        } else {
            v = std::get_if<Bytes>(&s.fm->raw().at(s.key));
        }
        if (v && *v != s.orig) aliased.push_back(s.key);
    }
    for (auto& s : snaps) {
        if (s.in_variant) {
            s.fm->set_variant(s.key, s.fm->get_variant(s.key).tag, s.orig);
        } else {
            s.fm->set_bytes(s.key, s.orig);
        }
    }
    return aliased;
}

} // namespace detail

// One (serialize, deserialize) pair for a single format.
using SerFn   = std::function<std::vector<uint8_t>(const FieldMap&)>;
using DeserFn = std::function<FieldMap(const std::vector<uint8_t>&)>;
// Lets --audit read the model a call actually used, rather than the caller's
// FieldMap the worker never touched. A model with a view-typed field
// (std::string_view, BytesView) can alias the input or the returned buffer, so
// both directions keep the model.
struct ModelAuditHook {
    // The model's state on entry — the mutation check's baseline.
    std::shared_ptr<FieldMap> before;
    // The serialize model's current state; empty before the first call.
    std::function<FieldMap()> probe;
    // The deserialize model's current state; empty before the first call.
    std::function<FieldMap()> deser_probe;
};

// For a sum or an enum under test, which has no FieldMap: the value itself, an
// enum's arm as a unit variant.
using VariantSerFn   = std::function<std::vector<uint8_t>(const Variant&)>;
using VariantDeserFn = std::function<Variant(const std::vector<uint8_t>&)>;

struct FormatPair {
    SerFn serialize;
    DeserFn deserialize;
    std::shared_ptr<ModelAuditHook> model_audit;
    VariantSerFn serialize_variant;
    VariantDeserFn deserialize_variant;
};

namespace detail {

// The key a sum or an enum under test is held under inside the run loop, which
// works on FieldMaps: it names the value in an audit finding, where there are
// no fields to name.
inline const std::string kRoot = "(root)";

// The type under test as the field list the FieldMap functions take: a
// record's fields, or a sum or an enum as the one field kRoot.
inline std::vector<SchemaField> root_fields(SchemaField root) {
    if (root.type == "struct") return root.fields;
    root.name = kRoot;
    return {root};
}

// Decodes a value of the type under test into the FieldMap the run loop holds.
inline FieldMap decode_root(const SchemaField& root, const Json& data) {
    if (root.type == "struct") return decode_field_map(data, root.fields);
    Json holder = Json::obj_();
    holder.set(kRoot, data);
    return decode_field_map(holder, root_fields(root));
}

// The inverse of decode_root.
inline Json encode_root(const SchemaField& root, const FieldMap& fm) {
    if (root.type == "struct") return encode_field_map(fm, root.fields);
    return *encode_field_map(fm, root_fields(root)).get(kRoot);
}

// The run loop's functions for a sum or an enum under test: the FormatPair's
// Variant functions, adapted to the FieldMap holding the value under kRoot.
inline std::pair<SerFn, DeserFn> variant_functions(const FormatPair& pair, const SchemaField& root) {
    bool is_enum = root.type.rfind("enum<", 0) == 0;
    auto missing = [&root](const char* dir) {
        return std::runtime_error(std::string("the type under test is ") + root.type + ", not a record: its " +
                                  dir + " is registered with " + dir + "_variant, which this format lacks");
    };
    SerFn ser = [f = pair.serialize_variant, is_enum, missing](const FieldMap& fm) {
        if (!f) throw missing("serialize");
        return f(is_enum ? Variant{fm.get_string(kRoot), nullptr} : fm.get_variant(kRoot));
    };
    DeserFn deser = [f = pair.deserialize_variant, is_enum, missing](const std::vector<uint8_t>& data) {
        if (!f) throw missing("deserialize");
        Variant v = f(data);
        FieldMap fm;
        if (is_enum) {
            if (!v.is_unit()) throw std::runtime_error("enum arm \"" + v.tag + "\" carries a payload");
            fm.set_string(kRoot, v.tag);
        } else if (v.is_unit()) {
            fm.set_variant(kRoot, v.tag);
        } else {
            fm.set_variant(kRoot, v.tag, *v.value);
        }
        return fm;
    };
    return {ser, deser};
}

} // namespace detail
// type name -> format name -> pair
using SuiteMap = std::map<std::string, std::map<std::string, FormatPair>>;

// One format whose functions speak the model M rather than a FieldMap: serify
// converts around them, using the SERIFY_TO / SERIFY_FROM binding on M.
//
//     suite["ledger"]["binary"] = model_format<LedgerEntry>(ledger_marshal,
//                                                           ledger_unmarshal);
//
// Assigning a plain FormatPair is the other path, for a type with no natural
// struct — the audit fixtures mutate a FieldMap on purpose.
//
// The conversion is baked in at registration, not resolved when the runner
// binds, so a model whose binding does not compile is a compile error at the
// registration site rather than a (type, format) that silently reports SKIPPED.
template <typename M, typename Ser, typename Deser>
FormatPair model_format(Ser serialize, Deser deserialize) {
    auto hook = std::make_shared<ModelAuditHook>();
    return FormatPair{
        [serialize, hook](const FieldMap& fm) {
            auto m = std::make_shared<M>(from_field_map_of(fm, static_cast<const M*>(nullptr)));
            hook->before = std::make_shared<FieldMap>(to_field_map(*m));
            auto out = serialize(*m);
            hook->probe = [m]() { return to_field_map(*m); };
            return out;
        },
        [deserialize, hook](const std::vector<uint8_t>& data) {
            auto m = std::make_shared<M>(deserialize(data));
            hook->deser_probe = [m]() { return to_field_map(*m); };
            return to_field_map(*m);
        },
        hook,
    };
}

// Serialize-only: the runner reports this format's deserialize direction as
// unsupported rather than skipping the type.
template <typename M, typename Ser>
FormatPair model_format(Ser serialize) {
    auto hook = std::make_shared<ModelAuditHook>();
    return FormatPair{
        [serialize, hook](const FieldMap& fm) {
            auto m = std::make_shared<M>(from_field_map_of(fm, static_cast<const M*>(nullptr)));
            hook->before = std::make_shared<FieldMap>(to_field_map(*m));
            auto out = serialize(*m);
            hook->probe = [m]() { return to_field_map(*m); };
            return out;
        },
        nullptr,
        hook,
    };
}

// Multi-type worker. A (type, format) that is not registered is reported to the
// runner as SKIPPED rather than failing the run.
inline void run_suite(const SuiteMap& suite);

// Single-type worker: handles whatever type/format the runner asks for.
template<typename Ser, typename Deser>
void run(Ser serialize, Deser deserialize) {
    SuiteMap suite;
    suite["*"]["*"] = FormatPair{SerFn(serialize), DeserFn(deserialize)};
    run_suite(suite);
}

inline void run_suite(const SuiteMap& suite) {
    SerFn serialize;
    DeserFn deserialize;
    std::shared_ptr<ModelAuditHook> model_audit;
    SchemaField root;
    // root as the run loop holds it: see detail::root_fields.
    std::vector<SchemaField> schema;
    bool audit_enabled = false;
    std::string line;

    const char* addr = std::getenv(detail::addr_env);
    const char* token = std::getenv(detail::token_env);
    if (!addr || !*addr || !token || !*token)
        throw std::runtime_error(std::string(detail::addr_env) + " and " + detail::token_env +
                                 " are not set: a worker runs under the serify runner, which sets them");
    detail::SocketBuf conn(detail::connect_to_runner(addr));
    std::istream requests(&conn);
    std::ostream responses(&conn);
    responses << token << '\n' << std::flush;

    auto emit_err = [&](const std::string& id, const std::string& op,
                        const std::string& status, const std::string& err){
        auto j=Json::obj_();
        j.set("id",Json::str_(id)); j.set("op",Json::str_(op));
        j.set("status",Json::str_(status)); j.set("error",Json::str_(err));
        emit(responses, j);
    };

    // Helper to conditionally set an audit sub-object on a response.
    auto set_audit = [](Json& r, const Json& audit) {
        if (audit.is_obj() && !audit.obj.empty()) r.set("audit", audit);
    };

    while (std::getline(requests, line)) {
        if (!line.empty() && line.back()=='\r') line.pop_back();
        if (line.empty()) continue;

        Json msg = Json::null_();
        try {
            msg = parse_json(line);
        } catch (const std::exception& e) {
            // Answered rather than dropped: the runner would otherwise wait
            // out its timeout.
            emit_err("", "", "ERROR", std::string("malformed request: ") + e.what());
            continue;
        }
        auto* op_el = msg.get("op");
        std::string op = op_el ? op_el->as_str() : "";
        std::string id;
        if (auto* el = msg.get("id")) id = el->as_str();

        if (op == "ping") {
            auto r = Json::obj_();
            r.set("op", Json::str_("ping"));
            r.set("status", Json::str_("OK"));
            r.set("protocol_version", Json::num_(PROTOCOL_VERSION));
            r.set("domains", Json::obj_()); // a C++ value holds every value of every type
            emit(responses, r);
        }
        else if (op == "bind") {
            auto* schema_el = msg.get("schema");
            if (!schema_el) throw std::runtime_error("bind has no schema");
            root = parse_schema_node(*schema_el, "");
            set_definitions(msg.get("definitions"));
            schema = detail::root_fields(root);
            if (auto* a = msg.get("audit")) audit_enabled = a->as_bool();

            std::string type_name, format_name;
            if (auto* t = msg.get("type"))   type_name   = t->as_str();
            if (auto* f = msg.get("format")) format_name = f->as_str();

            const FormatPair* pair = nullptr;
            auto ti = suite.find(type_name);
            if (ti == suite.end()) ti = suite.find("*");
            if (ti != suite.end()) {
                auto fi = ti->second.find(format_name);
                if (fi == ti->second.end()) fi = ti->second.find("*");
                if (fi != ti->second.end()) pair = &fi->second;
            }

            auto r = Json::obj_();
            r.set("op", Json::str_("bind"));
            auto kinds = pair == nullptr ? std::vector<std::string>{} : unsupported_kinds(root);
            if (pair == nullptr || !kinds.empty()) {
                serialize = nullptr;
                deserialize = nullptr;
                model_audit = nullptr;
                if (pair == nullptr) {
                    r.set("status", Json::str_("SKIPPED"));
                } else {
                    r.set("status", Json::str_("UNSUPPORTED"));
                    auto arr = Json::arr_();
                    for (auto& k : kinds) arr.push(Json::str_(k));
                    r.set("kinds", arr);
                }
            } else if (root.type == "struct") {
                serialize = pair->serialize;
                deserialize = pair->deserialize;
                model_audit = pair->model_audit;
                r.set("status", Json::str_("OK"));
            } else {
                std::tie(serialize, deserialize) = detail::variant_functions(*pair, root);
                model_audit = nullptr;
                r.set("status", Json::str_("OK"));
            }
            emit(responses, r);
        }
        else if (op == "serialize") {
            try {
                auto* data_el = msg.get("data");
                if (!data_el) throw std::runtime_error("missing data");
                auto fm  = detail::decode_root(root, *data_el);

                Json before = audit_enabled ? encode_field_map(fm, schema) : Json();

                auto vec = serialize(fm);
                auto hex = to_hex(vec.data(), vec.size());
                auto r   = Json::obj_();
                r.set("id",Json::str_(id)); r.set("op",Json::str_("serialize"));
                r.set("status",Json::str_("OK"));
                r.set("hex",Json::str_(hex));

                if (audit_enabled) {
                    auto audit = Json::obj_();

                    // Mutation. On a model format the live state is the model,
                    // not the caller's FieldMap.
                    auto baseline = before;
                    auto after = encode_field_map(fm, schema);
                    if (model_audit) {
                        if (model_audit->before) {
                            baseline = encode_field_map(*model_audit->before, schema);
                        }
                        if (model_audit->probe) {
                            after = encode_field_map(model_audit->probe(), schema);
                        }
                    }
                    auto diffs = detail::dict_diffs(baseline, after);
                    if (!diffs.empty()) {
                        auto arr = Json::arr_();
                        for (auto& d : diffs) arr.push(Json::str_(d));
                        audit.set("mutations", arr);
                    }

                    // Output zero-copy: does a view-typed model field alias the
                    // returned buffer? A FieldMap owns its values, so only a
                    // model can.
                    if (model_audit && model_audit->probe && !vec.empty()) {
                        for (auto& b : vec) b ^= 0xFF;
                        auto flipped = encode_field_map(model_audit->probe(), schema);
                        for (auto& b : vec) b ^= 0xFF;  // restore
                        auto ozc = detail::dict_diffs(after, flipped);
                        if (!ozc.empty()) {
                            auto arr = Json::arr_();
                            for (auto& z : ozc) arr.push(Json::str_(z));
                            audit.set("output_zero_copy_fields", arr);
                        }
                    }

                    // Stability
                    std::optional<decltype(serialize(fm))> vec2;
                    try {
                        vec2 = serialize(fm);
                    } catch (std::exception& e) {
                        audit.set("stable", Json::bool_(false));
                        audit.set("stable_error", Json::str_(e.what()));
                    }
                    if (vec2 && hex != to_hex(vec2->data(), vec2->size()))
                        audit.set("stable", Json::bool_(false));

                    set_audit(r, audit);
                }
                emit(responses, r);
            } catch (std::exception& e) { emit_err(id,"serialize","ERROR",e.what()); }
        }
        else if (op == "deserialize") {
            try {
                auto* hex_el = msg.get("hex");
                if (!hex_el) throw std::runtime_error("missing hex");
                auto bytes = from_hex(hex_el->as_str());
                auto buf_snapshot = audit_enabled ? bytes : Bytes{};

                auto fm    = deserialize(bytes);
                auto data  = encode_field_map(fm, schema);
                auto r     = Json::obj_();
                r.set("id",Json::str_(id)); r.set("op",Json::str_("deserialize"));
                r.set("status",Json::str_("OK"));

                if (audit_enabled) {
                    auto audit = Json::obj_();

                    // Input-buffer mutation
                    if (buf_snapshot != bytes)
                        audit.set("input_mutated", Json::bool_(true));

                    // Zero-copy. Runs before the stability re-call, which
                    // replaces the retained model with one that views the clone.
                    std::vector<std::string> zc;
                    if (model_audit && model_audit->deser_probe && !bytes.empty()) {
                        for (auto& b : bytes) b ^= 0xFF;
                        auto flipped = encode_field_map(model_audit->deser_probe(), schema);
                        for (auto& b : bytes) b ^= 0xFF;  // restore
                        zc = detail::dict_diffs(data, flipped);
                    } else {
                        zc = detail::detect_zero_copy_cpp(fm, bytes);
                    }
                    if (!zc.empty()) {
                        auto arr = Json::arr_();
                        for (auto& z : zc) arr.push(Json::str_(z));
                        audit.set("zero_copy_fields", arr);
                    }

                    // Deser-stability: re-deserialize from a clone
                    auto bytes_clone = buf_snapshot;
                    std::optional<decltype(deserialize(bytes_clone))> fm2;
                    try {
                        fm2 = deserialize(bytes_clone);
                    } catch (std::exception& e) {
                        audit.set("deser_stable", Json::bool_(false));
                        audit.set("deser_stable_error", Json::str_(e.what()));
                    }
                    if (fm2 && !detail::dict_diffs(data, encode_field_map(*fm2, schema)).empty())
                        audit.set("deser_stable", Json::bool_(false));

                    set_audit(r, audit);
                }
                r.set("data", detail::encode_root(root, fm));
                emit(responses, r);
            } catch (std::exception& e) { emit_err(id,"deserialize","ERROR",e.what()); }
        }
        else if (op == "exit") {
            std::exit(0);
        }
        else {
            emit_err(id, op, "ERROR", "unknown op \"" + op + "\"");
        }
    }
}

} // namespace serify

// ─── SERIFY_MODEL macros ────────────────────────────────────────────────
//
// C++ macros to generate to_field_map / from_field_map for a struct.
// Two separate blocks: one for serialize, one for deserialize.
//
//   struct User {
//       uint64_t user_id;
//       std::string name;
//       std::string email;
//   };
//
//   // --- Serialize ---------------------------------------------------
//   SERIFY_TO(User,
//       SERIFY_FIELD(user_id, u64)
//       SERIFY_FIELD(name, string)
//       SERIFY_FIELD_RENAMED(email, string, "email_addr")
//   )
//
//   // --- Deserialize -------------------------------------------------
//   SERIFY_FROM(User,
//       SERIFY_FROM_FIELD(user_id, u64)
//       SERIFY_FROM_FIELD(name, string)
//       SERIFY_FROM_FIELD_RENAMED(email, string, "email_addr")
//   )
//
//   // Reading: the destination is an out-parameter, so several models can
//   // coexist in one file.
//   User u{};
//   from_field_map(fm, u);
//
// Struct fields:
//   SERIFY_FIELD_STRUCT(address, Address)
//   SERIFY_FROM_FIELD_STRUCT(address, Address)
//
// list<struct>:
//   SERIFY_FIELD_LIST_STRUCT(items, ItemType)
//   SERIFY_FROM_FIELD_LIST_STRUCT(items, ItemType)
//
// sum:
//   using Channel = std::variant<std::monostate, std::string, uint64_t, Money>;
//   SERIFY_SUM(Channel, "silent", "sms", "push", "invoice")
//   SERIFY_FIELD_SUM(channel, Channel)
//   SERIFY_FROM_FIELD_SUM(channel, Channel)

// -- sum --------------------------------------------------------------
//
// std::variant is C++'s sum type and supplies the arms. What it cannot supply
// is their *names*: C++ has no reflection, so the tags are the one thing the
// user has to write, and SERIFY_SUM is the whole of it. Everything else —
// which arm is live, how its payload is carried — comes from the alternative
// types, which the compiler already knows.
//
// Each alternative *is* the payload, so the arity rule needs no wrapper structs:
//
//     std::monostate       -> a unit variant, no payload
//     a scalar / string    -> that value is the payload
//     a type with to_field_map -> the payload is that struct

namespace serify {

/// True when `to_field_map(T)` exists — i.e. T is a model, not a scalar.
template <typename T, typename = void>
struct has_field_map : std::false_type {};
template <typename T>
struct has_field_map<T, std::void_t<decltype(to_field_map(std::declval<const T&>()))>>
    : std::true_type {};

template <typename A>
inline void sum_payload_out(FieldMap& fm, const std::string& key,
                              const std::string& tag, const A& a) {
    if constexpr (std::is_same_v<A, std::monostate>) {
        (void)a;
        fm.set_variant(key, tag);
    } else if constexpr (has_field_map<A>::value) {
        fm.set_variant(key, tag, FieldValue(std::make_shared<FieldMap>(to_field_map(a))));
    } else {
        fm.set_variant(key, tag, FieldValue(a));
    }
}

/// Walk the alternatives at compile time and write whichever one is live.
template <size_t I = 0, typename V>
inline void set_sum(FieldMap& fm, const std::string& key, const V& v,
                      const char* const* tags) {
    if constexpr (I < std::variant_size_v<V>) {
        if (v.index() == I) {
            sum_payload_out(fm, key, tags[I], std::get<I>(v));
            return;
        }
        set_sum<I + 1>(fm, key, v, tags);
    } else {
        throw std::runtime_error("sum field \"" + key + "\" is valueless");
    }
}

/// Walk the alternatives at compile time and rebuild the one the tag names.
template <size_t I = 0, typename V>
inline void get_sum(const FieldMap& fm, const std::string& key, V& v,
                      const char* const* tags) {
    if constexpr (I < std::variant_size_v<V>) {
        const Variant& var = fm.get_variant(key);
        if (var.tag == tags[I]) {
            using A = std::variant_alternative_t<I, V>;
            if constexpr (std::is_same_v<A, std::monostate>) {
                v.template emplace<I>();
            } else if constexpr (has_field_map<A>::value) {
                A a{};
                from_field_map(*var.template payload<StructPtr>(), a);
                v.template emplace<I>(std::move(a));
            } else {
                v.template emplace<I>(var.template payload<A>());
            }
            return;
        }
        get_sum<I + 1>(fm, key, v, tags);
    } else {
        throw std::runtime_error("unknown variant \"" + fm.get_variant(key).tag + "\"");
    }
}

}  // namespace serify

/// Name the arms of a std::variant, in declaration order.
#define SERIFY_SUM(Type, ...) \
    inline const char* const* serify_sum_tags(const Type*) { \
        static const char* _tags[] = {__VA_ARGS__}; \
        static_assert(sizeof(_tags) / sizeof(_tags[0]) == std::variant_size_v<Type>, \
                      #Type ": SERIFY_SUM needs exactly one tag per variant alternative"); \
        return _tags; \
    }

#define SERIFY_FIELD_SUM(name, SumType) \
    serify::set_sum(fm, #name, obj.name, serify_sum_tags((const SumType*)nullptr));

#define SERIFY_FROM_FIELD_SUM(name, SumType) \
    if (fm.has_variant(#name)) \
        serify::get_sum(fm, #name, obj.name, serify_sum_tags((const SumType*)nullptr));

// -- to_field_map block -------------------------------------------------

#define SERIFY_TO(Type, ...) \
    inline serify::FieldMap to_field_map(const Type& obj) { \
        serify::FieldMap fm; \
        (void)obj; \
        __VA_ARGS__ \
        return fm; \
    }

#define SERIFY_FIELD(name, kind)   fm.set_##kind(#name, obj.name);
#define SERIFY_FIELD_RENAMED(name, kind, key)  fm.set_##kind(key, obj.name);

#define SERIFY_FIELD_STRUCT(name, NestedType) \
    fm.set_struct(#name, std::make_shared<serify::FieldMap>(to_field_map(obj.name)));

// optional<scalar> for a std::optional<T> field: a present value rides as the
// bare scalar (kind, e.g. u32), a null as std::monostate — matching the decoder,
// which has no std::optional alternative for scalars.
#define SERIFY_FIELD_OPTIONAL(name, kind) \
    if (obj.name.has_value()) fm.set_##kind(#name, *obj.name); \
    else fm.set_raw(#name, std::monostate{});

#define SERIFY_FIELD_LIST_STRUCT(name, NestedType) \
    do { \
        serify::ListStruct _ls_##name; \
        for (auto& _i : obj.name) \
            _ls_##name.push_back(std::make_shared<serify::FieldMap>(to_field_map(_i))); \
        fm.set_list_struct(#name, std::move(_ls_##name)); \
    } while(0)

// optional<struct> for a std::optional<T> field. Distinct from
// SERIFY_FIELD_STRUCT because the FieldMap slot holds a std::optional<StructPtr>
// rather than a bare StructPtr, and from SERIFY_FIELD_OPTIONAL because a struct
// payload is a nested FieldMap rather than a scalar alternative.
#define SERIFY_FIELD_OPTIONAL_STRUCT(name, NestedType) \
    if (obj.name.has_value()) \
        fm.set_optional_struct(#name, \
            std::make_shared<serify::FieldMap>(to_field_map(*obj.name))); \
    else fm.set_optional_struct(#name, std::nullopt);

#define SERIFY_FIELD_MAP_SCALAR(name, kind) \
    do { \
        serify::MapStore _m_##name; \
        for (auto& [k_, v_] : obj.name) _m_##name[k_] = v_; \
        fm.set_map(#name, std::move(_m_##name)); \
    } while(0)

#define SERIFY_FIELD_MAP_STRUCT(name, NestedType) \
    do { \
        serify::MapStore _m_##name; \
        for (auto& [k_, v_] : obj.name) \
            _m_##name[k_] = std::make_shared<serify::FieldMap>(to_field_map(v_)); \
        fm.set_map(#name, std::move(_m_##name)); \
    } while(0)

// -- from_field_map block -----------------------------------------------

// Takes the destination by reference rather than returning it: two models in
// one translation unit would otherwise declare functions differing only in
// return type, which C++ cannot overload.
#define SERIFY_FROM(Type, ...) \
    inline void from_field_map(const serify::FieldMap& fm, Type& obj) { \
        (void)fm; \
        (void)obj; \
        __VA_ARGS__ \
    } \
    inline Type from_field_map_of(const serify::FieldMap& fm, const Type*) { \
        Type obj{}; \
        from_field_map(fm, obj); \
        return obj; \
    }

#define SERIFY_FROM_FIELD(name, kind) \
    if (fm.has(#name)) obj.name = fm.get_##kind(#name);

#define SERIFY_FROM_FIELD_RENAMED(name, kind, key) \
    if (fm.has(key)) obj.name = fm.get_##kind(key);

#define SERIFY_FROM_FIELD_STRUCT(name, NestedType) \
    if (fm.has(#name)) { \
        from_field_map(*fm.get_struct(#name), obj.name); \
    }

#define SERIFY_FROM_FIELD_OPTIONAL(name, kind) \
    if (fm.raw().count(#name) \
        && !std::holds_alternative<std::monostate>(fm.raw().at(#name))) \
        obj.name = fm.get_##kind(#name); \
    else obj.name = std::nullopt;

#define SERIFY_FROM_FIELD_LIST_STRUCT(name, NestedType) \
    if (fm.has(#name)) { \
        for (auto& _i : fm.get_list_struct(#name)) { \
            NestedType _e{}; \
            from_field_map(*_i, _e); \
            obj.name.push_back(std::move(_e)); \
        } \
    }

#define SERIFY_FROM_FIELD_OPTIONAL_STRUCT(name, NestedType) \
    do { \
        auto _o_##name = fm.get_optional_struct(#name); \
        if (_o_##name.has_value() && *_o_##name) { \
            NestedType _v_##name{}; \
            from_field_map(**_o_##name, _v_##name); \
            obj.name = std::move(_v_##name); \
        } else { \
            obj.name = std::nullopt; \
        } \
    } while(0)

#define SERIFY_FROM_FIELD_MAP_SCALAR(name, kind) \
    if (fm.has_map(#name)) { \
        for (auto& [k_,v_] : fm.get_map(#name)) obj.name[k_] = std::get<kind>(v_); \
    }

#define SERIFY_FROM_FIELD_MAP_STRUCT(name, NestedType) \
    if (fm.has_map(#name)) { \
        for (auto& [k_,v_] : fm.get_map(#name)) { \
            from_field_map(*std::get<serify::StructPtr>(v_), obj.name[k_]); \
        } \
    }
