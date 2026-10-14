// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

#include "serify.hpp"
using namespace serify;
static std::vector<uint8_t> ser(const FieldMap& fm){auto s=fm.get_string("id");return {s.begin(),s.end()};}
static FieldMap deser(const std::vector<uint8_t>& d){FieldMap fm;fm.set_string("id",std::string(d.begin(),d.end()));return fm;}
int main(){SuiteMap s;s["invalid_schema"]["byte"]={ser,deser};run_suite(s);return 0;}
