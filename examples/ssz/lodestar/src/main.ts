// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/**
 * A worker on Lodestar's own SSZ types: every phase0 container in
 * `@lodestar/types`, under the minimal preset, encoded and decoded as the ssz
 * format and hashed as the one-way ssz_root format.
 */

import './preset.js';

import { ContainerType, type Type } from '@chainsafe/ssz';
import { FieldMap, runSuite, type FormatPair } from '@chengxilo/serify';
import { ssz } from '@lodestar/types';

import { withBigintUints } from './bigint.js';
import { toFieldMap, toValue } from './fieldmap.js';

type AnyContainer = ContainerType<Record<string, Type<unknown>>>;

/** The suite's name of a container: `Eth1Block` is `eth_1_block`. */
function snake(name: string): string {
  return name
    .replace(/([a-z\d])([A-Z])/g, '$1_$2')
    .replace(/([A-Za-z])(\d)/g, '$1_$2')
    .replace(/(\d)([A-Za-z])/g, '$1_$2')
    .toLowerCase();
}

function formats(type: AnyContainer): Record<string, FormatPair> {
  return {
    ssz: {
      serialize: (fm: FieldMap) => Buffer.from(type.serialize(toValue(type, fm))),
      deserialize: (data: Buffer) => toFieldMap(type, type.deserialize(data)),
    },
    ssz_root: {
      serialize: (fm: FieldMap) => Buffer.from(type.hashTreeRoot(toValue(type, fm))),
    },
  };
}

const phase0: Record<string, unknown> = ssz.phase0;
const containers = Object.entries(phase0).filter(
  (entry): entry is [string, AnyContainer] => entry[1] instanceof ContainerType,
);

runSuite(Object.fromEntries(
  containers.map(([name, type]) => [snake(name), formats(withBigintUints(type) as AnyContainer)]),
));
