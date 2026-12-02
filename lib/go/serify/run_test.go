// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/chengxilo/serify/internal/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func exchange(t *testing.T, suite Suite, messages ...string) []map[string]any {
	t.Helper()
	var out strings.Builder
	suite.In = strings.NewReader(strings.Join(messages, "\n") + "\n")
	suite.Out = &out
	Run(suite)

	var responses []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m), "bad JSON response %q", line)
		responses = append(responses, m)
	}
	return responses
}

func mustStatus(t *testing.T, resp map[string]any, wantOp string) {
	t.Helper()
	assert.Equal(t, wantOp, resp["op"])
	assert.Equal(t, "OK", resp["status"], "error: %v", resp["error"])
}

func bindLine(typ, schema string) string {
	return `{"op":"bind","schema":` + schema + `,"type":"` + typ + `","format":"binary"}`
}

// roundTrip serializes data in one worker, deserializes the bytes in a fresh
// one and checks the data survives unchanged.
func roundTrip(t *testing.T, suite Suite, bind, data string) {
	t.Helper()
	ser := exchange(t, suite, bind, `{"op":"serialize","id":"s","data":`+data+`}`)
	require.Len(t, ser, 2)
	mustStatus(t, ser[1], "serialize")
	de := exchange(t, suite, bind, `{"op":"deserialize","id":"d","hex":"`+ser[1]["hex"].(string)+`"}`)
	require.Len(t, de, 2)
	mustStatus(t, de[1], "deserialize")
	got, err := json.Marshal(de[1]["data"])
	require.NoError(t, err)
	assert.JSONEq(t, data, string(got))
}

const u64Schema = `{"type":"struct","fields":[{"name":"user_id","type":"uint64"}]}`

const fullSchema = `{"type":"struct","fields":[{"name":"user_id","type":"uint64"},{"name":"username","type":"string"},{"name":"score","type":"float32"},{"name":"active","type":"bool"},{"name":"metadata","type":"bytes"},{"name":"tags","type":"list<string>"},{"name":"profile","type":"optional<string>"},{"name":"counts","type":"array<uint32,4>"},{"name":"address","type":"struct","fields":[{"name":"street","type":"string"},{"name":"zip","type":"uint32"}]},{"name":"scores","type":"map<string,uint32>","key_type":"string"},{"name":"labels","type":"map<string,struct>","key_type":"string","fields":[{"name":"value","type":"string"},{"name":"priority","type":"uint32"}]}]}`

type u64Record struct {
	UserID uint64 `serify:"user_id"`
}

func (u *u64Record) toBinary() ([]byte, error) {
	return binary.LittleEndian.AppendUint64(nil, u.UserID), nil
}

func (u *u64Record) fromBinary(b []byte) error {
	if len(b) < 8 {
		return errors.New("too short")
	}
	u.UserID = binary.LittleEndian.Uint64(b[:8])
	return nil
}

var u64Format = Format{Serializer: (*u64Record).toBinary, Deserializer: (*u64Record).fromBinary}

func u64Suite() Suite {
	return Suite{Types: map[string]Type{
		"u64rec": {Model: &u64Record{}, Formats: map[string]Format{"binary": u64Format}},
	}}
}

func TestRun_Bind(t *testing.T) {
	tests := map[string]struct{ bind, status string }{
		"known":          {bindLine("u64rec", u64Schema), "OK"},
		"unknown type":   {bindLine("nonexistent", u64Schema), "SKIPPED"},
		"unknown format": {`{"op":"bind","schema":` + u64Schema + `,"type":"u64rec","format":"nonexistent"}`, "SKIPPED"},
		"unknown kind":   {bindLine("u64rec", `{"type":"struct","fields":[{"name":"user_id","type":"list<float128>"}]}`), "UNSUPPORTED"},
		"no type":        {`{"op":"bind","schema":` + u64Schema + `}`, "ERROR"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resps := exchange(t, u64Suite(), tc.bind)
			require.Len(t, resps, 1)
			assert.Equal(t, "bind", resps[0]["op"])
			assert.Equal(t, tc.status, resps[0]["status"])
			if tc.status == "UNSUPPORTED" {
				assert.Equal(t, []any{"float128"}, resps[0]["kinds"])
			}
		})
	}
}

// An unknown op must be answered with an ERROR response, not dropped: a
// silently dropped request leaves the runner waiting until its timeout.
func TestRun_UnknownOp(t *testing.T) {
	resps := exchange(t, u64Suite(), bindLine("u64rec", u64Schema), `{"op":"bogus","id":"x"}`)
	require.Len(t, resps, 2)
	assert.Equal(t, string(proto.StatusError), resps[1]["status"])
	assert.Equal(t, "x", resps[1]["id"])
}

