// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package proto defines the NDJSON wire format between runner and workers.
package proto

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/chengxilo/serify/internal/conf"
	"github.com/chengxilo/serify/internal/half"
	"github.com/chengxilo/serify/internal/kind"
)

// scannerBufSize bounds one NDJSON response line.
const scannerBufSize = 4 * 1024 * 1024

// Op is the wire-format operation name used in the "op" field.
type Op string

// The operations a request names.
const (
	OpPing        Op = "ping"
	OpBind        Op = "bind"
	OpSerialize   Op = "serialize"
	OpDeserialize Op = "deserialize"
	OpExit        Op = "exit"
)

// Status is the wire-format status code returned in worker responses.
type Status string

// The statuses a worker answers with.
const (
	StatusOK      Status = "OK"
	StatusError   Status = "ERROR"
	StatusSkipped Status = "SKIPPED"
	// StatusUnsupported answers a bind whose schema holds kinds the worker's
	// library does not implement; Kinds names them.
	StatusUnsupported Status = "UNSUPPORTED"
)

// ProtocolVersion is the wire revision this runner speaks. Workers report theirs
// in the ping response and the two must match exactly; there is no version range
// to negotiate. Bump it on any breaking change to the messages below.
const ProtocolVersion = 3

// The environment through which a worker finds the runner: it connects to the
// TCP address in AddrEnv and sends the token in TokenEnv as its first line.
// Its stdout and stderr carry no protocol.
const (
	AddrEnv  = "SERIFY_ADDR"
	TokenEnv = "SERIFY_TOKEN"
)

// PingRequest is the startup health check. It names no type and carries no
// schema: it only asks whether the worker is up and which protocol it speaks.
type PingRequest struct {
	Op Op `json:"op"`
}

// BindRequest points the worker at one (type, format) and its schema: the type
// under test, a record or a sum, as one nameless node. The runner sends one per
// (type, format) group, not once per process.
type BindRequest struct {
	Op     Op          `json:"op"`
	Schema SchemaField `json:"schema"`
	// Definitions holds each recursive type the schema refers to, ref<Name>,
	// by Name.
	Definitions map[string]SchemaField `json:"definitions,omitempty"`
	Type        string                 `json:"type,omitempty"`
	Format      string                 `json:"format,omitempty"`
	Audit       bool                   `json:"audit,omitempty"`
}

// SchemaField is the wire representation of one schema field, or, without a
// Name, of the type under test. Nested struct fields are carried in Fields; Tags
// holds arbitrary metadata.
type SchemaField struct {
	Name    string        `json:"name,omitempty"`
	Type    string        `json:"type"`
	Fields  []SchemaField `json:"fields,omitempty"`   // nested schema for struct / map<K,struct>
	KeyType string        `json:"key_type,omitempty"` // map key type, e.g. "string"
	// Key is the key's own schema, for a map or an omap that travels as a list
	// of [key, value] entries (see conf.PairKeyed).
	Key      *SchemaField      `json:"key,omitempty"`
	Variants []SchemaVariant   `json:"variants,omitempty"` // for sum<...>
	Tags     map[string]string `json:"tags,omitempty"`
}

// SchemaVariant is one arm of a sum on the wire: a tag and its payload schema
// (Payload is nil for a unit variant).
type SchemaVariant struct {
	Name    string       `json:"name"`
	Payload *SchemaField `json:"payload,omitempty"`
}

// SerializeRequest asks the worker to serialize one case's encoded value.
type SerializeRequest struct {
	ID   string `json:"id"`
	Op   Op     `json:"op"`
	Data any    `json:"data"`
}

// DeserializeRequest asks the worker to deserialize hex-encoded bytes.
type DeserializeRequest struct {
	ID  string `json:"id"`
	Op  Op     `json:"op"`
	Hex string `json:"hex"`
}

// CaseRequest is a request about one case. Its response must echo both the id
// and the op: a case's serialize and deserialize share an id.
type CaseRequest interface {
	RequestID() string
	RequestOp() Op
}

// RequestID implements CaseRequest.
func (r SerializeRequest) RequestID() string { return r.ID }

// RequestOp implements CaseRequest.
func (r SerializeRequest) RequestOp() Op { return r.Op }

// RequestID implements CaseRequest.
func (r DeserializeRequest) RequestID() string { return r.ID }

// RequestOp implements CaseRequest.
func (r DeserializeRequest) RequestOp() Op { return r.Op }

// ExitRequest asks the worker to exit.
type ExitRequest struct {
	Op Op `json:"op"`
}

