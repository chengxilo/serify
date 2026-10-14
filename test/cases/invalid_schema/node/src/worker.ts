// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import { FieldMap, runSuite } from '@chengxilo/serify';
function ser(fm: FieldMap): Buffer { return Buffer.from(fm.getString('id'), 'utf8'); }
function deser(data: Buffer): FieldMap { const fm = new FieldMap(); fm.setString('id', data.toString('utf8')); return fm; }
runSuite({ invalid_schema: { byte: { serialize: ser, deserialize: deser } } });
