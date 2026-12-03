// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Package serify is the worker-side library for the serify conformance framework.
// A worker imports it, supplies serialize/deserialize functions in a Suite, and
// Run() handles the full NDJSON protocol loop.
package serify

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/chengxilo/serify/internal/proto"
)

const (
	wireStatus          = "status"
	wireProtocolVersion = "protocol_version"
	wireDomains         = "domains"
)

// maxLineBytes caps a single NDJSON request/response line. Payloads with large
// byte fields or deep collections routinely exceed bufio.Scanner's 64 KiB default.
const maxLineBytes = 4 * 1024 * 1024

type parsedFormat struct {
	serializer   func(any) ([]byte, error) // nil if not provided
	deserializer func([]byte) (any, error) // nil if not provided
	serHolder    *serializeAuditHolder
}

type parsedType struct {
	formats map[string]parsedFormat
}

// parseTypes validates and wraps all serializer/deserializer functions to a
// standard signature.
func parseTypes(suite Suite) map[string]parsedType {
	parsed := make(map[string]parsedType, len(suite.Types))
	for typeName, t := range suite.Types {
		pt := parsedType{formats: make(map[string]parsedFormat, len(t.Formats))}
		for name, f := range t.Formats {
			pf := parsedFormat{}
			if f.Serializer != nil {
				w, holder, err := buildSerializer(t.Model, f.Serializer, suite.Converters)
				if err != nil {
					panic(fmt.Sprintf("suite type %q format %q serializer: %v", typeName, name, err))
				}
				pf.serializer = w
				pf.serHolder = holder
			}
			if f.Deserializer != nil {
				w, err := parseDeserializer(t.Model, f.Deserializer, suite.Converters)
				if err != nil {
					panic(fmt.Sprintf("suite type %q format %q deserializer: %v", typeName, name, err))
				}
				pf.deserializer = w
			}
			pt.formats[name] = pf
		}
		parsed[typeName] = pt
	}
	return parsed
}

// serializeAudit collects the audit findings for one serialize call: any struct
// mutation or output aliasing the holder recorded during the call, plus a
// stability check that serializes a second time and compares the bytes.
func serializeAudit(
	holder *serializeAuditHolder,
	serialize func(any) ([]byte, error),
	root any,
	out []byte,
) map[string]any {
	audit := make(map[string]any)

	// Read the holder BEFORE the stability re-call below overwrites it.
	if holder != nil {
		if len(holder.LastMutations) > 0 {
			audit["mutations"] = holder.LastMutations
		}
		if len(holder.LastOutputZC) > 0 {
			audit["output_zero_copy_fields"] = holder.LastOutputZC
		}
	}

	switch out2, err := serialize(root); {
	case err != nil:
		audit["stable"] = false
		audit["stable_error"] = err.Error()
	case !bytes.Equal(out, out2):
		audit["stable"] = false
	}
	return audit
}

// deserializeAudit collects the audit findings for one deserialize call: whether
// the worker mutated the input buffer, whether deserializing the same bytes again
// yields the same value, and which fields alias the input buffer. It returns the
// value with what the zero-copy probe restored.
//
// buf is the buffer handed to the worker (which it may have mutated); snapshot is
// a pristine clone taken beforehand.
func deserializeAudit(
	deserialize func([]byte) (any, error),
	root any,
	buf, snapshot []byte,
) (any, map[string]any) {
	audit := make(map[string]any)

	if detectInputMutation(snapshot, buf) {
		audit["input_mutated"] = true
	}

	// Re-deserialize from a fresh clone of the pristine snapshot, not from buf:
	// the zero-copy probe below corrupts buf, and the worker may already have.
	switch root2, err := deserialize(bytes.Clone(snapshot)); {
	case err != nil:
		audit["deser_stable"] = false
		audit["deser_stable_error"] = err.Error()
	case len(compareRoots(root, root2)) > 0:
		audit["deser_stable"] = false
	}

	// Must run LAST: it overwrites buf to see which fields change with it.
	view := auditView(root)
	if zcFields := detectZeroCopy(view, buf); len(zcFields) > 0 {
		audit["zero_copy_fields"] = zcFields
	}
	return fromAuditView(view, root), audit
}