// NewPingRequest returns a ping request.
func NewPingRequest() PingRequest {
	return PingRequest{Op: OpPing}
}

// NewBindRequest returns a bind request for one (type, format) and its schema.
func NewBindRequest(root conf.FieldType, typ, format string, audit bool) BindRequest {
	return BindRequest{
		Op: OpBind, Schema: Schema(root), Definitions: Definitions(root),
		Type: typ, Format: format, Audit: audit,
	}
}

// NewSerializeRequest returns a serialize request for one case.
func NewSerializeRequest(id string, data any) SerializeRequest {
	return SerializeRequest{Op: OpSerialize, ID: id, Data: data}
}

// NewDeserializeRequest returns a deserialize request for hex-encoded bytes.
func NewDeserializeRequest(id, hex string) DeserializeRequest {
	return DeserializeRequest{Op: OpDeserialize, ID: id, Hex: hex}
}

// NewExitRequest returns an exit request.
func NewExitRequest() ExitRequest {
	return ExitRequest{Op: OpExit}
}

// Response is any worker response; which fields are set depends on Op and
// Status.
type Response struct {
	ID     string `json:"id"`
	Op     Op     `json:"op"`
	Status Status `json:"status"`

	Hex  string `json:"hex,omitempty"`
	Data any    `json:"data,omitempty"`

	// ProtocolVersion is set only on ping responses. It is a pointer so an
	// absent field is distinguishable from a worker that reports version 0.
	ProtocolVersion *int `json:"protocol_version,omitempty"`
	// Domains is set only on ping responses: scalar type → the refinement of it
	// the worker's library can hold, such as "[finite]". It is nil when the
	// field is absent and empty when every value of every type is held.
	Domains map[string]string `json:"domains,omitempty"`

	Error  string `json:"error,omitempty"`
	Reason string `json:"reason,omitempty"`

	// Kinds is set only on an UNSUPPORTED bind response.
	Kinds []string `json:"kinds,omitempty"`

	Audit *AuditReport `json:"audit,omitempty"`
}

// AuditReport carries unsafe-behaviour findings detected by the worker during
// audit mode. It is only populated when the runner passes --audit.
type AuditReport struct {
	Mutations []string `json:"mutations,omitempty"`
	Stable    *bool    `json:"stable,omitempty"`
	// StableError is set when the repeat serialize call failed outright rather
	// than returned different bytes; DeserStableError likewise for deserialize.
	StableError          string   `json:"stable_error,omitempty"`
	OutputZeroCopyFields []string `json:"output_zero_copy_fields,omitempty"`
	ZeroCopyFields       []string `json:"zero_copy_fields,omitempty"`
	InputMutated         bool     `json:"input_mutated,omitempty"`
	DeserStable          *bool    `json:"deser_stable,omitempty"`
	DeserStableError     string   `json:"deser_stable_error,omitempty"`
}

// Writer writes NDJSON messages to a writer (the worker connection).
type Writer struct{ w io.Writer }

// NewWriter returns a Writer that writes to w.
func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

// Write emits one NDJSON message. It deliberately avoids json.Marshal, whose
// HTML escaping would send optional<string> as "optional\u003cstring\u003e":
// the hand-rolled JSON parsers in several worker libs see a mangled type name
// and silently match no schema type.
func (w *Writer) Write(v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.w.Write(buf.Bytes())
	return err
}

// ErrMalformed means a line from the worker is not a response.
var ErrMalformed = errors.New("malformed worker response")

// Reader reads NDJSON responses from a reader (the worker connection).
type Reader struct{ s *bufio.Scanner }

// NewReader returns a Reader that reads from r.
func NewReader(r io.Reader) *Reader {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, scannerBufSize), scannerBufSize)
	return &Reader{s: s}
}

// Read returns the next response, or io.EOF once the worker closed the connection.
func (r *Reader) Read() (*Response, error) {
	if !r.s.Scan() {
		if err := r.s.Err(); err != nil {
			return nil, err
		}
		return nil, io.EOF
	}
	var resp Response
	if err := json.Unmarshal(r.s.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("%w: %w (line: %s)", ErrMalformed, err, r.s.Text())
	}
	return &resp, nil
}

func findVariant(vs []conf.Variant, tag string) *conf.Variant {
	for i := range vs {
		if vs[i].Name == tag {
			return &vs[i]
		}
	}
	return nil
}

// EncodeData converts a case's value, as conf decodes it, into its wire form:
// 64/128-bit integers become decimal strings, floats IEEE-754 little-endian
// hex, bytes hex, and options and enums tagged values.
func EncodeData(data any, root conf.FieldType) (any, error) {
	return encodeValue(data, root)
}

