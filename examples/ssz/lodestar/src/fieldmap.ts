// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import {
  BitArray, BitListType, BitVectorType, BooleanType, ByteListType, ByteVectorType,
  ContainerType, ListBasicType, ListCompositeType, UintBigintType, VectorBasicType,
  VectorCompositeType, type Type,
} from '@chainsafe/ssz';
import { FieldMap } from '@chengxilo/serify';

type AnyContainer = ContainerType<Record<string, Type<unknown>>>;
type Value = Record<string, unknown>;

/** The Lodestar value of a container, read off serify's FieldMap of it. */
export function toValue(type: AnyContainer, fm: FieldMap): Value {
  const value: Value = {};
  for (const { fieldName, fieldType, jsonKey } of type.fieldsEntries) {
    value[fieldName] = readField(fieldType as Type<unknown>, fm, jsonKey);
  }
  return value;
}

/** serify's FieldMap of a container's Lodestar value. */
export function toFieldMap(type: AnyContainer, value: Value): FieldMap {
  const fm = new FieldMap();
  for (const { fieldName, fieldType, jsonKey } of type.fieldsEntries) {
    writeField(fieldType as Type<unknown>, fm, jsonKey, value[fieldName]);
  }
  return fm;
}

function readField(type: Type<unknown>, fm: FieldMap, key: string): unknown {
  if (type instanceof UintBigintType && type.byteLength === 8) return fm.getU64(key);
  if (type instanceof BooleanType) return fm.getBool(key);
  if (type instanceof ByteVectorType || type instanceof ByteListType) return new Uint8Array(fm.getBytes(key));
  if (type instanceof BitVectorType || type instanceof BitListType) return BitArray.fromBoolArray(fm.getListBool(key));
  if (type instanceof ContainerType) return toValue(type, fm.getStruct(key) ?? missing(key));
  if (type instanceof ListBasicType || type instanceof VectorBasicType) return readUint64s(type.elementType, fm, key);
  if (type instanceof ListCompositeType || type instanceof VectorCompositeType) {
    const elem = type.elementType as Type<unknown>;
    if (elem instanceof ContainerType) return fm.getListStruct(key).map(item => toValue(elem, item));
    if (elem instanceof ByteVectorType) return fm.getListBytes(key).map(b => new Uint8Array(b));
  }
  throw new Error(`${key}: no FieldMap mapping for ${type.typeName}`);
}

function writeField(type: Type<unknown>, fm: FieldMap, key: string, v: unknown): void {
  if (type instanceof UintBigintType && type.byteLength === 8) return fm.setU64(key, v as bigint);
  if (type instanceof BooleanType) return fm.setBool(key, v as boolean);
  if (type instanceof ByteVectorType || type instanceof ByteListType) return fm.setBytes(key, view(v as Uint8Array));
  if (type instanceof BitVectorType || type instanceof BitListType) return fm.setListBool(key, (v as BitArray).toBoolArray());
  if (type instanceof ContainerType) return fm.setStruct(key, toFieldMap(type, v as Value));
  if (type instanceof ListBasicType || type instanceof VectorBasicType) {
    requireUint64(type.elementType, key);
    return fm.setListU64(key, v as bigint[]);
  }
  if (type instanceof ListCompositeType || type instanceof VectorCompositeType) {
    const elem = type.elementType as Type<unknown>;
    if (elem instanceof ContainerType) return fm.setListStruct(key, (v as Value[]).map(item => toFieldMap(elem, item)));
    if (elem instanceof ByteVectorType) return fm.setListBytes(key, (v as Uint8Array[]).map(view));
  }
  throw new Error(`${key}: no FieldMap mapping for ${type.typeName}`);
}

/**
 * The bytes as a Buffer over the same memory: a copy here would hide from
 * `--audit` a decoder that hands back views into its input.
 */
function view(bytes: Uint8Array): Buffer {
  return Buffer.from(bytes.buffer, bytes.byteOffset, bytes.byteLength);
}

function readUint64s(elem: Type<unknown>, fm: FieldMap, key: string): bigint[] {
  requireUint64(elem, key);
  return fm.getListU64(key);
}

function requireUint64(elem: Type<unknown>, key: string): void {
  if (!(elem instanceof UintBigintType && elem.byteLength === 8)) {
    throw new Error(`${key}: no FieldMap mapping for a list of ${elem.typeName}`);
  }
}

function missing(key: string): never {
  throw new Error(`missing ${key}`);
}
