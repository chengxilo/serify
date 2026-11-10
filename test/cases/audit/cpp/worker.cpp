// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

#include "serify.hpp"
#include <cstdint>
#include <string>
#include <string_view>
#include <vector>
using namespace serify;

// audit_model keeps its own counter: sharing one would leave this type
// starting wherever `audit` left off, desyncing it across languages.
static int unstable_ctr, deser_unstable_ctr, model_unstable_ctr;

template<typename U> static void put_le(std::vector<uint8_t>& o, U u, size_t n) { for(size_t i=0;i<n;i++) o.push_back((uint8_t)(u>>(8*i))); }
template<typename U> static U take_le(const std::vector<uint8_t>& d, size_t& off, size_t n) { U u=0; for(size_t i=0;i<n;i++) u|=(U)d[off+i]<<(8*i); off+=n; return u; }

static std::vector<uint8_t> marshal(const FieldMap& fm) {
    auto tags=fm.get_list_string("tags");
    std::vector<uint8_t> o;
    put_le<uint32_t>(o,fm.get_u32("value"),4);
    auto t=fm.get_string("tag"); o.push_back((uint8_t)t.size()); o.insert(o.end(),t.begin(),t.end());
    auto p=fm.get_bytes("payload"); put_le<uint32_t>(o,(uint32_t)p.size(),4); o.insert(o.end(),p.begin(),p.end());
    o.push_back((uint8_t)tags.size());
    for(auto& s:tags){o.push_back((uint8_t)s.size()); o.insert(o.end(),s.begin(),s.end());}
    return o;
}
static FieldMap unmarshal(const std::vector<uint8_t>& d, bool copy_payload) {
    FieldMap fm; size_t off=0;
    fm.set_u32("value",take_le<uint32_t>(d,off,4));
    auto tlen=take_le<uint8_t>(d,off,1); fm.set_string("tag",std::string(d.begin()+off,d.begin()+off+tlen)); off+=tlen;
    auto plen=take_le<uint32_t>(d,off,4);
    fm.set_bytes("payload",copy_payload?Bytes(d.begin()+off,d.begin()+off+plen):Bytes(d.begin()+off,d.begin()+off+plen));
    off+=plen;
    auto tc=take_le<uint8_t>(d,off,1); std::vector<std::string> tags;
    for(int i=0;i<tc;i++){auto tl=take_le<uint8_t>(d,off,1); tags.emplace_back(d.begin()+off,d.begin()+off+tl); off+=tl;}
    fm.set_list_string("tags",std::move(tags));
    return fm;
}
static std::vector<uint8_t> clean_ser(const FieldMap& fm){return marshal(fm);}
static FieldMap clean_deser(const std::vector<uint8_t>& d){return unmarshal(d,true);}
static std::vector<uint8_t> mut_ser(const FieldMap& fm){auto b=marshal(fm);const_cast<FieldMap&>(fm).set_u32("value",0);return b;}
static std::vector<uint8_t> unstable_ser(const FieldMap& fm){auto b=marshal(fm);b.push_back((uint8_t)unstable_ctr++);return b;}
static FieldMap du_deser(const std::vector<uint8_t>& d){auto fm=unmarshal(d,true);if(deser_unstable_ctr++>0)fm.set_u32("value",fm.get_u32("value")+1);return fm;}
static FieldMap im_deser(const std::vector<uint8_t>& d){auto fm=unmarshal(d,true);if(!d.empty())const_cast<uint8_t&>(d[0])^=0xFF;return fm;}
// value-mutating: scrubs the payload in the FieldMap's own storage. The object
// behind the const& is not itself const, so the const_cast is well-defined.
static std::vector<uint8_t> vm_ser(const FieldMap& fm){auto b=marshal(fm);auto& p=const_cast<Bytes&>(std::get<Bytes>(fm.raw().at("payload")));if(!p.empty())p[0]^=0xFF;return b;}

// --- audit_model: the same faults through the model path --------------------
struct AuditModel {
    Bytes payload;
    std::string tag;
    uint32_t value = 0;
    std::vector<std::string> tags;
};

SERIFY_TO(AuditModel,
    SERIFY_FIELD(payload, bytes)
    SERIFY_FIELD(tag, string)
    SERIFY_FIELD(value, u32)
    SERIFY_FIELD(tags, list_string)
)

