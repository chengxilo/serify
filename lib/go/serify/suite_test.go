// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package serify

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type simpleMsg struct {
	X uint32
	Y string
}

func encodeSimple(m *simpleMsg) []byte {
	buf := binary.LittleEndian.AppendUint32(nil, m.X)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(m.Y)))
	return append(buf, m.Y...)
}

func decodeSimple(m *simpleMsg, b []byte) error {
	if len(b) < 8 {
		return errors.New("too short")
	}
	m.X = binary.LittleEndian.Uint32(b[:4])
	n := int(binary.LittleEndian.Uint32(b[4:8]))
	if len(b) < 8+n {
		return errors.New("truncated")
	}
	m.Y = string(b[8 : 8+n])
	return nil
}

func TestBuildSerializer_SimpleStruct(t *testing.T) {
	ser, _, err := buildSerializer(&simpleMsg{}, func(m *simpleMsg) ([]byte, error) {
		return encodeSimple(m), nil
	}, nil)
	require.NoError(t, err)
	b, err := ser(MapOf("x", uint32(0xDEAD), "y", "hello"))
	require.NoError(t, err)
	assert.Equal(t, encodeSimple(&simpleMsg{X: 0xDEAD, Y: "hello"}), b)
}

func TestBuildDeserializer(t *testing.T) {
	factory := func(b []byte) (*simpleMsg, error) {
		m := &simpleMsg{}
		return m, decodeSimple(m, b)
	}
	for name, fn := range map[string]any{"in place": decodeSimple, "factory": factory} {
		t.Run(name, func(t *testing.T) {
			des, err := parseDeserializer(&simpleMsg{}, fn, nil)
			require.NoError(t, err)
			fm, err := des(encodeSimple(&simpleMsg{X: 0xBEEF, Y: "world"}))
			require.NoError(t, err)
			assert.Equal(t, MapOf("x", uint32(0xBEEF), "y", "world"), fm)
		})
	}
}

func TestBuild_BadSignature(t *testing.T) {
	serializers := map[string]any{
		"nil":              nil,
		"not func":         "hello",
		"wrong param type": func(_ string) ([]byte, error) { return nil, nil },
		"two params":       func(_ *simpleMsg, _ int) ([]byte, error) { return nil, nil },
		"bad return":       func(_ *simpleMsg) int { return 0 },
	}
	for name, fn := range serializers {
		t.Run("serializer/"+name, func(t *testing.T) {
			_, _, err := buildSerializer(&simpleMsg{}, fn, nil)
			assert.Error(t, err)
		})
	}
	deserializers := map[string]any{
		"nil":               nil,
		"not func":          42,
		"no inputs":         func() error { return nil },
		"wrong first param": func(_ string, _ []byte) error { return nil },
	}
	for name, fn := range deserializers {
		t.Run("deserializer/"+name, func(t *testing.T) {
			_, err := parseDeserializer(&simpleMsg{}, fn, nil)
			assert.Error(t, err)
		})
	}
}