// A request the worker cannot parse still gets an answer, so the runner sees an
// error at once instead of waiting out its timeout.
func TestRun_MalformedRequestIsAnswered(t *testing.T) {
	resps := exchange(t, Suite{}, `{not json`)
	require.Len(t, resps, 1)
	assert.Equal(t, "ERROR", resps[0]["status"])
	assert.Contains(t, resps[0]["error"], "malformed request")
}

func TestRun_PingReportsProtocolVersion(t *testing.T) {
	resps := exchange(t, u64Suite(), `{"op":"ping"}`)
	require.Len(t, resps, 1)
	mustStatus(t, resps[0], "ping")
	assert.Equal(t, float64(proto.ProtocolVersion), resps[0]["protocol_version"])
	assert.Equal(t, map[string]any{}, resps[0]["domains"])
}

// Ping binds nothing, so a serialize after only a ping must still fail.
func TestRun_PingDoesNotBind(t *testing.T) {
	resps := exchange(t, u64Suite(), `{"op":"ping"}`, `{"id":"t1","op":"serialize","data":{}}`)
	require.Len(t, resps, 2)
	assert.Equal(t, string(proto.StatusError), resps[1]["status"])
}

func TestRun_RoundTrip_U64(t *testing.T) {
	for _, v := range []string{"42", "18446744073709551615"} {
		roundTrip(t, u64Suite(), bindLine("u64rec", u64Schema), `{"user_id":"`+v+`"}`)
	}
}

func TestRun_FullSchema_RoundTrip(t *testing.T) {
	codec := Format{
		Serializer:   func(r *testRecord) ([]byte, error) { return json.Marshal(r) },
		Deserializer: func(r *testRecord, b []byte) error { return json.Unmarshal(b, r) },
	}
	suite := Suite{Types: map[string]Type{
		"record": {Model: &testRecord{}, Formats: map[string]Format{"binary": codec}},
	}}
	for _, data := range []string{
		`{"user_id":"1","username":"Alice","score":"3e440000","active":true,"metadata":"deadbeef","tags":["admin","user"],"profile":{"some":"bio"},"counts":[1,2,3,4],"address":{"street":"Main St","zip":10001},"scores":{"math":95},"labels":{"urgent":{"value":"now","priority":1}}}`,
		`{"user_id":"18446744073709551615","username":"用户名🎉","score":"00000000","active":false,"metadata":"cafebabe","tags":["中文"],"profile":{"none":null},"counts":[4294967295,0,0,0],"address":{"street":"大道","zip":99},"scores":{},"labels":{}}`,
		`{"user_id":"2","username":"","score":"00000000","active":false,"metadata":"","tags":[],"profile":{"none":null},"counts":[0,0,0,0],"address":{"street":"","zip":0},"scores":{},"labels":{}}`,
	} {
		roundTrip(t, suite, bindLine("record", fullSchema), data)
	}
}

func TestRun_MultipleTypesAndFormats(t *testing.T) {
	type jsonRec struct {
		UserID uint64 `serify:"user_id" json:"user_id"`
	}
	suite := Suite{Types: map[string]Type{
		"user": {Model: &u64Record{}, Formats: map[string]Format{"binary": u64Format}},
		"rec": {Model: &jsonRec{}, Formats: map[string]Format{
			"json":   {Serializer: func(r *jsonRec) ([]byte, error) { return json.Marshal(r) }},
			"binary": {Serializer: func(r *jsonRec) ([]byte, error) { return binary.LittleEndian.AppendUint64(nil, r.UserID), nil }},
		}},
	}}
	serialize := func(typ, format string) any {
		resps := exchange(t, suite,
			`{"op":"bind","schema":`+u64Schema+`,"type":"`+typ+`","format":"`+format+`"}`,
			`{"op":"serialize","id":"s1","data":{"user_id":"55"}}`)
		require.Len(t, resps, 2)
		mustStatus(t, resps[1], "serialize")
		return resps[1]["hex"]
	}
	assert.Equal(t, serialize("user", "binary"), serialize("rec", "binary"))
	assert.NotEqual(t, serialize("rec", "json"), serialize("rec", "binary"))
}

