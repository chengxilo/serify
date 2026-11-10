// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/*
 * Node audit worker: 8 FieldMap-level audit formats, plus 4 model-level ones.
 * The `audit_model` type at the bottom injects the same faults over the same
 * layout through the *model* path — what real workers use.
 *
 * A Buffer can view part of another (`subarray`), so Node commits every
 * aliasing fault on bytes. It declines `list-zero-copy` only: a JS string is a
 * copy, so a decoded tag can never view the input buffer.
 */

import { FieldMap, Serify, runSuite, type } from '@chengxilo/serify';

let unstableCounter = 0;
let deserUnstableCounter = 0;
// audit_model keeps its own counter: sharing one would leave this type
// starting wherever `audit` left off, desyncing it across languages.
let modelUnstableCounter = 0;

function marshalAudit(fm: FieldMap): Buffer {
  const val = fm.getU32('value');
  const tag = Buffer.from(fm.getString('tag'), 'utf8');
  const payload = fm.getBytes('payload');
  const tags = fm.getListString('tags');

  let size = 4 + 1 + tag.length + 4 + payload.length + 1;
  for (const t of tags) size += 1 + Buffer.byteLength(t);
  const buf = Buffer.alloc(size);
  let off = 0;
  buf.writeUInt32LE(val, off); off += 4;
  buf.writeUInt8(tag.length, off++); tag.copy(buf, off); off += tag.length;
  buf.writeUInt32LE(payload.length, off); off += 4;
  payload.copy(buf, off); off += payload.length;
  buf.writeUInt8(tags.length, off++);
  for (const t of tags) {
    const b = Buffer.from(t, 'utf8');
    buf.writeUInt8(b.length, off++); b.copy(buf, off); off += b.length;
  }
  return buf;
}

function unmarshalAudit(data: Buffer, copyPayload: boolean): FieldMap {
  const fm = new FieldMap();
  let off = 0;
  fm.setU32('value', data.readUInt32LE(off)); off += 4;
  const tlen = data.readUInt8(off++);
  fm.setString('tag', data.toString('utf8', off, off + tlen)); off += tlen;
  const plen = data.readUInt32LE(off); off += 4;
  fm.setBytes('payload', copyPayload ? Buffer.from(data.subarray(off, off + plen)) : data.subarray(off, off + plen));
  off += plen;
  const tcount = data.readUInt8(off++);
  const tags: string[] = [];
  for (let i = 0; i < tcount; i++) {
    const tl = data.readUInt8(off++);
    tags.push(data.toString('utf8', off, off + tl)); off += tl;
  }
  fm.setListString('tags', tags);
  return fm;
}

function cleanSer(fm: FieldMap): Buffer { return marshalAudit(fm); }
function cleanDeser(data: Buffer): FieldMap { return unmarshalAudit(data, true); }

function mutatingSer(fm: FieldMap): Buffer {
  const buf = marshalAudit(fm);
  fm.setU32('value', 0);
  return buf;
}

function unstableSer(fm: FieldMap): Buffer {
  const buf = marshalAudit(fm);
  const out = Buffer.alloc(buf.length + 1);
  buf.copy(out);
  out.writeUInt8(unstableCounter++, buf.length);
  return out;
}

function deserUnstableDeser(data: Buffer): FieldMap {
  const fm = unmarshalAudit(data, true);
  if (deserUnstableCounter++ > 0) fm.setU32('value', fm.getU32('value') + 1);
  return fm;
}

function inputMutatingDeser(data: Buffer): FieldMap {
  const fm = unmarshalAudit(data, true);
  if (data.length > 0) data[0] ^= 0xFF;
  return fm;
}

/** Scrubs the payload in place: `getBytes` hands back the FieldMap's own
 *  Buffer, so this edits the caller's data without reassigning a field. */
function valueMutatingSer(fm: FieldMap): Buffer {
  const buf = marshalAudit(fm);
  const payload = fm.getBytes('payload');
  if (payload.length > 0) payload[0] ^= 0xFF;
  return buf;
}

function zeroCopyDeser(data: Buffer): FieldMap { return unmarshalAudit(data, false); }