// Tags of an option on the wire, where it travels as the sum none | some(T).
const (
	tagNone = "none"
	tagSome = "some"
)

//nolint:gocognit,funlen // one encode branch per schema type
func encodeValue(v any, ft conf.FieldType) (any, error) {
	switch ft.Base {
	case kind.Float16, kind.BFloat16:
		f, ok := v.(float64)
		if !ok {
			return nil, fmt.Errorf("expected a float, got %T", v)
		}
		h := half.Float16
		if ft.Base == kind.BFloat16 {
			h = half.BFloat16
		}
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], h.FromFloat64(f))
		return hex.EncodeToString(b[:]), nil

	case kind.Float32:
		f, ok := v.(float64)
		if !ok {
			return nil, fmt.Errorf("expected a float, got %T", v)
		}
		bits := math.Float32bits(float32(f))
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], bits)
		return hex.EncodeToString(b[:]), nil

	case kind.Float64:
		f, ok := v.(float64)
		if !ok {
			return nil, fmt.Errorf("expected a float, got %T", v)
		}
		bits := math.Float64bits(f)
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], bits)
		return hex.EncodeToString(b[:]), nil

	case kind.Ref:
		return encodeValue(v, *ft.Def)

	case kind.Uint64, kind.Int64, kind.Uint128, kind.Int128, kind.Int:
		// A JSON number is a float64 to most parsers, which cannot hold these.
		return fmt.Sprintf("%v", v), nil

	case kind.Bytes:
		return encodeBytes(v)

	case kind.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected object for struct, got %T", v)
		}
		for name := range obj {
			if !slices.ContainsFunc(ft.Fields, func(f conf.Field) bool { return f.Name == name }) {
				return nil, fmt.Errorf("field %q not in schema", name)
			}
		}
		out := make(map[string]any, len(ft.Fields))
		for _, f := range ft.Fields {
			fv, exists := obj[f.Name]
			if !exists {
				continue
			}
			enc, err := encodeValue(fv, f.Type)
			if err != nil {
				return nil, fmt.Errorf(".%s: %w", f.Name, err)
			}
			out[f.Name] = enc
		}
		return out, nil

	case kind.Optional:
		if v == nil {
			return map[string]any{tagNone: nil}, nil
		}
		if ft.Elem.Base == kind.Optional {
			some, ok := v.(conf.Some)
			if !ok {
				return nil, fmt.Errorf("expected conf.Some for a nested option, got %T", v)
			}
			v = some.Value
		}
		enc, err := encodeValue(v, *ft.Elem)
		if err != nil {
			return nil, err
		}
		return map[string]any{tagSome: enc}, nil

	case kind.List, kind.Array, kind.Set, kind.Bag:
		arr, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("expected %s, got %T", ft.Base, v)
		}
		if ft.Base == kind.Array && len(arr) != ft.ArrayN {
			return nil, fmt.Errorf("array length mismatch: expected %d, got %d", ft.ArrayN, len(arr))
		}
		out := make([]any, len(arr))
		for i, elem := range arr {
			enc, err := encodeValue(elem, *ft.Elem)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out[i] = enc
		}
		return out, nil

	case kind.Map, kind.OMap:
		if conf.PairKeyed(ft) {
			return encodeEntries(v, ft)
		}
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected object for map, got %T", v)
		}
		out := make(map[string]any, len(obj))
		for k, mv := range obj {
			enc, err := encodeValue(mv, *ft.Elem)
			if err != nil {
				return nil, fmt.Errorf("[%q]: %w", k, err)
			}
			out[k] = enc
		}
		return out, nil

	case kind.Enum:
		// An enum is a sum whose arms carry nothing, and travels as one. The
		// schema carries the arm list so the worker can map an arm onto whatever
		// its byte layout uses (typically an ordinal).
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("expected a string enum variant, got %T", v)
		}
		return map[string]any{s: nil}, nil

	case kind.Sum:
		// A variant travels as a single-key map {tag: encoded_payload}; the
		// payload is encoded per that variant's type (nil for a unit variant).
		obj, ok := v.(map[string]any)
		if !ok || len(obj) != 1 {
			return nil, fmt.Errorf("expected a single-key object for a sum, got %v", v)
		}
		for tag, payload := range obj {
			variant := findVariant(ft.Variants, tag)
			if variant == nil {
				return nil, fmt.Errorf("unknown variant %q", tag)
			}
			if variant.Type == nil {
				return map[string]any{tag: nil}, nil
			}
			enc, err := encodeValue(payload, *variant.Type)
			if err != nil {
				return nil, fmt.Errorf("variant %q: %w", tag, err)
			}
			return map[string]any{tag: enc}, nil
		}
		panic("unreachable: a single-key map yields one entry")

	default:
		// 8- to 32-bit integers, bool, string and bits (a string of 0 and 1)
		// travel as they are.
		return v, nil
	}
}

