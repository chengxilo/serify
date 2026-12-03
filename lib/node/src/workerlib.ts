// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

﻿import * as net from 'net';
import * as readline from 'readline';
import * as process from 'process';
import { detectZeroCopy, dictDiffs } from './audit';

// FieldMap

export class FieldMap {
  readonly _fields: Map<string, unknown> = new Map();

  getU8(key: string): number    { return this._fields.get(key) as number; }
  getU16(key: string): number   { return this._fields.get(key) as number; }
  getU32(key: string): number   { return this._fields.get(key) as number; }
  getU64(key: string): bigint   { return this._fields.get(key) as bigint; }
  getI8(key: string): number    { return this._fields.get(key) as number; }
  getI16(key: string): number   { return this._fields.get(key) as number; }
  getI32(key: string): number   { return this._fields.get(key) as number; }
  getI64(key: string): bigint   { return this._fields.get(key) as bigint; }
  getF32(key: string): number   { return this._fields.get(key) as number; }
  getF64(key: string): number   { return this._fields.get(key) as number; }
  getBool(key: string): boolean { return this._fields.get(key) as boolean; }
  getString(key: string): string { return this._fields.get(key) as string; }
  getBytes(key: string): Buffer  { return this._fields.get(key) as Buffer; }
  getListString(key: string): string[] { return this._fields.get(key) as string[]; }
  getOptionalString(key: string): string | null { return (this._fields.get(key) ?? null) as string | null; }
  getStruct(key: string): FieldMap | null { return (this._fields.get(key) ?? null) as FieldMap | null; }
  getListStruct(key: string): FieldMap[] { return (this._fields.get(key) ?? []) as FieldMap[]; }
  getOptionalStruct(key: string): FieldMap | null { return (this._fields.get(key) ?? null) as FieldMap | null; }
  /**
   * An `optional<T>` of any element type: the value, or null when the case data
   * carried a null. getOptionalString and getOptionalStruct are just the named
   * spellings of this; every other element type — `optional<uint32>`,
   * `optional<float64>` — goes through here rather than needing an accessor of
   * its own.
   */
  getOptional<T>(key: string): T | null { return (this._fields.get(key) ?? null) as T | null; }
  getListU8(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListU16(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListU32(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListU64(key: string): bigint[] { return (this._fields.get(key) ?? []) as bigint[]; }
  getListU128(key: string): bigint[] { return (this._fields.get(key) ?? []) as bigint[]; }
  getListI8(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListI16(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListI32(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListI64(key: string): bigint[] { return (this._fields.get(key) ?? []) as bigint[]; }
  getListI128(key: string): bigint[] { return (this._fields.get(key) ?? []) as bigint[]; }
  getListF32(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListF64(key: string): number[] { return (this._fields.get(key) ?? []) as number[]; }
  getListBool(key: string): boolean[] { return (this._fields.get(key) ?? []) as boolean[]; }
  getListBytes(key: string): Buffer[] { return (this._fields.get(key) ?? []) as Buffer[]; }
  getMap(key: string): Map<string, unknown> { return (this._fields.get(key) ?? new Map()) as Map<string, unknown>; }

  setU8(key: string, v: number)    { this._fields.set(key, v); }
  setU16(key: string, v: number)   { this._fields.set(key, v); }
  setU32(key: string, v: number)   { this._fields.set(key, v); }
  setU64(key: string, v: bigint)   { this._fields.set(key, v); }
  setI8(key: string, v: number)    { this._fields.set(key, v); }
  setI16(key: string, v: number)   { this._fields.set(key, v); }
  setI32(key: string, v: number)   { this._fields.set(key, v); }
  setI64(key: string, v: bigint)   { this._fields.set(key, v); }
  setF32(key: string, v: number)   { this._fields.set(key, v); }
  setF64(key: string, v: number)   { this._fields.set(key, v); }
  setBool(key: string, v: boolean)  { this._fields.set(key, v); }
  setString(key: string, v: string) { this._fields.set(key, v); }
  setBytes(key: string, v: Buffer)   { this._fields.set(key, v); }
  setListString(key: string, v: string[]) { this._fields.set(key, v); }
  setOptionalString(key: string, v: string | null) { this._fields.set(key, v); }
  setStruct(key: string, v: FieldMap) { this._fields.set(key, v); }
  setListStruct(key: string, v: FieldMap[]) { this._fields.set(key, v); }
  setOptionalStruct(key: string, v: FieldMap | null) { this._fields.set(key, v); }
  setListU8(key: string, v: number[]) { this._fields.set(key, v); }
  setListU16(key: string, v: number[]) { this._fields.set(key, v); }
  setListU32(key: string, v: number[]) { this._fields.set(key, v); }
  setListU64(key: string, v: bigint[]) { this._fields.set(key, v); }
  setListU128(key: string, v: bigint[]) { this._fields.set(key, v); }
  setListI8(key: string, v: number[]) { this._fields.set(key, v); }
  setListI16(key: string, v: number[]) { this._fields.set(key, v); }
  setListI32(key: string, v: number[]) { this._fields.set(key, v); }
  setListI64(key: string, v: bigint[]) { this._fields.set(key, v); }
  setListI128(key: string, v: bigint[]) { this._fields.set(key, v); }
  setListF32(key: string, v: number[]) { this._fields.set(key, v); }
  setListF64(key: string, v: number[]) { this._fields.set(key, v); }
  setListBool(key: string, v: boolean[]) { this._fields.set(key, v); }
  setListBytes(key: string, v: Buffer[]) { this._fields.set(key, v); }
  setMap(key: string, v: Map<string, unknown>) { this._fields.set(key, v); }

  /** Store a sum value: the active variant's tag and payload (null for a unit variant). */
  setVariant(key: string, tag: string, value: unknown) { this._fields.set(key, new Variant(tag, value)); }

  /** Read the sum value stored at key. */
  getVariant(key: string): Variant {
    const v = this._fields.get(key);
    if (!(v instanceof Variant)) {
      throw new Error(`field "${key}" is not a variant`);
    }
    return v;
  }
}

/**
 * One arm of a sum: a tag and its decoded payload (null for a unit variant).
 * A sum field stores a Variant.
 */
export class Variant {
  constructor(readonly tag: string, readonly value: unknown = null) {}
}

/**
 * The present value of an option whose element is itself an option, so that
 * some(none) stays apart from none: an option<option<T>> holds null,
 * new Some(null) or new Some(x). Every other option holds its value bare.
 */
export class Some {
  constructor(readonly value: unknown) {}
}

// Schema

/** A schema node: a named field, or, named "", the type under test. */
export interface SchemaField {
  name: string;
  type: string;
  fields?: SchemaField[];
  variants?: SchemaVariant[];
  tags?: Record<string, string>;
  /** The key's own schema, for a map or an omap that travels as [key, value] entries. */
  key?: SchemaField;
}

/** One arm of a sum: a tag and its payload schema (null for a unit variant). */
export interface SchemaVariant {
  name: string;
  payload?: SchemaField | null;
}

function parseSchemaFields(arr: unknown[]): SchemaField[] {
  return (arr || []).map((f: unknown) => parseSchemaNode(f, (f as Record<string, unknown>)['name'] as string));
}

/** Parses the bind message's schema node: the type under test, which has no name. */
export function parseSchemaNode(f: unknown, name = ''): SchemaField {
  const o = f as Record<string, unknown>;
  return {
    name,
    type:     o['type'] as string,
    fields:   parseSchemaFields((o['fields'] as unknown[]) || []),
    variants: parseSchemaVariants((o['variants'] as unknown[]) || []),
    tags:     (o['tags'] as Record<string, string>) || {},
    key:      o['key'] ? parseSchemaNode(o['key']) : undefined,
  };
}

function parseSchemaVariants(arr: unknown[]): SchemaVariant[] {
  return (arr || []).map((v: unknown) => {
    const o = v as Record<string, unknown>;
    const payload = o['payload'] as Record<string, unknown> | undefined | null;
    return {
      name:    o['name'] as string,
      payload: payload ? parseSchemaFields([payload])[0] : null,
    };
  });
}

/** Every kind this library implements: the names a schema type string starts with. */
const KINDS = new Set([
  'uint8', 'uint16', 'uint32', 'uint64', 'uint128', 'int8', 'int16', 'int32', 'int64', 'int128',
  'float32', 'float64', 'bool', 'string', 'bytes', 'struct', 'optional', 'list', 'array', 'map',
  'enum', 'sum', 'int', 'bits', 'float16', 'bfloat16', 'set', 'bag', 'omap', 'ref',
]);

/** Splits on every comma not nested inside <> or []. */
function splitTopLevel(s: string): string[] {
  const parts: string[] = [];
  let depth = 0, start = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === '<' || c === '[') depth++;
    else if (c === '>' || c === ']') depth--;
    else if (c === ',' && depth === 0) { parts.push(s.slice(start, i)); start = i + 1; }
  }
  parts.push(s.slice(start));
  return parts;
}

/**
 * Every kind in the schema this library does not implement, sorted. An
 * unknown kind's parameters are not looked into, since nothing here knows
 * their shape. Exported for the library's own tests.
 */
export function unsupportedKinds(schema: SchemaField): string[] {
  const missing = new Set<string>();
  const typ = (t: string): void => {
    const open = t.indexOf('<');
    const base = open < 0 ? t : t.slice(0, open);
    if (!KINDS.has(base)) { missing.add(base); return; }
    if (open < 0 || base === 'enum' || base === 'sum' || base === 'ref') return;
    const params = splitTopLevel(t.slice(open + 1, t.endsWith('>') ? -1 : undefined));
    for (const p of base === 'array' ? params.slice(0, 1) : params) typ(p.trim());
  };
  const field = (sf: SchemaField): void => {
    typ(sf.type);
    for (const f of sf.fields ?? []) field(f);
    for (const v of sf.variants ?? []) if (v.payload) field(v.payload);
    if (sf.key) field(sf.key);
  };
  field(schema);
  return [...missing].sort();
}

function findSchemaVariant(sf: SchemaField, tag: string): SchemaVariant {
  const sv = (sf.variants || []).find(v => v.name === tag);
  if (!sv) throw new Error(`unknown variant "${tag}"`);
  return sv;
}

// 16-bit floats. A float16 is rounded by hand, the way the Go and Rust
// libraries do it; a bfloat16 is a float32's top 16 bits.

function halfBits(v: unknown): number {
  const b = Buffer.from(v as string, 'hex');
  if (b.length !== 2) throw new Error(`expected 2 bytes of hex, got ${JSON.stringify(v)}`);
  return b.readUInt16LE(0);
}

function halfHex(bits: number): string {
  const b = Buffer.alloc(2);
  b.writeUInt16LE(bits, 0);
  return b.toString('hex');
}

function roundShift(m: bigint, s: bigint): bigint {
  if (s > 63n) return 0n;
  const q = m >> s, rem = m & ((1n << s) - 1n), half = 1n << (s - 1n);
  return rem > half || (rem === half && (q & 1n) === 1n) ? q + 1n : q;
}

/** x rounded to the nearest float16, ties to even; a NaN is made quiet. Exported for the tests. */
export function float16Bits(x: number): number {
  const view = new DataView(new ArrayBuffer(8));
  view.setFloat64(0, x);
  const b = view.getBigUint64(0);
  const sign = Number(b >> 63n) << 15;
  const exp = Number((b >> 52n) & 0x7ffn);
  const mant = b & ((1n << 52n) - 1n);
  const inf = sign | 0x7c00;
  if (exp === 0x7ff) return mant === 0n ? inf : inf | Number(mant >> 42n) | 0x200;
  if (exp === 0) return sign;
  const m = mant | (1n << 52n);
  let e = exp - 1023 + 15;
  if (e <= 0) return sign | Number(roundShift(m, 42n + BigInt(1 - e)));
  let r = roundShift(m, 42n);
  if (r === 1n << 11n) { r >>= 1n; e++; }
  return e >= 31 ? inf : sign | (e << 10) | Number(r & 0x3ffn);
}

/** The value a float16 holds, exactly. Exported for the tests. */
export function float16Value(bits: number): number {
  const e = (bits >> 10) & 0x1f, m = bits & 0x3ff;
  let x: number;
  if (e === 31 && m === 0) x = Infinity;
  else if (e === 31) {
    const view = new DataView(new ArrayBuffer(8));
    view.setBigUint64(0, (0x7ffn << 52n) | (BigInt(m) << 42n));
    x = view.getFloat64(0);
  } else x = e === 0 ? m * 2 ** -24 : (m | 0x400) * 2 ** (e - 25);
  return bits & 0x8000 ? -x : x;
}

/** x rounded to the nearest bfloat16, ties to even; a NaN is made quiet. Exported for the tests. */
export function bfloat16Bits(x: number): number {
  const view = new DataView(new ArrayBuffer(4));
  view.setFloat32(0, x);
  const bits = view.getUint32(0);
  if ((bits & 0x7fffffff) > 0x7f800000) return (bits >>> 16) | 0x0040;
  return ((bits + 0x7fff + ((bits >>> 16) & 1)) >>> 16) & 0xffff;
}

/** The value a bfloat16 holds, exactly. Exported for the tests. */
export function bfloat16Value(bits: number): number {
  const view = new DataView(new ArrayBuffer(4));
  view.setUint32(0, bits << 16 >>> 0);
  return view.getFloat32(0);
}

// JSON decode/encode

/** Reads the one-key object a sum, an option or an enum travels as. */
function singleTag(v: unknown): [string, unknown] {
  if (v === null || typeof v !== 'object' || Array.isArray(v) || Object.keys(v).length !== 1) {
    throw new Error(`expected a one-key object, got ${JSON.stringify(v)}`);
  }
  const [tag] = Object.keys(v);
  return [tag, (v as Record<string, unknown>)[tag]];
}

/**
 * Decodes the "data" of a request, a value of the type under test: a FieldMap
 * for a record, a Variant for a sum, the arm's name for an enum.
 */
export function decodeValue(root: SchemaField, data: unknown): unknown {
  const tmp = new FieldMap();
  decodeField(tmp, root, data);
  return tmp._fields.get(root.name);
}

/** The inverse of decodeValue. */
export function encodeValue(root: SchemaField, v: unknown): unknown {
  return encodeField(root, v);
}

export function decodeFieldMap(data: Record<string, unknown>, schema: SchemaField[]): FieldMap {
  const fm = new FieldMap();
  for (const sf of schema) {
    const v = data[sf.name];
    if (v === undefined) continue;
    decodeField(fm, sf, v);
  }
  return fm;
}

// What each ref<Name> in the bound schema stands for, from the bind message's
// definitions. The worker loop binds one schema at a time, so only the bound
// schema's definitions are ever in use.
let definitions: Record<string, SchemaField> = {};

/** Makes defs the definitions refs resolve against. Exported for the tests. */
export function setDefinitions(defs: Record<string, unknown>): void {
  definitions = Object.fromEntries(Object.entries(defs).map(([k, v]) => [k, parseSchemaNode(v)]));
}

/** A node whose type is ref<Name> stands for the definition Name, under its own name. */
function resolveRef(sf: SchemaField): SchemaField {
  if (!sf.type.startsWith('ref<')) return sf;
  const def = definitions[sf.type.slice(4, -1)];
  if (!def) throw new Error(`${sf.type} refers to a definition the bind message does not hold`);
  return { ...def, name: sf.name };
}

function decodeField(fm: FieldMap, node: SchemaField, v: unknown): void {
  const sf = resolveRef(node);
  const name = sf.name;
  const typ  = sf.type;
  if (typ === 'uint8')  { fm.setU8(name, Number(v)); return; }
  if (typ === 'uint16') { fm.setU16(name, Number(v)); return; }
  if (typ === 'uint32') { fm.setU32(name, Number(v)); return; }
  if (typ === 'uint64' || typ === 'uint128') { fm.setU64(name, BigInt(v as string)); return; }
  if (typ === 'int8')  { fm.setI8(name, Number(v)); return; }
  if (typ === 'int16') { fm.setI16(name, Number(v)); return; }
  if (typ === 'int32') { fm.setI32(name, Number(v)); return; }
  if (typ === 'int64' || typ === 'int128') { fm.setI64(name, BigInt(v as string)); return; }
  if (typ === 'float32') {
    fm.setF32(name, Buffer.from(v as string, 'hex').readFloatLE(0)); return;
  }
  if (typ === 'float64') {
    fm.setF64(name, Buffer.from(v as string, 'hex').readDoubleLE(0)); return;
  }
  // float16 and bfloat16 are held as the number that holds every value of
  // either exactly.
  if (typ === 'float16') { fm._fields.set(name, float16Value(halfBits(v))); return; }
  if (typ === 'bfloat16') { fm._fields.set(name, bfloat16Value(halfBits(v))); return; }
  if (typ === 'bool')   { fm.setBool(name, Boolean(v)); return; }
  if (typ === 'string') { fm.setString(name, String(v)); return; }
  if (typ === 'bytes')  { fm.setBytes(name, Buffer.from(v as string, 'hex')); return; }
  // int: a decimal string of any size, held as a bigint.
  if (typ === 'int') {
    if (typeof v !== 'string' || !/^-?\d+$/.test(v)) throw new Error(`int must be a decimal string, got ${JSON.stringify(v)}`);
    fm._fields.set(name, BigInt(v));
    return;
  }
  // bits: a string of 0 and 1, held as the boolean[] a list<bool> is.
  if (typ === 'bits') {
    if (typeof v !== 'string' || !/^[01]*$/.test(v)) throw new Error(`bits must be a string of 0 and 1, got ${JSON.stringify(v)}`);
    fm._fields.set(name, Array.from(v, c => c === '1'));
    return;
  }
  if (typ === 'struct') {
    fm.setStruct(name, decodeFieldMap(v as Record<string, unknown>, sf.fields || [])); return;
  }
  if (typ.startsWith('list<')) {
    const elem = typ.slice(5, -1);
    decodeList(fm, sf, elem, v as unknown[]);
    return;
  }
  // Held as the list it travels as; the order is the runner's to ignore.
  if (typ.startsWith('set<') || typ.startsWith('bag<')) {
    decodeList(fm, sf, typ.slice(4, -1), v as unknown[]);
    return;
  }
  if (sf.key) { fm._fields.set(name, decodeEntries(sf, v)); return; }
  if (typ.startsWith('optional<')) {
    const elem = typ.slice(9, -1);
    decodeOptional(fm, sf, elem, v);
    return;
  }
  if (typ.startsWith('array<')) {
    // An array<T,N> is a list whose length the schema fixes, so it shares
    // decodeList outright and adds only the length check.
    const [elem, n] = splitArrayType(typ);
    decodeList(fm, sf, elem, v as unknown[]);
    const got = (fm._fields.get(name) as unknown[]).length;
    if (got !== n) throw new Error(`array ${name}: expected ${n} elements, got ${got}`);
    return;
  }
  // enum<a,b,c>: {arm: null}, like a sum's unit arm, held as the arm's name.
  if (typ.startsWith('enum<')) {
    const [arm, payload] = singleTag(v);
    if (payload !== null) throw new Error(`enum arm "${arm}" carries ${JSON.stringify(payload)}, not null`);
    if (!typ.slice(5, -1).split(',').map(a => a.trim()).includes(arm)) {
      throw new Error(`"${arm}" is not an arm of ${typ}`);
    }
    fm.setString(name, arm);
    return;
  }
  if (typ.startsWith('sum<')) { decodeSum(fm, sf, v); return; }
  if (typ.startsWith('map<')) {
    const [, valType] = splitMapTypes(typ);
    fm.setMap(name, decodeMap(valType, sf.fields || [], v as Record<string, unknown>)); return;
  }
  // Falling off the end would leave the field absent from the FieldMap,
  // surfacing far downstream as a missing value.
  throw new Error(`unknown type "${typ}"`);
}

/**
 * Decode a sum wire value {tag: payload} (payload null for a unit variant)
 * into a Variant, decoding the payload per the variant's own schema.
 */
function decodeSum(fm: FieldMap, sf: SchemaField, v: unknown): void {
  const [tag, payload] = singleTag(v);
  const sv = findSchemaVariant(sf, tag);
  if (!sv.payload) {
    if (payload !== null) throw new Error(`variant "${tag}" carries nothing, got ${JSON.stringify(payload)}`);
    fm.setVariant(sf.name, tag, null);
    return;
  }
  const inner = new FieldMap();
  decodeField(inner, sv.payload, payload);
  fm.setVariant(sf.name, tag, inner._fields.get(sv.payload.name));
}

/** The schemas of an entry's key and value, named "k" and "v". */
function entrySchemas(sf: SchemaField): [SchemaField, SchemaField] {
  const [, valType] = splitMapTypes(sf.type);
  return [{ ...sf.key!, name: 'k' }, { name: 'v', type: valType, fields: sf.fields }];
}

/**
 * An omap, or a map whose key no JSON object can carry, travels as [key, value]
 * entries and is held as an array of [key, value] pairs, in order.
 */
function decodeEntries(sf: SchemaField, v: unknown): Array<[unknown, unknown]> {
  const [keySf, valSf] = entrySchemas(sf);
  return (v as unknown[]).map((pair, i) => {
    if (!Array.isArray(pair) || pair.length !== 2) {
      throw new Error(`[${i}]: an entry is a [key, value] pair, got ${JSON.stringify(pair)}`);
    }
    const tmp = new FieldMap();
    decodeField(tmp, keySf, pair[0]);
    decodeField(tmp, valSf, pair[1]);
    return [tmp._fields.get('k'), tmp._fields.get('v')];
  });
}

function encodeEntries(sf: SchemaField, v: unknown): unknown[] {
  const [keySf, valSf] = entrySchemas(sf);
  return (v as Array<[unknown, unknown]>).map(([k, x]) => [encodeField(keySf, k), encodeField(valSf, x)]);
}

function splitMapTypes(typ: string): [string, string] {
  const inner = typ.slice(typ.indexOf('<') + 1, -1);
  let depth = 0;
  for (let i = 0; i < inner.length; i++) {
    if (inner[i] === '<' || inner[i] === '[') depth++;
    else if (inner[i] === '>' || inner[i] === ']') depth--;
    else if (inner[i] === ',' && depth === 0) {
      return [inner.slice(0, i).trim(), inner.slice(i + 1).trim()];
    }
  }
  return ['', inner.trim()];
}

/**
 * Every value goes through decodeField, so a map supports exactly the value
 * types a bare field does.
 */
function decodeMap(valType: string, nestedSchema: SchemaField[], obj: Record<string, unknown>): Map<string, unknown> {
  const valSf: SchemaField = { name: 'v', type: valType, fields: nestedSchema };
  const m = new Map<string, unknown>();
  for (const [k, item] of Object.entries(obj)) {
    const tmp = new FieldMap();
    try {
      decodeField(tmp, valSf, item);
    } catch (e) {
      throw new Error(`[${JSON.stringify(k)}]: ${(e as Error).message}`);
    }
    m.set(k, tmp._fields.get('v'));
  }
  return m;
}

/**
 * Element types a list may carry: every scalar, plus a nested struct.
 */
const LIST_ELEMS = new Set([
  'uint8', 'uint16', 'uint32', 'uint64', 'uint128',
  'int8', 'int16', 'int32', 'int64', 'int128',
  'float32', 'float64', 'bool', 'string', 'bytes', 'int', 'bits', 'float16', 'bfloat16',
  'struct',
]);

/**
 * Decodes every element through decodeField, so a list supports exactly the
 * element types a bare field does.
 */
/** Split "array<T,N>" into its element type and length. */
function splitArrayType(typ: string): [string, number] {
  const inner = typ.slice(6, -1);
  const comma = inner.lastIndexOf(',');
  return [inner.slice(0, comma).trim(), parseInt(inner.slice(comma + 1).trim(), 10)];
}

function decodeList(fm: FieldMap, listSf: SchemaField, elemType: string, arr: unknown[]): void {
  const resolved = resolveRef({ name: listSf.name, type: elemType, fields: listSf.fields });
  const elem = resolved.type;
  const sf: SchemaField = { ...listSf, fields: resolved.fields };
  if (!LIST_ELEMS.has(elem)) throw new Error(`unsupported list element type "${elem}"`);
  if (elem === 'struct') {
    fm.setListStruct(sf.name, arr.map(item =>
      decodeFieldMap(item as Record<string, unknown>, sf.fields || [])
    ));
    return;
  }
  const elemSf: SchemaField = { name: 'e', type: elem, fields: sf.fields };
  fm._fields.set(sf.name, arr.map((item, i) => {
    const tmp = new FieldMap();
    try {
      decodeField(tmp, elemSf, item);
    } catch (e) {
      throw new Error(`[${i}]: ${(e as Error).message}`);
    }
    return tmp._fields.get('e');
  }));
}

function decodeOptional(fm: FieldMap, sf: SchemaField, elem: string, tagged: unknown): void {
  const [tag, v] = singleTag(tagged);
  if (tag !== 'none' && tag !== 'some') throw new Error(`an option is none or some, not "${tag}"`);
  if (tag === 'none') {
    if (v !== null) throw new Error(`option none carries ${JSON.stringify(v)}, not null`);
    fm._fields.set(sf.name, null); return;
  }
  if (elem.startsWith('optional<')) {
    const inner = new FieldMap();
    decodeField(inner, { name: sf.name, type: elem, fields: sf.fields }, v);
    fm._fields.set(sf.name, new Some(inner._fields.get(sf.name)));
    return;
  }
  switch (elem) {
    case 'string': fm.setOptionalString(sf.name, String(v)); return;
    case 'struct':
      fm.setOptionalStruct(sf.name, decodeFieldMap(v as Record<string, unknown>, sf.fields || [])); return;
    default: {
      const inner = new FieldMap();
      decodeField(inner, { name: sf.name, type: elem, fields: sf.fields }, v);
      fm._fields.set(sf.name, inner._fields.get(sf.name));
      return;
    }
  }
}

export function encodeFieldMap(fm: FieldMap, schema: SchemaField[]): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const sf of schema) {
    const v = fm._fields.get(sf.name);
    if (v === undefined) continue;
    out[sf.name] = encodeField(sf, v);
  }
  return out;
}

function encodeField(node: SchemaField, v: unknown): unknown {
  const sf = resolveRef(node);
  const typ = sf.type;
  // A bigint would reach JSON.stringify, which refuses it, so narrow first: at
  // 32 bits or less the value always fits a JS number exactly.
  if (typ === 'uint8' || typ === 'uint16' || typ === 'uint32' || typ === 'int8' || typ === 'int16' || typ === 'int32') {
    return typeof v === 'bigint' ? Number(v) : v;
  }
  if (typ === 'uint64' || typ === 'uint128' || typ === 'int64' || typ === 'int128' || typ === 'int') {
    // A number is accepted, but only where it still holds the value exactly.
    if (typeof v === 'number' && !Number.isSafeInteger(v)) {
      throw new Error(
        `serify: ${v} for field "${sf.name}" is ${typ} but arrived as a JS number that ` +
        `cannot hold it exactly; use a bigint to keep full precision`);
    }
    return (v as bigint | number).toString();
  }
  // Number() so a field that arrived as a bigint still encodes: the width is
  // the schema's to decide, and a caller writing 1n for a float is not wrong.
  if (typ === 'float32') { const b = Buffer.alloc(4); b.writeFloatLE(Number(v), 0); return b.toString('hex'); }
  if (typ === 'float64') { const b = Buffer.alloc(8); b.writeDoubleLE(Number(v), 0); return b.toString('hex'); }
  if (typ === 'float16')  return halfHex(float16Bits(Number(v)));
  if (typ === 'bfloat16') return halfHex(bfloat16Bits(Number(v)));
  if (typ === 'bool')   return v;
  if (typ === 'string') return v;
  if (typ === 'bytes')  return (v as Buffer).toString('hex');
  if (typ === 'bits')   return (v as boolean[]).map(b => (b ? '1' : '0')).join('');
  if (typ === 'struct') return encodeFieldMap(v as FieldMap, sf.fields || []);
  if (typ.startsWith('list<')) {
    const elem = typ.slice(5, -1);
    return encodeList(sf, elem, v as unknown[]);
  }
  if (typ.startsWith('set<') || typ.startsWith('bag<')) return encodeList(sf, typ.slice(4, -1), v as unknown[]);
  if (sf.key) return encodeEntries(sf, v);
  if (typ.startsWith('optional<')) {
    const elem = typ.slice(9, -1);
    return encodeOptional(sf, elem, v);
  }
  if (typ.startsWith('array<')) {
    const [elem] = splitArrayType(typ);
    return encodeList(sf, elem, v as unknown[]);
  }
  if (typ.startsWith('enum<')) return { [v as string]: null };
  if (typ.startsWith('sum<')) return encodeSum(sf, v);
  if (typ.startsWith('map<')) {
    const [, valType] = splitMapTypes(typ);
    return encodeMap(valType, sf.fields || [], v as Map<string, unknown>);
  }
  throw new Error(`unknown type "${typ}"`);
}

/** Inverse of decodeSum: a Variant becomes {tag: payload}. */
function encodeSum(sf: SchemaField, v: unknown): unknown {
  if (!(v instanceof Variant)) {
    throw new Error(`expected a Variant for sum field "${sf.name}"`);
  }
  const sv = findSchemaVariant(sf, v.tag);
  if (!sv.payload) return { [v.tag]: null };
  return { [v.tag]: encodeField(sv.payload, v.value) };
}

/** Inverse of decodeMap: every value goes back out through encodeField. */
function encodeMap(valType: string, nestedSchema: SchemaField[], m: Map<string, unknown>): Record<string, unknown> {
  const valSf: SchemaField = { name: 'v', type: valType, fields: nestedSchema };
  const out: Record<string, unknown> = {};
  for (const k of Array.from(m.keys()).sort()) out[k] = encodeField(valSf, m.get(k));
  return out;
}

/**
 * Inverse of decodeList: every element goes back out through encodeField, so
 * the two directions cannot cover different element types.
 */
function encodeList(listSf: SchemaField, elemType: string, arr: unknown[]): unknown {
  const resolved = resolveRef({ name: listSf.name, type: elemType, fields: listSf.fields });
  const elem = resolved.type;
  const sf: SchemaField = { ...listSf, fields: resolved.fields };
  if (!LIST_ELEMS.has(elem)) throw new Error(`unsupported list element type "${elem}"`);
  if (elem === 'struct') return (arr as FieldMap[]).map(item => encodeFieldMap(item, sf.fields || []));
  const elemSf: SchemaField = { name: 'e', type: elem, fields: sf.fields };
  return arr.map(x => encodeField(elemSf, x));
}

function encodeOptional(sf: SchemaField, elem: string, v: unknown): unknown {
  if (v === null || v === undefined) return { none: null };
  if (elem.startsWith('optional<')) {
    if (!(v instanceof Some)) throw new Error(`expected a Some for nested option field "${sf.name}"`);
    return { some: encodeField({ name: sf.name, type: elem, fields: sf.fields }, v.value) };
  }
  switch (elem) {
    case 'string': return { some: v };
    case 'struct': return { some: encodeFieldMap(v as FieldMap, sf.fields || []) };
    default: return { some: encodeField({ name: sf.name, type: elem, fields: sf.fields }, v) };
  }
}

/** Names, in a finding, a value under test that is not a record: with no fields to name, the finding is about the whole value. */
const ROOT_FINDING = '(root)';

/** The encoded value under test as the object the audit diffs: a record's fields, or any other value as a single entry. */
function auditView(schema: SchemaField, root: unknown): Record<string, unknown> {
  const enc = encodeValue(schema, root);
  return schema.type === 'struct' ? enc as Record<string, unknown> : { [ROOT_FINDING]: enc };
}

/** detectZeroCopy for any value under test; returns the value as the probe restored it. */
function detectRootZeroCopy(root: unknown, buf: Buffer): [unknown, string[]] {
  if (root instanceof FieldMap) return [root, detectZeroCopy(root, buf)];
  const view = new FieldMap();
  view._fields.set(ROOT_FINDING, root);
  const zc = detectZeroCopy(view, buf);
  return [view._fields.get(ROOT_FINDING), zc];
}

/** A serialize wrapper that can re-derive the model instance it last used. */
type ModelProbed = ((fm: FieldMap) => Buffer) & {
  serifyModelBefore?: () => FieldMap | null;
  serifyModelProbe?: () => FieldMap | null;
};

/** The deserialize equivalent. */
type ModelProbedDeser = ((data: Buffer) => FieldMap) & {
  serifyModelProbe?: () => FieldMap | null;
};

// run()

// The protocol revision this library speaks. The runner requires an exact
// match and refuses to start a worker reporting anything else.
const PROTOCOL_VERSION = 3;

// --- Serify decorators (requires experimentalDecorators, no reflect-metadata) ---

const _serifyKeys  = new WeakMap<object, string[]>();
const _serifyKeyMap = new WeakMap<object, Map<string, string>>();
const _serifyModels = new WeakMap<object, Map<string, { new (): any }>>();
const _serifyClass = new WeakMap<Function, { keys: string[] }>();

export namespace Serify {
  /** Options for @Serify.field() */
  export interface FieldOptions {
    /** Override the schema key name (default: property name) */
    rename?: string;
    /**
     * The model class behind a `struct`, `list<struct>`, `optional<struct>` or
     * `map<K,struct>` field.
     *
     * Only the way *back* needs it. Going out, a nested model is recognised by
     * its `toFieldMap` method and no declaration is required; coming in, all
     * that arrives is a FieldMap, and TypeScript has erased the property's type
     * by then — the same erasure that forces @Serify.sum to list its arms.
     * Without this the property would be handed a raw FieldMap.
     */
    model?: { new (): any };
  }

  /**
   * Class decorator: registers the class as a Serify model.
   */
  export function Model(): ClassDecorator {
    return function (target: any) {
      const proto = target.prototype;
      const keys = _serifyKeys.get(proto) ?? [];
      _serifyClass.set(target, { keys });
    };
  }

  /**
   * Property decorator: marks a property as a Serify field.
   */
  export function field(opts?: FieldOptions): PropertyDecorator {
    return function (target: Object, propertyKey: string | symbol) {
      const key = typeof propertyKey === 'string' ? propertyKey : String(propertyKey);
      const serKey = opts?.rename ?? key;

      let keys = _serifyKeys.get(target);
      if (!keys) { keys = []; _serifyKeys.set(target, keys); }
      if (!keys.includes(key)) keys.push(key);

      let keyMap = _serifyKeyMap.get(target);
      if (!keyMap) { keyMap = new Map(); _serifyKeyMap.set(target, keyMap); }
      if (serKey !== key) keyMap.set(key, serKey);

      if (opts?.model) {
        let models = _serifyModels.get(target);
        if (!models) { models = new Map(); _serifyModels.set(target, models); }
        models.set(key, opts.model);
      }
    };
  }

  // ── sum ─────────────────────────────────────────────────────────────
  //
  // Every other serify binding reads the arms off the language's own sum type.
  // TypeScript cannot: a union type is erased before the code runs — even
  // emitDecoratorMetadata reports nothing for `Silent | Sms` — so the arms are
  // the one thing that has to be named at runtime, and @Serify.sum is the
  // whole of it.
  //
  // Each arm is a plain class; its own properties are the payload, and the arity
  // rule is the same one every serify binding uses:
  //
  //     0 properties -> a unit variant, no payload
  //     1 property   -> that property's value is the payload
  //     N properties -> the payload is a struct holding the N properties
  //
  // Constructor parameters must have defaults, because the arity is read off a
  // freshly constructed arm.

  type Ctor = { new (...args: any[]): any };

  const _serifyArms = new WeakMap<object, Map<string, Ctor[]>>();

  /** Schema tag for an arm: its class name in snake_case. */
  function armTag(arm: Ctor): string {
    return arm.name.replace(/(?!^)[A-Z]/g, (c) => '_' + c).toLowerCase();
  }

  /** An arm's payload property names, in declaration order. */
  function armProps(arm: Ctor): string[] {
    try {
      return Object.keys(new arm());
    } catch (e) {
      throw new Error(
        `serify: cannot inspect sum arm ${arm.name} — its constructor parameters ` +
        `need defaults so the arm can be constructed empty (${e})`);
    }
  }

  function toVariant(arms: Ctor[], key: string, val: any): Variant {
    const arm = arms.find((a) => val instanceof a);
    if (!arm) {
      throw new Error(
        `${key}: ${val?.constructor?.name ?? typeof val} is not one of ` +
        arms.map((a) => a.name).join(', '));
    }
    const props = armProps(arm);
    if (props.length === 0) return new Variant(armTag(arm), null);
    if (props.length === 1) {
      const payload = val[props[0]];
      // A single payload that is itself a model travels as a struct.
      return new Variant(armTag(arm),
        isModel(payload) ? toFieldMap(payload) : payload);
    }
    const payload = new FieldMap();                       // N properties -> a struct
    for (const p of props) setFieldMapValue(payload, defaultKey(p), val[p]);
    return new Variant(armTag(arm), payload);
  }

  function fromVariant(arms: Ctor[], v: Variant): any {
    const arm = arms.find((a) => armTag(a) === v.tag);
    if (!arm) {
      throw new Error(
        `unknown variant "${v.tag}" (declared: ${arms.map(armTag).join(', ')})`);
    }
    const props = armProps(arm);
    if (props.length === 0) return new arm();
    if (props.length === 1) {
      // A single model payload arrives as a FieldMap; the arm's own default
      // value says which model it is.
      const fallback = new arm()[props[0]];
      if (v.value instanceof FieldMap && isModel(fallback)) {
        return new arm(fromFieldMap(fallback.constructor as any, v.value));
      }
      return new arm(v.value);
    }
    if (!(v.value instanceof FieldMap)) {
      throw new Error(`variant "${v.tag}" needs a struct payload`);
    }
    return new arm(...props.map((p) => (v.value as FieldMap)._fields.get(defaultKey(p))));
  }

  /**
   * Property decorator: marks a property as a `sum`, naming its arms.
   *
   * TypeScript erases the union type, so unlike every other serify binding the
   * arms cannot be discovered and must be listed here, in their declaration
   * order.
   */
  export function sum(arms: Ctor[], opts?: FieldOptions): PropertyDecorator {
    return function (target: Object, propertyKey: string | symbol) {
      const key = typeof propertyKey === 'string' ? propertyKey : String(propertyKey);
      field(opts)(target, propertyKey);
      let map = _serifyArms.get(target);
      if (!map) { map = new Map(); _serifyArms.set(target, map); }
      map.set(key, arms);
    };
  }

  /** camelCase property name to its snake_case schema key. */
  function defaultKey(prop: string): string {
    return prop.replace(/(?!^)[A-Z]/g, (c) => '_' + c).toLowerCase();
  }

  /** Retrieve the serify key for a property. */
  function getSerKey(proto: object, prop: string): string {
    const keyMap = _serifyKeyMap.get(proto);
    return keyMap?.get(prop) ?? prop;
  }

  function getKeys(proto: object): string[] {
    return _serifyKeys.get(proto) ?? [];
  }

  /** Convert a model instance to a FieldMap. */
  export function toFieldMap(instance: any): FieldMap {
    const fm = new FieldMap();
    const proto = Object.getPrototypeOf(instance);
    for (const prop of getKeys(proto)) {
      const serKey = getSerKey(proto, prop);
      const arms = _serifyArms.get(proto)?.get(prop);
      if (arms) fm._fields.set(serKey, toVariant(arms, serKey, (instance as any)[prop]));
      else setFieldMapValue(fm, serKey, (instance as any)[prop]);
    }
    return fm;
  }

  /**
   * Is this a class the worker registered with @Serify.Model()?
   *
   * This is how a nested struct is recognised on the way out. It cannot key off
   * a `toFieldMap` method: the binding exposes that as a namespace function.
   */
  function isModel(val: any): boolean {
    return val !== null && typeof val === 'object'
      && _serifyClass.has(val.constructor as Function);
  }

  /** Populate a model instance from a FieldMap. */
  export function fromFieldMap<T extends { new(): InstanceType<T> }>(
    ctor: T, fm: FieldMap
  ): InstanceType<T> {
    const instance = new ctor();
    const proto = Object.getPrototypeOf(instance);
    for (const prop of getKeys(proto)) {
      const serKey = getSerKey(proto, prop);
      if (fm._fields.has(serKey)) {
        const val = fm._fields.get(serKey);
        const arms = _serifyArms.get(proto)?.get(prop);
        const model = _serifyModels.get(proto)?.get(prop);
        (instance as any)[prop] =
          arms && val instanceof Variant ? fromVariant(arms, val)
            : model ? reviveModel(model, val)
              : val;
      }
    }
    return instance;
  }

  /**
   * Rebuild the declared model class out of whatever shape the field arrived
   * in: a struct is one FieldMap, a list<struct> an array of them, a
   * map<K,struct> a Map of them, and an absent optional<struct> a null.
   */
  function reviveModel(model: { new (): any }, val: any): any {
    if (val === null || val === undefined) return null;
    if (val instanceof FieldMap) return fromFieldMap(model as any, val);
    if (Array.isArray(val)) return val.map((x) => reviveModel(model, x));
    if (val instanceof Map) {
      return new Map([...val].map(([k, v]) => [k, reviveModel(model, v)]));
    }
    return val;
  }

  function setFieldMapValue(fm: FieldMap, key: string, val: any): void {
    // An absent property is not a field; an explicit null is — it is how an
    // `optional<T>` says "no value", and dropping it would silently omit the key.
    if (val === undefined) { return; }
    if (val === null) { fm._fields.set(key, null); return; }
    const t = typeof val;
    if (t === 'bigint') {
      fm.setI64(key, val);
    } else if (t === 'number') {
      // Store the number as-is: the schema, not the value, decides what this
      // field is. Classifying by Number.isInteger sends an integral-valued
      // float (0.0, every float32 boundary) to the integer path.
      fm._fields.set(key, val);
    } else if (t === 'boolean') {
      fm.setBool(key, val);
    } else if (t === 'string') {
      fm.setString(key, val);
    } else if (Buffer.isBuffer(val)) {
      fm.setBytes(key, val);
    } else if (Array.isArray(val)) {
      // Store the list as-is: the schema, not the value, decides the element
      // type on the wire, and encodeList reads it from there. val[0] says
      // nothing about an empty list.
      fm._fields.set(key, val.map(x => (isModel(x) ? toFieldMap(x) : x)));
    } else if (val instanceof FieldMap) {
      fm.setStruct(key, val);
    } else if (val instanceof Map) {
      // Convert model values the way the list branch above does: the encoder
      // speaks FieldMap, so a map<K,struct> cannot carry model instances.
      fm.setMap(key, new Map([...val].map(([k, v]) => [k, isModel(v) ? toFieldMap(v) : v])));
    } else if (val instanceof Variant) {
      fm._fields.set(key, val);
    } else if (isModel(val)) {
      fm.setStruct(key, toFieldMap(val));
    } else {
      fm.setString(key, String(val));
    }
  }
}

// With no model, a function takes and returns the value under test itself: a
// FieldMap for a record, a Variant for a sum, the arm's name for an enum. Which
// one only the bind knows, hence `any`.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type SerializeFn   = (value: any) => Buffer;
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type DeserializeFn = (data: Buffer) => any;

export type FormatPair = { serialize: SerializeFn; deserialize?: DeserializeFn };

/** A format whose functions speak the model `M` and never see a FieldMap. */
export type ModelFormatPair<M> = {
  serialize: (model: M) => Buffer;
  deserialize?: (data: Buffer) => M;
};

/** A model class: default-constructible, which is what `fromFieldMap` needs. */
export type ModelCtor<M> = { new (): M };

/**
 * One data type: a model, and the formats whose functions speak it. serify
 * converts FieldMap <-> model on the way in and out.
 *
 *   type('ledger', LedgerEntry, { binary: {
 *     serialize: (e) => e.marshal(),
 *     deserialize: (d) => LedgerEntry.unmarshal(d) } })
 */
export type TypeEntry<M> = { model: ModelCtor<M>; formats: Record<string, ModelFormatPair<M>> };

/**
 * A registered type is either a `TypeEntry` carrying a model, or the plain
 * format -> FormatPair record that workers used before models — which is what a
 * type with no natural class needs, the audit fixtures being the case in point.
 */
export type Registered = TypeEntry<any> | Record<string, FormatPair>;
export type Suite = Record<string, Registered>;

/** Build a `TypeEntry`; the helper exists so `M` is inferred from the model. */
export function type<M>(
  model: ModelCtor<M>,
  formats: Record<string, ModelFormatPair<M>>,
): TypeEntry<M> {
  return { model, formats };
}

function isTypeEntry(entry: Registered): entry is TypeEntry<any> {
  return typeof (entry as TypeEntry<any>).model === 'function'
    && typeof (entry as TypeEntry<any>).formats === 'object';
}

/**
 * Look one (type, format) up across both registration spellings.
 *
 * Exported so it can be tested without a runner: an unresolved (type, format) is
 * reported SKIPPED, so a shape this fails to understand yields a *green*
 * conformance run made entirely of SKIPs, indistinguishable from a worker that
 * honestly does not implement the type.
 */
export function resolveRegistered(
  suite: Suite,
  typeName: string,
  formatName: string,
): FormatPair | undefined {
  const entry = suite[typeName];
  if (entry === undefined) return undefined;

  if (!isTypeEntry(entry)) return (entry as Record<string, FormatPair>)[formatName];

  const fmt = entry.formats[formatName];
  if (fmt === undefined) return undefined;

  const { model } = entry;
  const { serialize, deserialize } = fmt;

  // The wrappers retain the instance each call used so --audit can read the
  // model live, rather than the caller's FieldMap the worker never touched.
  const state: { serModel: unknown; serBefore: FieldMap | null; deserModel: unknown } = {
    serModel: null,
    serBefore: null,
    deserModel: null,
  };

  const ser: ModelProbed = (fm: FieldMap) => {
    if (!(fm instanceof FieldMap)) {
      throw new Error(`model ${model.name} is a record class, but the type under test is not a record: ` +
        'register it with no model, its functions taking the value itself');
    }
    const m = Serify.fromFieldMap(model as any, fm);
    state.serBefore = snapshotFieldMap(Serify.toFieldMap(m as any));
    const out = serialize(m);
    state.serModel = m;
    return out;
  };
  ser.serifyModelBefore = () => state.serBefore;
  ser.serifyModelProbe = () =>
    state.serModel == null ? null : Serify.toFieldMap(state.serModel as any);

  let deser: ModelProbedDeser | undefined;
  if (deserialize) {
    deser = (data: Buffer) => {
      const m = deserialize(data);
      const fm = Serify.toFieldMap(m as any);
      state.deserModel = m;
      return fm;
    };
    deser.serifyModelProbe = () =>
      state.deserModel == null ? null : Serify.toFieldMap(state.deserModel as any);
  }

  return { serialize: ser, deserialize: deser };
}

/**
 * A deep copy of a FieldMap, Buffers included. A model hands its Buffer fields
 * to its FieldMap as the same objects, so a baseline that kept them would change
 * with the model and hide an in-place edit.
 */
function snapshotFieldMap(fm: FieldMap): FieldMap {
  const copy = (v: unknown): unknown => {
    if (v instanceof FieldMap) return snapshotFieldMap(v);
    if (Buffer.isBuffer(v)) return Buffer.from(v);
    if (Array.isArray(v)) return v.map(copy);
    if (v instanceof Map) return new Map([...v].map(([k, x]) => [k, copy(x)]));
    if (v instanceof Variant) return new Variant(v.tag, copy(v.value));
    if (v instanceof Some) return new Some(copy(v.value));
    return v;
  };
  const out = new FieldMap();
  for (const [k, v] of fm._fields) out._fields.set(k, copy(v));
  return out;
}

/** Single-type worker: handles whatever type/format the runner asks for. */
export function run(serialize: SerializeFn, deserialize: DeserializeFn): void {
  runSuite({}, () => ({ serialize, deserialize }));
}

const ADDR_ENV = 'SERIFY_ADDR';
const TOKEN_ENV = 'SERIFY_TOKEN';

/**
 * Connects to the runner and sends it the token: the protocol has a stream of
 * its own because anything the worker prints to stdout would corrupt it there.
 */
function connectToRunner(): net.Socket {
  const addr = process.env[ADDR_ENV];
  const token = process.env[TOKEN_ENV];
  if (!addr || !token) {
    throw new Error(`${ADDR_ENV} and ${TOKEN_ENV} are not set: a worker runs under the serify runner, which sets them`);
  }
  const sep = addr.lastIndexOf(':');
  const socket = net.createConnection({ host: addr.slice(0, sep), port: Number(addr.slice(sep + 1)) });
  // One small message per round trip: Nagle's algorithm would hold each behind
  // the ACK of the last.
  socket.setNoDelay(true);
  socket.on('error', (e) => {
    throw new Error(`connection to the runner at ${addr}: ${e.message}`);
  });
  socket.write(token + '\n');
  return socket;
}

/**
 * Multi-type worker. A (type, format) that is not registered is reported to the
 * runner as SKIPPED rather than failing the run.
 */
export function runSuite(
  suite: Suite,
  resolve: (type: string, format: string) => FormatPair | undefined =
    (t, f) => resolveRegistered(suite, t, f),
): void {
  let schema: SchemaField = { name: '', type: '' };
  let auditEnabled = false;
  let serialize: SerializeFn | undefined;
  let deserialize: DeserializeFn | undefined;

  const runner = connectToRunner();
  const emit = (obj: unknown) => runner.write(JSON.stringify(obj) + '\n');

  const rl = readline.createInterface({ input: runner, crlfDelay: Infinity });

  rl.on('line', (line: string) => {
    line = line.trim();
    if (!line) return;
    let msg: Record<string, unknown>;
    try {
      msg = JSON.parse(line);
    } catch (e) {
      // Answered rather than dropped: the runner would otherwise wait out its timeout.
      emit({ op: '', status: 'ERROR', error: `malformed request: ${String(e)}` });
      return;
    }

    const op = msg['op'] as string;
    const id = (msg['id'] as string) ?? '';

    switch (op) {
      case 'ping':
        // Health check: report liveness and the protocol revision this
        // library speaks. Binds nothing.
        // Every 64/128-bit integer is a bigint, so nothing is out of reach.
        emit({ op: 'ping', status: 'OK', protocol_version: PROTOCOL_VERSION, domains: {} });
        break;

      case 'bind': {
        schema = parseSchemaNode(msg['schema']);
        setDefinitions((msg['definitions'] as Record<string, unknown>) ?? {});
        auditEnabled = (msg['audit'] as boolean) ?? false;
        const pair = resolve((msg['type'] as string) ?? '', (msg['format'] as string) ?? '');
        if (!pair) {
          serialize = undefined;
          deserialize = undefined;
          emit({ op: 'bind', status: 'SKIPPED' });
          break;
        }
        const kinds = unsupportedKinds(schema);
        if (kinds.length > 0) {
          serialize = undefined;
          deserialize = undefined;
          emit({ op: 'bind', status: 'UNSUPPORTED', kinds });
          break;
        }
        serialize = pair.serialize;
        deserialize = pair.deserialize;
        emit({ op: 'bind', status: 'OK' });
        break;
      }

      case 'serialize':
        try {
          if (!serialize) {
            if (deserialize) {
              emit({ id, op: 'serialize', status: 'SKIPPED', reason: 'direction not registered' });
            } else {
              emit({ id, op: 'serialize', status: 'ERROR', error: 'no serializer configured (call bind first)' });
            }
            break;
          }
          const fm = decodeValue(schema, msg['data']);

          const before = auditEnabled ? auditView(schema, fm) : null;

          const buf = serialize!(fm);
          const hex = buf.toString('hex');

          const audit: Record<string, unknown> = {};
          if (auditEnabled && before) {
            // With no model, `fm` already is the live state.
            const probe = (serialize as ModelProbed).serifyModelProbe;
            const current = (): Record<string, unknown> => {
              const got = probe?.();
              return auditView(schema, got ?? fm);
            };
            const modelBefore = (serialize as ModelProbed).serifyModelBefore?.();
            const baseline = modelBefore ? auditView(schema, modelBefore) : before;

            // Mutation: compare the state before/after serialization.
            const after = current();
            const diffs = dictDiffs(baseline, after);
            if (diffs.length > 0) audit['mutations'] = diffs;

            // Output zero-copy: does returned buffer alias model fields?
            if (buf.length > 0) {
              for (let i = 0; i < buf.length; i++) buf[i] ^= 0xFF;
              const afterFlip = current();
              for (let i = 0; i < buf.length; i++) buf[i] ^= 0xFF; // restore
              const ozc = dictDiffs(after, afterFlip);
              if (ozc.length > 0) audit['output_zero_copy_fields'] = ozc;
            }

            // Stability: serialize again, compare output.
            let b2: Buffer | undefined;
            try {
              b2 = serialize!(fm);
            } catch (e) {
              audit['stable'] = false;
              audit['stable_error'] = String(e);
            }
            if (b2 && hex !== b2.toString('hex')) audit['stable'] = false;
          }

          const resp: Record<string, unknown> = { id, op: 'serialize', status: 'OK', hex };
          if (Object.keys(audit).length > 0) resp['audit'] = audit;
          emit(resp);
        } catch (e) {
          emit({ id, op: 'serialize', status: 'ERROR', error: String(e) });
        }
        break;

      case 'deserialize':
        try {
          if (!deserialize) {
            if (serialize) {
              emit({ id, op: 'deserialize', status: 'SKIPPED', reason: 'direction not registered' });
            } else {
              emit({ id, op: 'deserialize', status: 'ERROR', error: 'no deserializer configured (call bind first)' });
            }
            break;
          }
          const buf = Buffer.from(msg['hex'] as string, 'hex');
          const bufSnapshot = auditEnabled ? Buffer.from(buf) : null;

          let fm = deserialize!(buf);

          const audit: Record<string, unknown> = {};
          if (auditEnabled) {
            // Input-buffer mutation.
            if (bufSnapshot && !buf.equals(bufSnapshot)) {
              audit['input_mutated'] = true;
            }

            // Zero-copy: XOR-flip buffer, check what moved with it. Runs
            // BEFORE the stability re-call: that re-call overwrites the
            // retained model with one built from the pristine snapshot, which
            // never viewed `buf` and so cannot react to the flip.
            const dprobe = (deserialize as ModelProbedDeser | undefined)?.serifyModelProbe;
            let zc: string[];
            if (dprobe) {
              const snap = auditView(schema, fm);
              for (let i = 0; i < buf.length; i++) buf[i] ^= 0xFF;
              // Encode before restoring: the probed FieldMap holds the model's
              // Buffers themselves, so a view of `buf` reads whatever `buf`
              // holds when it is encoded.
              const flipped = dprobe();
              zc = flipped ? dictDiffs(snap, auditView(schema, flipped)) : [];
              for (let i = 0; i < buf.length; i++) buf[i] ^= 0xFF; // restore
            } else {
              [fm, zc] = detectRootZeroCopy(fm, buf);
            }
            if (zc.length > 0) audit['zero_copy_fields'] = zc;

            // Deserialize stability: re-deserialize from a fresh clone.
            if (bufSnapshot) {
              let fm2: unknown;
              try {
                fm2 = deserialize!(Buffer.from(bufSnapshot));
              } catch (e) {
                audit['deser_stable'] = false;
                audit['deser_stable_error'] = String(e);
              }
              if (fm2 !== undefined && dictDiffs(auditView(schema, fm), auditView(schema, fm2)).length > 0) {
                audit['deser_stable'] = false;
              }
            }
          }

          const data = encodeValue(schema, fm);
          const resp: Record<string, unknown> = { id, op: 'deserialize', status: 'OK', data };
          if (Object.keys(audit).length > 0) resp['audit'] = audit;
          emit(resp);
        } catch (e) {
          emit({ id, op: 'deserialize', status: 'ERROR', error: String(e) });
        }
        break;

      case 'exit':
        process.exit(0);

      default:
        emit({ id, op, status: 'ERROR', error: `unknown op ${JSON.stringify(op)}` });
    }
  });
}