SERIFY_FROM(AuditModel,
    SERIFY_FROM_FIELD(payload, bytes)
    SERIFY_FROM_FIELD(tag, string)
    SERIFY_FROM_FIELD(value, u32)
    SERIFY_FROM_FIELD(tags, list_string)
)

static std::vector<uint8_t> marshal_model(const AuditModel& m) {
    std::vector<uint8_t> o;
    put_le<uint32_t>(o,m.value,4);
    o.push_back((uint8_t)m.tag.size()); o.insert(o.end(),m.tag.begin(),m.tag.end());
    put_le<uint32_t>(o,(uint32_t)m.payload.size(),4); o.insert(o.end(),m.payload.begin(),m.payload.end());
    o.push_back((uint8_t)m.tags.size());
    for(auto& t:m.tags){o.push_back((uint8_t)t.size()); o.insert(o.end(),t.begin(),t.end());}
    return o;
}
static AuditModel unmarshal_model(const std::vector<uint8_t>& d) {
    AuditModel m{}; size_t off=0;
    m.value=take_le<uint32_t>(d,off,4);
    auto tlen=take_le<uint8_t>(d,off,1); m.tag=std::string(d.begin()+off,d.begin()+off+tlen); off+=tlen;
    auto plen=take_le<uint32_t>(d,off,4);
    m.payload=Bytes(d.begin()+off,d.begin()+off+plen); off+=plen;
    auto tc=take_le<uint8_t>(d,off,1);
    for(int i=0;i<tc;i++){auto tl=take_le<uint8_t>(d,off,1); m.tags.emplace_back(d.begin()+off,d.begin()+off+tl); off+=tl;}
    return m;
}
static std::vector<uint8_t> model_mut_ser(const AuditModel& m){auto b=marshal_model(m);const_cast<AuditModel&>(m).value=0;return b;}
static std::vector<uint8_t> model_vm_ser(const AuditModel& m){auto b=marshal_model(m);auto& p=const_cast<AuditModel&>(m).payload;if(!p.empty())p[0]^=0xFF;return b;}
// The positive control: this fault shows in the returned bytes, so it reports
// whether or not the model survives the call.
static std::vector<uint8_t> model_unstable_ser(const AuditModel& m){auto b=marshal_model(m);b.push_back((uint8_t)model_unstable_ctr++);return b;}

// --- the aliasing faults, through view-typed models -------------------------
// A FieldMap owns its values, so these formats speak models whose fields are
// views. Each fault is a model that keeps pointing into a buffer it does not own.

// payload views the buffer it came from. `owned` is not bound to the schema:
// a decoder that copies points the view at it instead.
struct PayloadView {
    BytesView payload;
    std::string tag;
    uint32_t value = 0;
    std::vector<std::string> tags;
    std::shared_ptr<Bytes> owned;
};
SERIFY_TO(PayloadView,
    SERIFY_FIELD(payload, bytes_view)
    SERIFY_FIELD(tag, string)
    SERIFY_FIELD(value, u32)
    SERIFY_FIELD(tags, list_string)
)
SERIFY_FROM(PayloadView,
    SERIFY_FROM_FIELD(payload, bytes_view)
    SERIFY_FROM_FIELD(tag, string)
    SERIFY_FROM_FIELD(value, u32)
    SERIFY_FROM_FIELD(tags, list_string)
)

// tags view the buffer they came from.
struct TagsView {
    Bytes payload;
    std::string tag;
    uint32_t value = 0;
    std::vector<std::string_view> tags;
};
SERIFY_TO(TagsView,
    SERIFY_FIELD(payload, bytes)
    SERIFY_FIELD(tag, string)
    SERIFY_FIELD(value, u32)
    SERIFY_FIELD(tags, list_string_view)
)
SERIFY_FROM(TagsView,
    SERIFY_FROM_FIELD(payload, bytes)
    SERIFY_FROM_FIELD(tag, string)
    SERIFY_FROM_FIELD(value, u32)
    SERIFY_FROM_FIELD(tags, list_string_view)
)

template<typename M> static std::vector<uint8_t> marshal_views(const M& m) {
    std::vector<uint8_t> o;
    put_le<uint32_t>(o,m.value,4);
    o.push_back((uint8_t)m.tag.size()); o.insert(o.end(),m.tag.begin(),m.tag.end());
    put_le<uint32_t>(o,(uint32_t)m.payload.size(),4); o.insert(o.end(),m.payload.begin(),m.payload.end());
    o.push_back((uint8_t)m.tags.size());
    for(auto& t:m.tags){o.push_back((uint8_t)t.size()); o.insert(o.end(),t.begin(),t.end());}
    return o;
}