// Run executes the NDJSON worker protocol over a TCP connection to the runner,
// found through the environment the runner sets, or over Suite.In and
// Suite.Out when both are set. All serializer/deserializer functions are
// validated and wrapped at startup; a signature mismatch causes an immediate
// panic.
//
//nolint:gocognit,gocyclo,cyclop,funlen // NDJSON protocol loop: one branch per wire op, each with its own error paths
func Run(suite Suite) {
	in, out := suite.In, suite.Out
	if (in == nil) != (out == nil) {
		panic("serify: set both Suite.In and Suite.Out, or neither to talk to the runner")
	}
	if in == nil {
		conn := connectToRunner()
		defer func() { _ = conn.Close() }()
		in, out = conn, conn
	}

	types := parseTypes(suite)

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, maxLineBytes), maxLineBytes)
	writer := bufio.NewWriter(out)

	var schema SchemaField
	var currentSerialize func(any) ([]byte, error)
	var currentDeserialize func([]byte) (any, error)
	var auditEnabled bool
	var currentSerHolder *serializeAuditHolder

	// A response that cannot reach the runner leaves it waiting out its
	// timeout, so a write failure ends the worker instead.
	emit := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			panic(fmt.Sprintf("serify: encode response: %v", err))
		}
		b = append(b, '\n')
		if _, err := writer.Write(b); err != nil {
			panic(fmt.Sprintf("serify: write response: %v", err))
		}
		if err := writer.Flush(); err != nil {
			panic(fmt.Sprintf("serify: write response: %v", err))
		}
	}
	emitErr := func(id *string, op proto.Op, status proto.Status, msg string) {
		m := map[string]any{"op": op, wireStatus: status, "error": msg}
		if id != nil {
			m["id"] = *id
		}
		emit(m)
	}

	// emitSkip reports that this worker does not implement the type or format the
	// runner just asked for. The bindings are cleared first so a later serialize
	// on the same connection cannot silently run against the previous type.
	unbind := func() {
		currentSerialize = nil
		currentDeserialize = nil
		currentSerHolder = nil
	}
	emitSkip := func() {
		unbind()
		emit(map[string]any{
			"op":     proto.OpBind,
			"status": proto.StatusSkipped,
		})
	}

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var base struct {
			Op string `json:"op"`
			ID string `json:"id"`
		}
		if err := json.Unmarshal(line, &base); err != nil {
			emitErr(nil, "", proto.StatusError, fmt.Sprintf("malformed request: %v", err))
			continue
		}

		switch base.Op {
		case string(proto.OpPing):
			emit(map[string]any{
				"op":                proto.OpPing,
				wireStatus:          proto.StatusOK,
				wireProtocolVersion: proto.ProtocolVersion,
				// A Go value holds every value of every type serify has.
				wireDomains: map[string]string{},
			})

		case string(proto.OpBind):
			var msg struct {
				Schema      SchemaField            `json:"schema"`
				Definitions map[string]SchemaField `json:"definitions"`
				Type        string                 `json:"type"`
				Format      string                 `json:"format"`
				Audit       bool                   `json:"audit"`
			}
			if err := json.Unmarshal(line, &msg); err != nil {
				emitErr(nil, proto.OpBind, proto.StatusError, err.Error())
				continue
			}

			if msg.Type == "" {
				emitErr(nil, proto.OpBind, proto.StatusError, `bind requires a "type" field`)
				continue
			}
			bt, ok := types[msg.Type]
			if !ok {
				emitSkip()
				continue
			}
			if msg.Format == "" {
				emitErr(nil, proto.OpBind, proto.StatusError, `bind requires a "format" field`)
				continue
			}
			bf, found := bt.formats[msg.Format]
			if !found {
				emitSkip()
				continue
			}
			if kinds := unsupportedKinds(msg.Schema, msg.Definitions); len(kinds) > 0 {
				unbind()
				emit(map[string]any{
					"op":       proto.OpBind,
					wireStatus: proto.StatusUnsupported,
					"kinds":    kinds,
				})
				continue
			}
			resolved, err := resolveRefs(msg.Schema, msg.Definitions)
			if err != nil {
				unbind()
				emitErr(nil, proto.OpBind, proto.StatusError, err.Error())
				continue
			}
			schema = resolved
			currentSerialize = bf.serializer
			currentDeserialize = bf.deserializer

			auditEnabled = msg.Audit
			currentSerHolder = bf.serHolder
			if currentSerHolder != nil {
				currentSerHolder.Enabled = auditEnabled
			}

			emit(map[string]any{
				"op":       proto.OpBind,
				wireStatus: proto.StatusOK,
			})

		case string(proto.OpSerialize):
			id := base.ID
			if currentSerialize == nil {
				if currentDeserialize != nil {
					emit(map[string]any{
						"id":     id,
						"op":     proto.OpSerialize,
						"status": proto.StatusSkipped,
						"reason": "direction not registered",
					})
				} else {
					emitErr(&id, proto.OpSerialize, proto.StatusError, "no serializer configured (call bind first)")
				}
				continue
			}
			var msg struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(line, &msg); err != nil {
				emitErr(&id, proto.OpSerialize, proto.StatusError, err.Error())
				continue
			}
			root, err := decodeValue(schema, msg.Data)
			if err != nil {
				emitErr(&id, proto.OpSerialize, proto.StatusError, err.Error())
				continue
			}
			b, err := currentSerialize(root)
			if err != nil {
				emitErr(&id, proto.OpSerialize, proto.StatusError, err.Error())
				continue
			}

			var audit map[string]any
			if auditEnabled {
				audit = serializeAudit(currentSerHolder, currentSerialize, root, b)
			}

			resp := map[string]any{
				"id":       id,
				"op":       proto.OpSerialize,
				wireStatus: proto.StatusOK,
				"hex":      hex.EncodeToString(b),
			}
			if len(audit) > 0 {
				resp["audit"] = audit
			}
			emit(resp)

		case string(proto.OpDeserialize):
			id := base.ID
			if currentDeserialize == nil {
				if currentSerialize != nil {
					emit(map[string]any{
						"id":     id,
						"op":     proto.OpDeserialize,
						"status": proto.StatusSkipped,
						"reason": "direction not registered",
					})
				} else {
					emitErr(&id, proto.OpDeserialize, proto.StatusError, "no deserializer configured (call bind first)")
				}
				continue
			}
			var msg struct {
				Hex string `json:"hex"`
			}
			if err := json.Unmarshal(line, &msg); err != nil {
				emitErr(&id, proto.OpDeserialize, proto.StatusError, err.Error())
				continue
			}
			b, err := hex.DecodeString(msg.Hex)
			if err != nil {
				emitErr(&id, proto.OpDeserialize, proto.StatusError, err.Error())
				continue
			}

			var bufSnapshot []byte
			if auditEnabled {
				bufSnapshot = bytes.Clone(b)
			}

			root, err := currentDeserialize(b)
			if err != nil {
				emitErr(&id, proto.OpDeserialize, proto.StatusError, err.Error())
				continue
			}

			var audit map[string]any
			if auditEnabled {
				root, audit = deserializeAudit(currentDeserialize, root, b, bufSnapshot)
			}

			data, err := encodeValue(schema, root)
			if err != nil {
				emitErr(&id, proto.OpDeserialize, proto.StatusError, err.Error())
				continue
			}

			resp := map[string]any{
				"id":       id,
				"op":       proto.OpDeserialize,
				wireStatus: proto.StatusOK,
				"data":     data,
			}
			if len(audit) > 0 {
				resp["audit"] = audit
			}
			emit(resp)

		case string(proto.OpExit):
			os.Exit(0)

		default:
			// Always answer: a silently dropped request would leave the runner
			// waiting for a response until its timeout.
			id := base.ID
			emitErr(&id, proto.Op(base.Op), proto.StatusError,
				fmt.Sprintf("unknown op %q", base.Op))
		}
	}
	if err := scanner.Err(); err != nil {
		panic(fmt.Sprintf("serify: read request: %v", err))
	}
}

// connectToRunner dials the runner and sends its token: the protocol needs a
// stream of its own, since anything the worker prints to stdout would corrupt
// it there.
func connectToRunner() net.Conn {
	addr, token := os.Getenv(proto.AddrEnv), os.Getenv(proto.TokenEnv)
	if addr == "" || token == "" {
		panic(fmt.Sprintf("serify: %s and %s are not set: a worker runs under the serify runner, which sets them",
			proto.AddrEnv, proto.TokenEnv))
	}
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		panic(fmt.Sprintf("serify: connect to the runner at %s: %v", addr, err))
	}
	if _, err := io.WriteString(conn, token+"\n"); err != nil {
		panic(fmt.Sprintf("serify: send the token to the runner: %v", err))
	}
	return conn
}
