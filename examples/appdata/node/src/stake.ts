// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/**
 * `Stake` mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
 * container. An `int` reaches the model as a bigint and `bits` as the
 * boolean[] a list<bool> is; the layout is at the top of cases/stake.serify.
 */

import { Serify } from '@chengxilo/serify';

import { take } from './wire';

const UINT256_BYTES = 32;
const FLAG_COUNT = 8;
const TWO_256 = 1n << 256n;

// 32 little-endian bytes; a negative maps onto its residue mod 2^256, which is
// two's complement.
function int256LE(v: bigint): Buffer {
  let u = ((v % TWO_256) + TWO_256) % TWO_256;
  const b = Buffer.alloc(UINT256_BYTES);
  for (let i = 0; i < UINT256_BYTES; i++, u >>= 8n) b[i] = Number(u & 0xffn);
  return b;
}

function readInt256LE(b: Buffer, signed: boolean): bigint {
  let u = 0n;
  for (let i = UINT256_BYTES - 1; i >= 0; i--) u = (u << 8n) | BigInt(b[i]);
  return signed && u >= TWO_256 >> 1n ? u - TWO_256 : u;
}

// Least-significant first; a Bitlist adds one more 1 bit after the last, which
// carries its length.
function packBits(bits: boolean[], delimited: boolean): Buffer {
  const n = bits.length;
  const out = Buffer.alloc(delimited ? Math.floor(n / 8) + 1 : Math.ceil(n / 8));
  bits.forEach((bit, i) => { if (bit) out[i >> 3] |= 1 << (i % 8); });
  if (delimited) out[n >> 3] |= 1 << (n % 8);
  return out;
}

function unpackBits(b: Buffer, n: number): boolean[] {
  return Array.from({ length: n }, (_, i) => (b[i >> 3] & (1 << (i % 8))) !== 0);
}

// A Bitlist's length is the position of its highest set bit, which must sit in
// the last byte.
function unpackBitlist(b: Buffer): boolean[] {
  const last = b.length === 0 ? 0 : b[b.length - 1];
  if (last === 0) throw new Error('committee: a Bitlist must end in a byte holding its delimiter bit');
  return unpackBits(b, 8 * (b.length - 1) + (31 - Math.clz32(last)));
}

@Serify.Model()
export class Stake {
  @Serify.field() validator: bigint = 0n;
  @Serify.field() balance: bigint = 0n;
  @Serify.field() delta: bigint = 0n;
  @Serify.field() committee: boolean[] = [];
  @Serify.field() flags: boolean[] = [];

  marshal(): Buffer {
    if (this.balance < 0n || this.balance >= TWO_256) throw new Error(`balance ${this.balance} is not a uint256`);
    if (this.delta < -(TWO_256 >> 1n) || this.delta >= TWO_256 >> 1n) {
      throw new Error(`delta ${this.delta} is not a 256-bit signed integer`);
    }
    if (this.flags.length !== FLAG_COUNT) throw new Error(`flags: want ${FLAG_COUNT} bits, got ${this.flags.length}`);
    const head = Buffer.alloc(8);
    head.writeBigUInt64LE(this.validator, 0);
    const committee = packBits(this.committee, true);
    const len = Buffer.alloc(4);
    len.writeUInt32LE(committee.length, 0);
    return Buffer.concat([head, int256LE(this.balance), int256LE(this.delta), len, committee, packBits(this.flags, false)]);
  }

  static unmarshal(data: Buffer): Stake {
    const s = new Stake();
    let pos = 0;
    s.validator = take(data, pos, 8).readBigUInt64LE(0); pos += 8;
    s.balance = readInt256LE(take(data, pos, UINT256_BYTES), false); pos += UINT256_BYTES;
    s.delta = readInt256LE(take(data, pos, UINT256_BYTES), true); pos += UINT256_BYTES;
    const n = take(data, pos, 4).readUInt32LE(0); pos += 4;
    s.committee = unpackBitlist(take(data, pos, n)); pos += n;
    s.flags = unpackBits(take(data, pos, 1), FLAG_COUNT); pos += 1;
    if (pos !== data.length) throw new Error(`${data.length - pos} trailing bytes`);
    return s;
  }
}