// Walks the layout once; the caller decides which fields keep a view.
struct Spans { size_t value_off, tag_off, tag_len, payload_off, payload_len; std::vector<std::pair<size_t,size_t>> tags; };
static Spans scan(const std::vector<uint8_t>& d) {
    Spans s{}; size_t off=0;
    s.value_off=off; off+=4;
    s.tag_len=d[off++]; s.tag_off=off; off+=s.tag_len;
    s.payload_len=take_le<uint32_t>(d,off,4); s.payload_off=off; off+=s.payload_len;
    auto tc=d[off++];
    for(int i=0;i<tc;i++){size_t tl=d[off++]; s.tags.push_back({off,tl}); off+=tl;}
    return s;
}

static PayloadView unmarshal_payload_view(const std::vector<uint8_t>& d) {
    auto s=scan(d); PayloadView m; size_t off=s.value_off;
    m.value=take_le<uint32_t>(d,off,4);
    m.tag=std::string(d.begin()+s.tag_off,d.begin()+s.tag_off+s.tag_len);
    m.payload=BytesView(d.data()+s.payload_off,s.payload_len);
    for(auto [o,n]:s.tags) m.tags.emplace_back(d.begin()+o,d.begin()+o+n);
    return m;
}

static TagsView unmarshal_tags_view(const std::vector<uint8_t>& d) {
    auto s=scan(d); TagsView m; size_t off=s.value_off;
    m.value=take_le<uint32_t>(d,off,4);
    m.tag=std::string(d.begin()+s.tag_off,d.begin()+s.tag_off+s.tag_len);
    m.payload=Bytes(d.begin()+s.payload_off,d.begin()+s.payload_off+s.payload_len);
    for(auto [o,n]:s.tags) m.tags.emplace_back(reinterpret_cast<const char*>(d.data()+o),n);
    return m;
}

static PayloadView unmarshal_payload_copy(const std::vector<uint8_t>& d) {
    auto m=unmarshal_payload_view(d);
    m.owned=std::make_shared<Bytes>(m.payload.begin(),m.payload.end());
    m.payload=BytesView(m.owned->data(),m.owned->size());
    return m;
}

// Leaves the payload pointing at its own bytes inside the returned buffer. The
// model behind the const& is not itself const, so the const_cast is defined.
static std::vector<uint8_t> output_zero_copy_ser(const PayloadView& m) {
    auto out=marshal_views(m);
    size_t off=4+1+m.tag.size()+4;
    const_cast<PayloadView&>(m).payload=BytesView(out.data()+off,m.payload.size());
    return out;
}

int main(){
    SuiteMap s;
    s["audit"]["clean"]={clean_ser,clean_deser};
    s["audit"]["mutating"]={mut_ser,clean_deser};
    s["audit"]["unstable"]={unstable_ser,clean_deser};
    s["audit"]["deser-unstable"]={clean_ser,du_deser};
    s["audit"]["input-mutating"]={clean_ser,im_deser};
    s["audit"]["value-mutating"]={vm_ser,clean_deser};
    s["audit"]["zero-copy"]=model_format<PayloadView>(marshal_views<PayloadView>,unmarshal_payload_view);
    s["audit"]["list-zero-copy"]=model_format<TagsView>(marshal_views<TagsView>,unmarshal_tags_view);
    s["audit"]["output-zero-copy"]=model_format<PayloadView>(output_zero_copy_ser,unmarshal_payload_copy);
    s["audit_model"]["zero-copy"]=model_format<PayloadView>(marshal_views<PayloadView>,unmarshal_payload_view);
    s["audit_model"]["clean"]=model_format<AuditModel>(marshal_model,unmarshal_model);
    s["audit_model"]["mutating"]=model_format<AuditModel>(model_mut_ser,unmarshal_model);
    s["audit_model"]["unstable"]=model_format<AuditModel>(model_unstable_ser,unmarshal_model);
    s["audit_model"]["value-mutating"]=model_format<AuditModel>(model_vm_ser,unmarshal_model);
    run_suite(s);
    return 0;
}