// encodeEntries encodes a map or an omap held as a list of entries: a JSON
// array of [key, value] pairs, in the entries' order.
func encodeEntries(v any, ft conf.FieldType) (any, error) {
	entries, ok := v.([]conf.Entry)
	if !ok {
		return nil, fmt.Errorf("expected []conf.Entry for %s, got %T", ft.Base, v)
	}
	out := make([]any, len(entries))
	for i, e := range entries {
		k, err := encodeValue(e.Key, *ft.Key)
		if err != nil {
			return nil, fmt.Errorf("[%d] key: %w", i, err)
		}
		val, err := encodeValue(e.Value, *ft.Elem)
		if err != nil {
			return nil, fmt.Errorf("[%d] value: %w", i, err)
		}
		out[i] = []any{k, val}
	}
	return out, nil
}

// encodeBytes turns a bytes value into the wire hex string. conf decodes a hex
// literal to its hex digits and a list literal to a list of ints.
func encodeBytes(v any) (any, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case []any:
		b := make([]byte, len(x))
		for i, e := range x {
			n, ok := e.(int)
			if !ok || n < 0 || n > 255 {
				return nil, fmt.Errorf("byte[%d]: %v is not an integer in 0..255", i, e)
			}
			b[i] = byte(n)
		}
		return hex.EncodeToString(b), nil
	default:
		return nil, fmt.Errorf("bytes must be a byte array or a hex string, got %T", v)
	}
}

// Schema converts the type under test to the bind message's schema node.
func Schema(root conf.FieldType) SchemaField {
	return schemaFieldOfType("", root)
}

// Definitions returns, by name, the schema node of every recursive type root
// refers to, at any depth, or nil when it refers to none.
func Definitions(root conf.FieldType) map[string]SchemaField {
	var defs map[string]SchemaField
	var walk func(ft *conf.FieldType)
	walk = func(ft *conf.FieldType) {
		if ft == nil {
			return
		}
		if ft.Base == kind.Ref {
			if _, done := defs[ft.Name]; done {
				return
			}
			if defs == nil {
				defs = map[string]SchemaField{}
			}
			defs[ft.Name] = schemaFieldOfType("", *ft.Def)
			walk(ft.Def)
			return
		}
		walk(ft.Elem)
		walk(ft.Key)
		for i := range ft.Fields {
			walk(&ft.Fields[i].Type)
		}
		for _, v := range ft.Variants {
			walk(v.Type)
		}
	}
	walk(&root)
	return defs
}

// SchemaFields converts a conf.Field slice to wire SchemaFields, recursing
// into struct/sum types.
func SchemaFields(fields []conf.Field) []SchemaField {
	out := make([]SchemaField, len(fields))
	for i, f := range fields {
		sf := schemaFieldOfType(f.Name, f.Type)
		sf.Tags = f.Tags
		out[i] = sf
	}
	return out
}

// schemaFieldOfType builds a SchemaField for a named field of the given type,
// carrying the structured shape (nested struct fields, map key, variants).
func schemaFieldOfType(name string, ft conf.FieldType) SchemaField {
	sf := SchemaField{Name: name, Type: ft.String()}
	switch ft.Base {
	case kind.Struct:
		sf.Fields = SchemaFields(ft.Fields)
	case kind.List, kind.Array, kind.Optional, kind.Set, kind.Bag:
		elem := ft.Elem
		for elem.Base == kind.Optional {
			elem = elem.Elem
		}
		if elem.Base == kind.Struct {
			sf.Fields = SchemaFields(elem.Fields)
		}
	case kind.Map, kind.OMap:
		sf.KeyType = ft.Key.String()
		if conf.PairKeyed(ft) {
			key := schemaFieldOfType("", *ft.Key)
			sf.Key = &key
		}
		if ft.Elem.Base == kind.Struct {
			sf.Fields = SchemaFields(ft.Elem.Fields)
		}
	case kind.Sum:
		sf.Variants = make([]SchemaVariant, len(ft.Variants))
		for j, v := range ft.Variants {
			sv := SchemaVariant{Name: v.Name}
			if v.Type != nil {
				p := schemaFieldOfType(v.Name, *v.Type)
				sv.Payload = &p
			}
			sf.Variants[j] = sv
		}
	}
	return sf
}
