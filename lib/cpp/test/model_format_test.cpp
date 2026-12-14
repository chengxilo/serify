// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Unit tests for the C++ worker library: model registration, JSON numbers and
// the shared vectors. Build and run:
//
//     g++ -std=c++17 -Ilib/cpp -o t lib/cpp/test/model_format_test.cpp && ./t
//
// No framework: the library is a single header with no dependencies, and this
// keeps its tests the same. Exits non-zero if any check fails.
//
// Half of what this file does is simply *instantiate* the model_format
// overloads. They are templates, so an overload nothing calls is never
// compiled — the serialize-only one has no caller anywhere in the repo, and
// would rot unnoticed without a line here that names it.

#include "serify.hpp"

#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <fstream>
#include <functional>
#include <sstream>
#include <stdexcept>
#include <string>
#include <vector>

using namespace serify;

// A model with a byte layout of its own: one u32, little-endian.
struct Rec {
    uint32_t n = 0;
    std::string label;
};

SERIFY_TO(Rec,
    SERIFY_FIELD(n, u32)
    SERIFY_FIELD(label, string)
)
SERIFY_FROM(Rec,
    SERIFY_FROM_FIELD(n, u32)
    SERIFY_FROM_FIELD(label, string)
)

static std::vector<uint8_t> rec_marshal(const Rec& r) {
    return {static_cast<uint8_t>(r.n & 0xFF), static_cast<uint8_t>((r.n >> 8) & 0xFF),
            static_cast<uint8_t>((r.n >> 16) & 0xFF), static_cast<uint8_t>((r.n >> 24) & 0xFF)};
}

static Rec rec_unmarshal(const std::vector<uint8_t>& d) {
    Rec r{};
    r.n = static_cast<uint32_t>(d[0]) | (static_cast<uint32_t>(d[1]) << 8) |
          (static_cast<uint32_t>(d[2]) << 16) | (static_cast<uint32_t>(d[3]) << 24);
    r.label = "from-bytes";
    return r;
}

static int failures = 0;

static void check(bool ok, const char* what) {
    std::printf("%-4s %s\n", ok ? "ok" : "FAIL", what);
    if (!ok) failures++;
}

static void run_tests() {
    // A model-backed format converts FieldMap <-> model on both sides: the
    // worker's own marshal/unmarshal go in unwrapped and never see a FieldMap.
    FormatPair pair = model_format<Rec>(rec_marshal, rec_unmarshal);

    FieldMap fm;
    fm.set_u32("n", 7);
    fm.set_string("label", "in");
    auto bytes = pair.serialize(fm);
    check(bytes == std::vector<uint8_t>({7, 0, 0, 0}),
          "model serializer receives the model, not the FieldMap");

    FieldMap back = pair.deserialize({9, 0, 0, 0});
    check(back.get_u32("n") == 9, "model deserializer's result is mapped back to a FieldMap");
    check(back.get_string("label") == "from-bytes", "every bound field comes back, not just the first");

    // The serialize-only overload is a template, so without this line nothing
    // in the repo ever compiles it.
    FormatPair ser_only = model_format<Rec>(rec_marshal);
    check(ser_only.serialize(fm) == std::vector<uint8_t>({7, 0, 0, 0}),
          "the serialize-only overload serializes");
    check(!ser_only.deserialize,
          "the serialize-only overload leaves deserialize unset, so the runner reports it unsupported");

    // A plain FormatPair is the model-less path, which the audit fixtures need:
    // the functions take and return the FieldMap itself.
    FormatPair raw{
        [](const FieldMap& f) {
            auto s = f.get_string("label");
            return std::vector<uint8_t>(s.begin(), s.end());
        },
        [](const std::vector<uint8_t>& d) {
            FieldMap f;
            f.set_string("label", std::string(d.begin(), d.end()));
            return f;
        },
    };
    check(raw.serialize(fm) == std::vector<uint8_t>({'i', 'n'}),
          "a plain FormatPair still hands the serializer the FieldMap itself");
}