func TestRun_FactoryDeserializer(t *testing.T) {
	fromB := func(b []byte) (*u64Record, error) {
		var r u64Record
		return &r, r.fromBinary(b)
	}
	suite := Suite{Types: map[string]Type{
		"fr": {Model: &u64Record{}, Formats: map[string]Format{
			"binary": {Serializer: (*u64Record).toBinary, Deserializer: fromB},
		}},
	}}
	roundTrip(t, suite, bindLine("fr", u64Schema), `{"user_id":"123"}`)
}

// fieldMapSuite registers "u64rec" without a Model, so the format functions take
// and return the FieldMap itself — the path a type with no natural struct uses.
func fieldMapSuite(mutate bool) Suite {
	return Suite{Types: map[string]Type{
		"u64rec": {Formats: map[string]Format{
			"binary": {
				Serializer: func(fm *FieldMap) ([]byte, error) {
					v, _ := fm.GetU64("user_id")
					if mutate {
						fm.SetU64("user_id", 0)
					}
					return binary.LittleEndian.AppendUint64(nil, v), nil
				},
				Deserializer: func(b []byte) (*FieldMap, error) {
					if len(b) < 8 {
						return nil, errors.New("too short")
					}
					return MapOf("user_id", binary.LittleEndian.Uint64(b[:8])), nil
				},
			},
		}},
	}}
}

func TestRun_NoModel_RoundTrip(t *testing.T) {
	roundTrip(t, fieldMapSuite(false), bindLine("u64rec", u64Schema), `{"user_id":"42"}`)
}

// Audit has no struct to compare on this path, so it must fall back to the
// FieldMap the worker was handed. Without that, a Model-less worker would be
// silently exempt from mutation detection.
func TestRun_NoModel_AuditSeesFieldMapMutation(t *testing.T) {
	resps := exchange(t, fieldMapSuite(true),
		`{"op":"bind","schema":`+u64Schema+`,"type":"u64rec","format":"binary","audit":true}`,
		`{"op":"serialize","id":"s1","data":{"user_id":"42"}}`,
	)
	require.Len(t, resps, 2)
	mustStatus(t, resps[1], "serialize")
	audit, ok := resps[1]["audit"].(map[string]any)
	require.True(t, ok, "serialize response carried no audit block: %v", resps[1])
	assert.Contains(t, audit, "mutations")
}

func TestRun_NoModel_RejectsModelTypedFunc(t *testing.T) {
	_, _, err := buildSerializer(nil, (*u64Record).toBinary, nil)
	assert.ErrorContains(t, err, "func(*FieldMap) ([]byte, error)", "error should name the required shape")
}

// A repeat call that fails outright reports why, not only that it was unstable.
func TestRun_AuditReportsRepeatCallError(t *testing.T) {
	calls := 0
	suite := Suite{Types: map[string]Type{"u64rec": {Formats: map[string]Format{"binary": {
		Serializer: func(*FieldMap) ([]byte, error) {
			calls++
			if calls > 1 {
				return nil, errors.New("one-shot")
			}
			return []byte{1}, nil
		},
	}}}}}
	resps := exchange(t, suite,
		`{"op":"bind","schema":`+u64Schema+`,"type":"u64rec","format":"binary","audit":true}`,
		`{"op":"serialize","id":"s1","data":{"user_id":"42"}}`,
	)
	require.Len(t, resps, 2)
	mustStatus(t, resps[1], "serialize")
	assert.Equal(t, map[string]any{"stable": false, "stable_error": "one-shot"}, resps[1]["audit"])
}

const shapeSchema = `{"type":"sum<empty, circle: uint32>","variants":[{"name":"empty"},{"name":"circle","payload":{"name":"circle","type":"uint32"}}]}`

// A sum under test travels bare, so the functions take the *Variant itself.
func TestRun_SumUnderTest_ModelLess(t *testing.T) {
	suite := Suite{Types: map[string]Type{"shape": {Formats: map[string]Format{"binary": {
		Serializer: func(v *Variant) ([]byte, error) {
			if v.Tag == "empty" {
				return []byte{0}, nil
			}
			return []byte{1, byte(v.Value.(uint32))}, nil
		},
		Deserializer: func(b []byte) (*Variant, error) {
			if b[0] == 0 {
				return &Variant{Tag: "empty"}, nil
			}
			return &Variant{Tag: "circle", Value: uint32(b[1])}, nil
		},
	}}}}}
	roundTrip(t, suite, bindLine("shape", shapeSchema), `{"circle":9}`)
	roundTrip(t, suite, bindLine("shape", shapeSchema), `{"empty":null}`)

	resps := exchange(t, suite, bindLine("shape", u64Schema), `{"op":"serialize","id":"s","data":{"user_id":"1"}}`)
	require.Len(t, resps, 2)
	assert.Contains(t, resps[1]["error"], "takes a *serify.Variant, but the value under test is a *serify.FieldMap")
}

