// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"reflect"

	"github.com/chengxilo/serify/lib/go/serify"
)

// This file is the whole worker: it names the types it can handle and hands
// serify one serializer/deserializer pair per format. Everything else lives in
// the files beside it — those stand in for the types an application already
// owns, each carrying its own schema binding and byte layout.
//
// This is the --ref worker, so it registers every type in the suite. A type a
// worker does not register fails the run unless examples/appdata/cases/.serify
// declares it.
func main() {
	serify.Run(serify.Suite{
		Types: map[string]serify.Type{
			"customer": {
				Model: &CustomerRecord{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*CustomerRecord).MarshalBinary,
						Deserializer: (*CustomerRecord).UnmarshalBinary,
					},
					"json": {
						Serializer:   marshalJSON,
						Deserializer: unmarshalJSON,
					},
				},
			},
			"ledger": {
				Model: &LedgerEntry{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*LedgerEntry).MarshalBinary,
						Deserializer: (*LedgerEntry).UnmarshalBinary,
					},
				},
			},
			"order": {
				Model: &OrderRecord{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*OrderRecord).MarshalBinary,
						Deserializer: (*OrderRecord).UnmarshalBinary,
					},
				},
			},
			"telemetry": {
				Model: &TelemetryFrame{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*TelemetryFrame).MarshalBinary,
						Deserializer: (*TelemetryFrame).UnmarshalBinary,
					},
				},
			},
			"signals": {
				Model: &SignalCapture{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*SignalCapture).MarshalBinary,
						Deserializer: (*SignalCapture).UnmarshalBinary,
					},
				},
			},
			"stake": {
				Model: &Stake{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*Stake).MarshalBinary,
						Deserializer: (*Stake).UnmarshalBinary,
					},
				},
			},
			"notification": {
				Model: &NotificationRecord{},
				Formats: map[string]serify.Format{
					"binary": {
						Serializer:   (*NotificationRecord).MarshalBinary,
						Deserializer: (*NotificationRecord).UnmarshalBinary,
					},
				},
			},
		},
		Converters: map[reflect.Type]serify.Converter{
			reflect.TypeFor[Channel](): channelConverter,
		},
	})
}
