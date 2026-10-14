// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


// The conformance worker: serify's entire footprint in the C++ follower.
//
// It registers the two types that cross the socket and hands each the very
// functions client.cpp calls — request_marshal is not a test double.

#include "serify.hpp"

#include "message.hpp"

using namespace serify;

int main() {
    // model_format converts FieldMap <-> model around each pair, so the two
    // functions below are the codec's own, unwrapped.
    SuiteMap suite;
    suite["request"]["binary"] =
        model_format<taskstore::Request>(taskstore::request_marshal, taskstore::request_unmarshal);
    suite["response"]["binary"] =
        model_format<taskstore::Response>(taskstore::response_marshal, taskstore::response_unmarshal);
    run_suite(suite);
    return 0;
}