/** Points the payload at its own bytes inside the returned buffer. */
function outputZeroCopySer(fm: FieldMap): Buffer {
  const buf = marshalAudit(fm);
  const off = 4 + 1 + Buffer.byteLength(fm.getString('tag')) + 4;
  fm.setBytes('payload', buf.subarray(off, off + fm.getBytes('payload').length));
  return buf;
}

// --- audit_model: the same faults through the model path --------------------

@Serify.Model()
class AuditModel {
  @Serify.field() payload: Buffer = Buffer.alloc(0);
  @Serify.field() tag = '';
  @Serify.field() value = 0;
  @Serify.field() tags: string[] = [];
}

function marshalModel(m: AuditModel): Buffer {
  const tag = Buffer.from(m.tag, 'utf8');
  let size = 4 + 1 + tag.length + 4 + m.payload.length + 1;
  for (const t of m.tags) size += 1 + Buffer.byteLength(t);
  const buf = Buffer.alloc(size);
  let off = 0;
  buf.writeUInt32LE(m.value, off); off += 4;
  buf.writeUInt8(tag.length, off++); tag.copy(buf, off); off += tag.length;
  buf.writeUInt32LE(m.payload.length, off); off += 4;
  m.payload.copy(buf, off); off += m.payload.length;
  buf.writeUInt8(m.tags.length, off++);
  for (const t of m.tags) {
    const b = Buffer.from(t, 'utf8');
    buf.writeUInt8(b.length, off++); b.copy(buf, off); off += b.length;
  }
  return buf;
}

function unmarshalModel(data: Buffer, copyPayload = true): AuditModel {
  const m = new AuditModel();
  let off = 0;
  m.value = data.readUInt32LE(off); off += 4;
  const tlen = data.readUInt8(off++);
  m.tag = data.toString('utf8', off, off + tlen); off += tlen;
  const plen = data.readUInt32LE(off); off += 4;
  const payload = data.subarray(off, off + plen); off += plen;
  m.payload = copyPayload ? Buffer.from(payload) : payload;
  const tcount = data.readUInt8(off++);
  m.tags = [];
  for (let i = 0; i < tcount; i++) {
    const tl = data.readUInt8(off++);
    m.tags.push(data.toString('utf8', off, off + tl)); off += tl;
  }
  return m;
}

/** The model holds a view into the input buffer rather than a copy. */
function unmarshalModelZeroCopy(data: Buffer): AuditModel { return unmarshalModel(data, false); }

/** Scrubs the payload Buffer in place after marshaling. */
function modelValueMutatingSer(m: AuditModel): Buffer {
  const buf = marshalModel(m);
  if (m.payload.length > 0) m.payload[0] ^= 0xFF;
  return buf;
}

function modelMutatingSer(m: AuditModel): Buffer {
  const buf = marshalModel(m);
  m.value = 0;
  return buf;
}

/** The positive control: this fault shows in the returned bytes, so it reports
 *  whether or not the model survives the call. */
function modelUnstableSer(m: AuditModel): Buffer {
  const buf = marshalModel(m);
  const out = Buffer.alloc(buf.length + 1);
  buf.copy(out);
  out.writeUInt8(modelUnstableCounter++, buf.length);
  return out;
}

runSuite({
  audit_model: type(AuditModel, {
    clean: { serialize: marshalModel, deserialize: unmarshalModel },
    mutating: { serialize: modelMutatingSer, deserialize: unmarshalModel },
    unstable: { serialize: modelUnstableSer, deserialize: unmarshalModel },
    'zero-copy': { serialize: marshalModel, deserialize: unmarshalModelZeroCopy },
    'value-mutating': { serialize: modelValueMutatingSer, deserialize: unmarshalModel },
  }),
  audit: {
    clean: { serialize: cleanSer, deserialize: cleanDeser },
    mutating: { serialize: mutatingSer, deserialize: cleanDeser },
    unstable: { serialize: unstableSer, deserialize: cleanDeser },
    'deser-unstable': { serialize: cleanSer, deserialize: deserUnstableDeser },
    'input-mutating': { serialize: cleanSer, deserialize: inputMutatingDeser },
    'value-mutating': { serialize: valueMutatingSer, deserialize: cleanDeser },
    'zero-copy': { serialize: cleanSer, deserialize: zeroCopyDeser },
    'output-zero-copy': { serialize: outputZeroCopySer, deserialize: cleanDeser },
  },
});