type shape struct{ radius uint32 }

// A model for a sum under test is a whole-type converter's: its carrier is the
// *Variant.
func TestRun_SumUnderTest_Converter(t *testing.T) {
	suite := Suite{
		Types: map[string]Type{"shape": {Model: &shape{}, Formats: map[string]Format{"binary": {
			Serializer:   func(s shape) []byte { return []byte{byte(s.radius)} },
			Deserializer: func(b []byte) (*shape, error) { return &shape{radius: uint32(b[0])}, nil },
		}}}},
		Converters: map[reflect.Type]Converter{reflect.TypeFor[shape](): NewConverter(
			func(v *Variant) (shape, error) {
				if v.Tag == "empty" {
					return shape{}, nil
				}
				return shape{radius: v.Value.(uint32)}, nil
			},
			func(s shape) *Variant {
				if s.radius == 0 {
					return &Variant{Tag: "empty"}
				}
				return &Variant{Tag: "circle", Value: s.radius}
			},
		)},
	}
	roundTrip(t, suite, bindLine("shape", shapeSchema), `{"circle":7}`)
	roundTrip(t, suite, bindLine("shape", shapeSchema), `{"empty":null}`)
}

// An option and an enum travel tagged; the bare forms of v3 are errors.
func TestRun_TaggedOptionAndEnum(t *testing.T) {
	schema := `{"type":"struct","fields":[{"name":"o","type":"optional<uint64>"},{"name":"e","type":"enum<red,green>"}]}`
	suite := Suite{Types: map[string]Type{"t": {Formats: map[string]Format{"binary": {
		Serializer: func(fm *FieldMap) ([]byte, error) { return json.Marshal(fm.fields) },
		Deserializer: func(b []byte) (*FieldMap, error) {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				return nil, err
			}
			fm := NewFieldMap()
			if m["o"] != nil {
				fm.SetU64("o", uint64(m["o"].(float64)))
			} else {
				fm.fields["o"] = nil
			}
			fm.SetString("e", m["e"].(string))
			return fm, nil
		},
	}}}}}
	roundTrip(t, suite, bindLine("t", schema), `{"o":{"some":"5"},"e":{"green":null}}`)
	roundTrip(t, suite, bindLine("t", schema), `{"o":{"none":null},"e":{"red":null}}`)

	for name, data := range map[string]string{
		"bare option":      `{"o":"5","e":{"red":null}}`,
		"null option":      `{"o":null,"e":{"red":null}}`,
		"unknown tag":      `{"o":{"maybe":"5"},"e":{"red":null}}`,
		"none with value":  `{"o":{"none":"5"},"e":{"red":null}}`,
		"bare enum":        `{"o":{"none":null},"e":"red"}`,
		"enum not an arm":  `{"o":{"none":null},"e":{"blue":null}}`,
		"enum with a load": `{"o":{"none":null},"e":{"red":1}}`,
	} {
		t.Run(name, func(t *testing.T) {
			resps := exchange(t, suite, bindLine("t", schema), `{"op":"serialize","id":"s","data":`+data+`}`)
			require.Len(t, resps, 2)
			assert.Equal(t, "ERROR", resps[1]["status"])
		})
	}
}

// An int reaches a model as a *big.Int and bits as a []bool, as a uint128 and a
// list<bool> already do.
func TestRun_IntAndBitsModel(t *testing.T) {
	type wide struct {
		Balance *big.Int `serify:"balance"`
		Flags   []bool   `serify:"flags"`
	}
	suite := Suite{Types: map[string]Type{"wide": {Model: &wide{}, Formats: map[string]Format{"json": {
		Serializer: func(w *wide) ([]byte, error) { return json.Marshal(w) },
		Deserializer: func(b []byte) (*wide, error) {
			var w wide
			return &w, json.Unmarshal(b, &w)
		},
	}}}}}
	schema := `{"type":"struct","fields":[{"name":"balance","type":"int"},{"name":"flags","type":"bits"}]}`
	bind := `{"op":"bind","schema":` + schema + `,"type":"wide","format":"json"}`
	roundTrip(t, suite, bind, `{"balance":"-115792089237316195423570985008687907853269984665640564039457584007913129639936","flags":"1011"}`)
}
