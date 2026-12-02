// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import {
  ContainerNodeStructType, ContainerType, ListBasicType, ListCompositeType,
  UintBigintType, UintNumberType, VectorBasicType, VectorCompositeType,
  type Type,
} from '@chainsafe/ssz';

/**
 * The type with every uint swapped for its bigint twin. Lodestar holds a uint64
 * as a JS number, which cannot carry the consensus vectors' values above
 * 2^53-1, so Lodestar's own ssz_static runner makes this same swap
 * (`replaceUintTypeWithUintBigintType`); everything else is the client's code.
 */
export function withBigintUints(type: Type<unknown>): Type<unknown> {
  if (type instanceof UintNumberType) return new UintBigintType(type.byteLength);
  if (type instanceof ContainerType) {
    const fields = Object.fromEntries(
      Object.entries(type.fields).map(([k, f]) => [k, withBigintUints(f as Type<unknown>)]),
    );
    const Container = type instanceof ContainerNodeStructType ? ContainerNodeStructType : ContainerType;
    return new Container(fields, type.opts);
  }
  if (type instanceof ListBasicType) return new ListBasicType(withBigintUints(type.elementType) as never, type.limit);
  if (type instanceof VectorBasicType) return new VectorBasicType(withBigintUints(type.elementType) as never, type.length);
  if (type instanceof ListCompositeType) return new ListCompositeType(withBigintUints(type.elementType) as never, type.limit);
  if (type instanceof VectorCompositeType) return new VectorCompositeType(withBigintUints(type.elementType) as never, type.length);
  return type;
}