// Json is the library's own value type, and a worker whose payload format is
// JSON writes through it — examples/cpp/customer.hpp does. Both checks below
// are about a number that does not fit in a double.
static void run_json_tests() {
    auto text = [](const Json& j) {
        std::ostringstream os;
        json_write(os, j);
        return os.str();
    };

    // An ostream's default precision is 6 significant digits. Max float32 went
    // out as "3.40282e+38", which parses back to a *different* float32 — the
    // one case in the suite that carries it caught this.
    const double max_f32 = 3.4028234663852886e38;
    check(parse_json(text(Json::num_(max_f32))).as_num() == max_f32,
          "a double survives json_write and comes back unchanged");
    check(text(Json::num_(1000000)) == "1000000",
          "a whole number still prints as an integer, not in exponent form");

    // JSON's only number is the double, so a 64-bit integer needs the token
    // itself on both sides.
    check(text(Json::raw_("18446744073709551615")) == "18446744073709551615",
          "raw_ emits the digits it was given, undamaged");
    check(parse_json("18446744073709551615").as_token() == "18446744073709551615",
          "the parser keeps the number's source text for a reader that needs it");

    const Json all = parse_json(" {\"a\": [1, -2.5e3, true, false, null, \"\\u00e9\\n\"], \"b\": {}} ");
    const auto& a = all.get("a")->arr;
    check(a.size() == 6 && a[1].as_num() == -2500 && a[2].as_bool() && a[4].is_null() &&
              a[5].as_str() == "\xc3\xa9\n" && all.get("b")->obj.empty(),
          "the parser reads every kind of value");

    // A worker's json decoder is built on parse_json, and must reject a
    // malformed document rather than decode the part it could read.
    for (const char* bad : {"", "{\"a\":\"trunc", "{\"a\" 1}", "[1,2", "{\"a\":1,}", "[1,]", "nul", "{} x",
                            "-", "1.", "1e", "nan", "\"\\q\"", "\"\\u12\""}) {
        bool threw = false;
        try {
            parse_json(bad);
        } catch (const std::runtime_error&) {
            threw = true;
        }
        check(threw, (std::string("the parser rejects ") + bad).c_str());
    }
}

// Key-sorted, so two objects with the same entries compare equal however they
// were built.
static std::string canonical(Json j) {
    std::function<void(Json&)> sort = [&](Json& v) {
        for (auto& e : v.arr) sort(e);
        for (auto& e : v.obj) sort(e.second);
        std::sort(v.obj.begin(), v.obj.end(), [](auto& a, auto& b) { return a.first < b.first; });
    };
    sort(j);
    std::ostringstream o;
    json_write(o, j);
    return o.str();
}

// The vectors every library shares: decoding each wire value and encoding it
// back must give the value it came from. The path is found from this file's,
// which is how the compile line names it.
static void run_vector_tests() {
    std::string here = __FILE__;
    std::ifstream in(here.substr(0, here.rfind('/')) + "/../../vectors/vectors.json");
    check(in.good(), "vectors.json opens");
    std::stringstream raw;
    raw << in.rdbuf();
    for (auto& v : parse_json(raw.str()).arr) {
        auto root = parse_schema_node(*v.get("schema"), "");
        const Json& data = *v.get("data");
        std::string what = v.get("name")->as_str() + " round-trips";
        check(canonical(detail::encode_root(root, detail::decode_root(root, data))) == canonical(data), what.c_str());
    }
}

// Each vector's schema is one the library implements, and kinds.json names
// what it must report missing.
static void run_kind_tests() {
    std::string dir = std::string(__FILE__).substr(0, std::string(__FILE__).rfind('/')) + "/../../vectors/";
    auto read = [&](const std::string& file) {
        std::ifstream in(dir + file);
        check(in.good(), (file + " opens").c_str());
        std::stringstream raw;
        raw << in.rdbuf();
        return parse_json(raw.str());
    };
    for (auto& v : read("vectors.json").arr) {
        std::string what = v.get("name")->as_str() + " needs no unsupported kind";
        check(unsupported_kinds(parse_schema_node(*v.get("schema"), "")).empty(), what.c_str());
    }
    for (auto& k : read("kinds.json").arr) {
        std::vector<std::string> want;
        for (auto& n : k.get("unsupported")->arr) want.push_back(n.as_str());
        check(unsupported_kinds(parse_schema_node(*k.get("schema"), "")) == want, k.get("name")->as_str().c_str());
    }
}

// The vectors of kinds only some libraries implement: each whose kinds this one
// implements round-trips.
static void run_partial_vector_tests() {
    std::string here = __FILE__;
    std::ifstream in(here.substr(0, here.rfind('/')) + "/../../vectors/partial/vectors.json");
    check(in.good(), "partial vectors.json opens");
    std::stringstream raw;
    raw << in.rdbuf();
    int ran = 0;
    for (auto& v : parse_json(raw.str()).arr) {
        auto root = parse_schema_node(*v.get("schema"), "");
        if (!unsupported_kinds(root).empty()) continue;
        set_definitions(v.get("definitions"));
        const Json& data = *v.get("data");
        std::string what = v.get("name")->as_str() + " (partial) round-trips";
        check(canonical(detail::encode_root(root, detail::decode_root(root, data))) == canonical(data), what.c_str());
        ran++;
    }
    check(ran > 0, "int and bits are implemented, so their vectors run");
}

// Every float16 and bfloat16 pattern but a NaN's survives decoding and
// rounding back, and a value between two rounds to the nearest.
static void run_half_tests() {
    int mismatches = 0;
    for (uint32_t b = 0; b < (1u << 16); ++b) {
        float h = serify_float16_value((uint16_t)b);
        if (!std::isnan(h) && serify_float16_bits(h) != b) mismatches++;
        float bf = serify_bfloat16_value((uint16_t)b);
        if (!std::isnan(bf) && serify_bfloat16_bits(bf) != b) mismatches++;
    }
    check(mismatches == 0, "every 16-bit float pattern round-trips");
    check(serify_float16_bits(0.1f) == 0x2e66, "0.1 rounds to float16 0x2e66");
    check(serify_float16_bits(65520.0f) == 0x7c00, "65520 rounds past the largest float16");
}

