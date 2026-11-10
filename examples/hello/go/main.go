// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/binary"
	"errors"

	"github.com/chengxilo/serify/lib/go/serify"
)

// User is the type under test. Each tag names a field of User in ../cases/user.serify.
type User struct {
	ID     uint32 `serify:"id"`
	Name   string `serify:"name"`
	Active bool   `serify:"active"`
}

// serify does not prescribe a byte layout; it checks that every worker produces
// the same one. This example's:
//
//	id      u32, little-endian
//	name    u32 byte length, then the UTF-8 bytes
//	active  u8, 0 or 1

var errTruncated = errors.New("truncated")

func (u *User) Marshal() ([]byte, error) {
	buf := binary.LittleEndian.AppendUint32(nil, u.ID)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(u.Name)))
	buf = append(buf, u.Name...)
	if u.Active {
		return append(buf, 1), nil
	}
	return append(buf, 0), nil
}

func (u *User) Unmarshal(data []byte) error {
	if len(data) < 8 {
		return errTruncated
	}
	u.ID = binary.LittleEndian.Uint32(data)
	n := int(binary.LittleEndian.Uint32(data[4:]))
	data = data[8:]
	if len(data) < n+1 {
		return errTruncated
	}
	u.Name = string(data[:n])
	u.Active = data[n] != 0
	return nil
}

func main() {
	serify.Run(serify.Suite{
		Types: map[string]serify.Type{
			"user": {
				Model: &User{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*User).Marshal,
						Deserializer: (*User).Unmarshal,
					},
				},
			},
		},
	})
}
