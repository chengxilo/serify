// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/**
 * Node example worker.
 *
 * This file is the whole worker: it names the types it can handle, one
 * serializer/deserializer pair per format. Everything else lives in the modules
 * beside it — those stand in for the types an application already owns, each
 * carrying its own schema binding and byte layout.
 *
 * This worker registers every type in the suite.
 */

import { runSuite, type } from '@chengxilo/serify';

import { CustomerRecord } from './customer';
import { LedgerEntry } from './ledger';
import { NotificationRecord } from './notification';
import { OrderRecord } from './order';
import { SignalCapture } from './signals';
import { Stake } from './stake';
import { TelemetryFrame } from './telemetry';

/**
 * The one format each of these models carries: its own byte layout. serify
 * converts FieldMap <-> model, so marshal/unmarshal speak the model alone.
 */
function binary<T extends { marshal(): Buffer }>(
  model: { new (): T; unmarshal(data: Buffer): T },
) {
  return type(model, {
    binary: {
      serialize: (m: T) => m.marshal(),
      deserialize: (data: Buffer) => model.unmarshal(data),
    },
  });
}

runSuite({
  customer: type(CustomerRecord, {
    binary: {
      serialize: (c: CustomerRecord) => c.marshal(),
      deserialize: (d: Buffer) => CustomerRecord.unmarshal(d),
    },
    json: {
      serialize: (c: CustomerRecord) => c.toJSON(),
      deserialize: (d: Buffer) => CustomerRecord.fromJSON(d),
    },
  }),
  ledger: binary(LedgerEntry),
  order: binary(OrderRecord),
  signals: binary(SignalCapture),
  stake: binary(Stake),
  notification: binary(NotificationRecord),
  telemetry: binary(TelemetryFrame),
});