// An Int converts to decimal text and to fixed-width bytes, and fails when a
// value does not fit.
static void run_int_tests() {
    for (const char* s : {"0", "-1", "255", "-128",
                          "115792089237316195423570985008687907853269984665640564039457584007913129639935"}) {
        check(Int::parse(s).to_string() == s, (std::string("decimal round-trips ") + s).c_str());
    }
    check(Int::parse("-1").to_le_bytes(2, true) == std::vector<uint8_t>{0xff, 0xff}, "-1 as two signed bytes");
    check(Int::parse("-128").to_le_bytes(1, true) == std::vector<uint8_t>{0x80}, "-128 fits one signed byte");
    bool threw = false;
    try { Int::parse("128").to_le_bytes(1, true); } catch (const std::runtime_error&) { threw = true; }
    check(threw, "128 does not fit one signed byte");
    check(Int::from_le_bytes({0xff, 0xff}, true) == Int::parse("-1"), "signed bytes read back");
    check(Int::from_le_bytes({0xff, 0xff}, false) == Int::parse("65535"), "unsigned bytes read back");
}

// An option travels as the sum none | some(T) and an enum as {arm: null}; the
// bare forms fail.
static void run_tagged_tests() {
    auto root = parse_schema_node(parse_json(
        R"({"type":"struct","fields":[{"name":"o","type":"optional<uint64>"},{"name":"e","type":"enum<red,green>"}]})"), "");
    for (const char* bad : {
            R"({"o":"5","e":{"red":null}})",
            R"({"o":null,"e":{"red":null}})",
            R"({"o":{"maybe":"5"},"e":{"red":null}})",
            R"({"o":{"none":null},"e":"red"})",
            R"({"o":{"none":null},"e":{"blue":null}})"}) {
        bool rejected = false;
        try { detail::decode_root(root, parse_json(bad)); } catch (const std::runtime_error&) { rejected = true; }
        check(rejected, (std::string("rejects ") + bad).c_str());
    }
}

static void run_missing_field_tests() {
    const std::vector<std::pair<const char*, std::function<void(const FieldMap&)>>> getters = {
        {"get_u32", [](const FieldMap& fm) { fm.get_u32("gone"); }},
        {"get_list_u32", [](const FieldMap& fm) { fm.get_list_u32("gone"); }},
        {"get_struct", [](const FieldMap& fm) { fm.get_struct("gone"); }},
        {"get_optional_string", [](const FieldMap& fm) { fm.get_optional_string("gone"); }},
        {"get_map", [](const FieldMap& fm) { fm.get_map("gone"); }},
    };
    for (const auto& [name, get] : getters) {
        std::string message = "returned";
        try { get(FieldMap{}); } catch (const std::runtime_error& e) { message = e.what(); }
        check(message == "field \"gone\" not found", (std::string(name) + " of a missing field throws, naming it").c_str());
    }
    const std::vector<SchemaField> two_fields = {{"a", "uint32"}, {"b", "string"}};
    std::string decode_message = "returned";
    try { decode_field_map(parse_json(R"({"a":5})"), two_fields); }
    catch (const std::runtime_error& e) { decode_message = e.what(); }
    check(decode_message == "field \"b\" is missing from the data", "decoding data that lacks a field throws, naming it");
    std::string unknown_message = "returned";
    try { decode_field_map(parse_json(R"({"a":5,"b":"x","c":1})"), two_fields); }
    catch (const std::runtime_error& e) { unknown_message = e.what(); }
    check(unknown_message == "field \"c\" is not in the schema", "decoding data with a field not in the schema throws, naming it");
    FieldMap only_a;
    only_a.set_u32("a", 5);
    std::string encode_message = "returned";
    try { encode_field_map(only_a, two_fields); }
    catch (const std::runtime_error& e) { encode_message = e.what(); }
    check(encode_message == "field \"b\" is not set", "encoding a FieldMap that lacks a field throws, naming it");
    FieldMap with_none;
    with_none.set_optional_string("note", std::nullopt);
    check(!with_none.get_optional_string("note").has_value(), "an optional getter is empty for a present none");
}

int main() {
    // FieldMap getters throw on a missing key, and a broken conversion is
    // exactly the thing that leaves one missing. Catching here turns that into
    // a reported failure instead of an abort with no test output.
    try {
        run_tests();
        run_json_tests();
        run_vector_tests();
        run_kind_tests();
        run_tagged_tests();
        run_partial_vector_tests();
        run_int_tests();
        run_half_tests();
        run_missing_field_tests();
    } catch (const std::exception& e) {
        std::printf("FAIL threw: %s\n", e.what());
        failures++;
    }

    std::printf(failures == 0 ? "\nall tests passed\n" : "\n%d test(s) failed\n", failures);
    return failures == 0 ? 0 : 1;
}
