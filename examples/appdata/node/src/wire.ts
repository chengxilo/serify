// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/**
 * Byte-level primitives shared by the models in this worker.
 *
 * Go is the --ref language and owns the layout these reproduce; see the comment
 * at the top of examples/appdata/go/wire.go.
 */

export function lenPrefixed(body: Buffer): Buffer {
  const len = Buffer.alloc(4);
  len.writeUInt32LE(body.length, 0);
  return Buffer.concat([len, body]);
}

export function lenPrefixedStr(s: string): Buffer {
  return lenPrefixed(Buffer.from(s, 'utf8'));
}
