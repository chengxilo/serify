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

/**
 * The n bytes at off. `subarray` would quietly return fewer at the end of the
 * input, so a truncated field would decode instead of failing.
 */
export function take(buf: Buffer, off: number, n: number): Buffer {
  if (off + n > buf.length) throw new Error('truncated');
  return buf.subarray(off, off + n);
}

/** A cursor over the input buffer that refuses to read past its end. */
export class Reader {
  off = 0;
  constructor(readonly buf: Buffer) {}

  take(n: number): Buffer {
    const b = take(this.buf, this.off, n);
    this.off += n;
    return b;
  }

  u8(): number { return this.take(1)[0]; }
  u32(): number { return this.take(4).readUInt32LE(0); }
  bytes(): Buffer { return Buffer.from(this.take(this.u32())); } // copy: a subarray aliases
  str(): string { return this.take(this.u32()).toString('utf8'); }
}
