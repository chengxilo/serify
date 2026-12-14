// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Unit tests for the built library (dist/workerlib.js). Run via `npm test`.
// Plain JS on purpose: the library's own tsconfig does not enable
// experimentalDecorators (only consumers do), so the decorator functions are
// applied explicitly here.

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { FieldMap, Serify, Variant, decodeFieldMap, decodeValue, encodeFieldMap, encodeValue,
        parseSchemaNode, resolveRegistered, type, unsupportedKinds,
        float16Bits, float16Value, bfloat16Bits, bfloat16Value, setDefinitions } = require('../dist/workerlib.js');
const { detectZeroCopy } = require('../dist/audit.js');

function roundTrip(schema, data) {
  const fm = decodeFieldMap(data, schema);
  return { fm, out: encodeFieldMap(fm, schema) };
}

test('decoding data that lacks a field, or encoding a FieldMap that lacks one, throws', () => {
  const schema = [{ name: 'a', type: 'uint32' }, { name: 'b', type: 'string' }];
  assert.throws(() => decodeFieldMap({ a: 5 }, schema), /field "b" is missing from the data/);
  assert.throws(() => decodeFieldMap({ a: 5, b: 'x', c: 1 }, schema), /field "c" is not in the schema/);
  const fm = new FieldMap();
  fm.setU32('a', 5);
  assert.throws(() => encodeFieldMap(fm, schema), /field "b" is not set/);
});

test('a getter of a missing field throws, naming it', () => {
  for (const get of ['getU32', 'getListU32', 'getStruct', 'getOptionalString', 'getMap']) {
    assert.throws(() => new FieldMap()[get]('gone'), /field "gone" not found/, get);
  }
  const fm = new FieldMap();
  fm.setOptionalString('note', null);
  assert.equal(fm.getOptionalString('note'), null, 'a present none is null');
});

test('list<int64> decodes to bigints and re-encodes to the same strings', () => {
  const schema = [{ name: 'a', type: 'list<int64>' }];
  const data = { a: ['-9223372036854775808', '42', '9223372036854775807'] };
  const { fm, out } = roundTrip(schema, data);
  assert.deepEqual(fm.getListI64('a'), [-9223372036854775808n, 42n, 9223372036854775807n]);
  assert.deepEqual(out, data);
});

test('list<uint128> keeps full 128-bit precision', () => {
  const schema = [{ name: 'a', type: 'list<uint128>' }];
  const data = { a: ['340282366920938463463374607431768211455'] };
  const { fm, out } = roundTrip(schema, data);
  assert.deepEqual(fm.getListU128('a'), [340282366920938463463374607431768211455n]);
  assert.deepEqual(out, data);
});

test('list<uint8>, list<int32>, list<bool> round-trip', () => {
  const schema = [
    { name: 'u8s', type: 'list<uint8>' },
    { name: 'i32s', type: 'list<int32>' },
    { name: 'bools', type: 'list<bool>' },
  ];
  const data = { u8s: [0, 128, 255], i32s: [-2147483648, 0, 2147483647], bools: [true, false] };
  const { fm, out } = roundTrip(schema, data);
  assert.deepEqual(fm.getListU8('u8s'), [0, 128, 255]);
  assert.deepEqual(fm.getListI32('i32s'), [-2147483648, 0, 2147483647]);
  assert.deepEqual(fm.getListBool('bools'), [true, false]);
  assert.deepEqual(out, data);
});

test('unsupported list element type throws instead of passing through silently', () => {
  const schema = [{ name: 'a', type: 'list<bogus>' }];
  assert.throws(() => decodeFieldMap({ a: [1] }, schema), /unsupported list element type/);
});

function makeUserClass() {
  class User {
    constructor() {
      this.id = 0n;
      this.name = '';
      this.email = '';
    }
  }
  Serify.field()(User.prototype, 'id');
  Serify.field()(User.prototype, 'name');
  Serify.field({ rename: 'email_addr' })(User.prototype, 'email');
  Serify.Model()(User);
  return User;
}

test('model round-trip with rename', () => {
  const User = makeUserClass();
  const u = new User();
  u.id = 42n;
  u.name = 'Dana';
  u.email = 'dana@example.com';

  const fm = Serify.toFieldMap(u);
  assert.equal(fm.getString('name'), 'Dana');
  assert.equal(fm.getString('email_addr'), 'dana@example.com');

  const back = Serify.fromFieldMap(User, fm);
  assert.equal(back.id, 42n);
  assert.equal(back.name, 'Dana');
  assert.equal(back.email, 'dana@example.com');
});

// A nested struct cannot be recognised by `typeof val.toFieldMap === 'function'`:
// the binding exposes toFieldMap as a namespace function, not a method.

function makeNestedClasses() {
  class Inner {
    constructor() { this.city = ''; }
  }
  Serify.field()(Inner.prototype, 'city');
  Serify.Model()(Inner);

  class Outer {
    constructor() {
      this.home = new Inner();
      this.seen = [];
      this.book = new Map();
      this.backup = null;
    }
  }
  Serify.field({ model: Inner })(Outer.prototype, 'home');
  Serify.field({ model: Inner })(Outer.prototype, 'seen');
  Serify.field({ model: Inner })(Outer.prototype, 'book');
  Serify.field({ model: Inner })(Outer.prototype, 'backup');
  Serify.Model()(Outer);
  return { Inner, Outer };
}

test('a nested model becomes a FieldMap, not a stringified object', () => {
  const { Inner, Outer } = makeNestedClasses();
  const o = new Outer();
  o.home.city = 'Toronto';

  const fm = Serify.toFieldMap(o);
  const inner = fm.getStruct('home');
  assert.ok(inner instanceof FieldMap, `home is ${inner}`);
  assert.equal(inner.getString('city'), 'Toronto');
});

test('a nested model comes back as its own class, not a raw FieldMap', () => {
  const { Inner, Outer } = makeNestedClasses();
  const o = new Outer();
  o.home.city = 'Toronto';

  const back = Serify.fromFieldMap(Outer, Serify.toFieldMap(o));
  assert.ok(back.home instanceof Inner);
  assert.equal(back.home.city, 'Toronto');
});

test('list<struct> and map<K,struct> convert in both directions', () => {
  const { Inner, Outer } = makeNestedClasses();
  const o = new Outer();
  const a = new Inner(); a.city = 'Leeds';
  const b = new Inner(); b.city = 'Zurich';
  o.seen = [a];
  o.book.set('work', b);

  const fm = Serify.toFieldMap(o);
  assert.ok(fm.getListStruct('seen')[0] instanceof FieldMap);
  assert.ok(fm.getMap('book').get('work') instanceof FieldMap);

  const back = Serify.fromFieldMap(Outer, fm);
  assert.ok(back.seen[0] instanceof Inner);
  assert.equal(back.seen[0].city, 'Leeds');
  assert.ok(back.book.get('work') instanceof Inner);
  assert.equal(back.book.get('work').city, 'Zurich');
});

test('an absent optional<struct> stays null in both directions', () => {
  const { Outer } = makeNestedClasses();
  const fm = Serify.toFieldMap(new Outer());
  assert.equal(fm.getOptionalStruct('backup'), null);
  assert.equal(Serify.fromFieldMap(Outer, fm).backup, null);
});

test('model helper keeps bigint values exact beyond 2^53', () => {
  const User = makeUserClass();
  const u = new User();
  u.id = 18446744073709551615n;
  u.name = '';
  u.email = '';

  const fm = Serify.toFieldMap(u);
  assert.equal(fm.getI64('id'), 18446744073709551615n);
  assert.equal(Serify.fromFieldMap(User, fm).id, 18446744073709551615n);
});

// The model binding does not classify a number — the schema does. These three
// pin that split: Number.isInteger would make every integral-valued float
// (0.0, -0.0, every float32 boundary) an integer.

test('a plain number reaches an integer field as its exact decimal string', () => {
  const User = makeUserClass();
  const u = new User();
  u.id = 9007199254740991; // Number.MAX_SAFE_INTEGER, as a plain number
  u.name = '';
  u.email = '';

  const schema = [{ name: 'id', type: 'uint64' }, { name: 'name', type: 'string' },
                  { name: 'email_addr', type: 'string' }];
  assert.equal(encodeFieldMap(Serify.toFieldMap(u), schema).id, '9007199254740991');
});

test('an integer field still rejects a number that cannot hold its value', () => {
  const User = makeUserClass();
  const u = new User();
  u.id = 18446744073709551615; // silently already imprecise as a number
  u.name = '';
  u.email = '';

  // The binding accepts it — it has no schema to judge against. The encoder
  // does, and that is where truncation has to be caught.
  const fm = Serify.toFieldMap(u);
  const schema = [{ name: 'id', type: 'uint64' }, { name: 'name', type: 'string' },
                  { name: 'email_addr', type: 'string' }];
  assert.throws(() => encodeFieldMap(fm, schema), /cannot hold it exactly/);
});

test('an integral-valued float is a float, not an integer', () => {
  const User = makeUserClass();
  const u = new User();
  u.id = 3.4028234663852886e38; // integral, unsafe as an integer, exact as float32
  u.name = '';
  u.email = '';

  const schema = [{ name: 'id', type: 'float32' }, { name: 'name', type: 'string' },
                  { name: 'email_addr', type: 'string' }];
  // ffff7f7f is float32 MAX. Classifying by value made this throw instead.
  assert.equal(encodeFieldMap(Serify.toFieldMap(u), schema).id, 'ffff7f7f');
});

test('FieldMap basic accessors', () => {
  const fm = new FieldMap();
  fm.setU64('n', 123n);
  fm.setString('s', 'x');
  fm.setBool('b', true);
  assert.equal(fm.getU64('n'), 123n);
  assert.equal(fm.getString('s'), 'x');
  assert.equal(fm.getBool('b'), true);
});

// A sum carrying a bytes payload — the shape zero-copy detection must see.
const sumSchema = [{
  name: 'channel',
  type: 'sum<silent, receipt: bytes>',
  fields: [],
  variants: [
    { name: 'silent' },
    { name: 'receipt', payload: { name: 'receipt', type: 'bytes', fields: [] } },
  ],
}];

test('detectZeroCopy sees an aliased sum payload', () => {
  // A deserializer that aliases the input buffer into a sum bytes payload must
  // be reported, which needs collectByteSnaps to descend into the variant.
  const buf = Buffer.from([1, 2, 3, 4]);
  const fm = new FieldMap();
  fm.setVariant('channel', 'receipt', buf); // aliased, not copied

  assert.deepEqual(detectZeroCopy(fm, buf), ['channel']);
});

test('detectZeroCopy stays silent on an owned sum payload', () => {
  // The mirror image: a payload copied out of the buffer is not aliasing and
  // must not warn, or every correct worker would be flagged.
  const buf = Buffer.from([1, 2, 3, 4]);
  const fm = new FieldMap();
  fm.setVariant('channel', 'receipt', Buffer.from(buf)); // copied

  assert.deepEqual(detectZeroCopy(fm, buf), []);
});

test('the shared vectors round-trip', () => {
  // Every library decodes each wire value and encodes it back, and must give
  // the value it came from.
  const path = require('node:path').join(__dirname, '..', '..', 'vectors', 'vectors.json');
  for (const v of JSON.parse(require('node:fs').readFileSync(path, 'utf8'))) {
    const schema = parseSchemaNode(v.schema);
    assert.deepEqual(encodeValue(schema, decodeValue(schema, v.data)), v.data, `${v.name} did not round-trip`);
  }
});

test('list<float64> decodes to numbers, not the hex it travelled as', () => {
  const b = Buffer.alloc(8); b.writeDoubleLE(1.5, 0);
  const fm = decodeFieldMap({ v: [b.toString('hex')] }, [{ name: 'v', type: 'list<float64>' }]);
  assert.deepEqual(fm.getListF64('v'), [1.5]);
});

test('list rejects an unknown element type', () => {
  assert.throws(
    () => decodeFieldMap({ v: [1] }, [{ name: 'v', type: 'list<nope>' }]),
    /unsupported list element type "nope"/,
  );
});

test('an unknown field type fails loudly in both directions', () => {
  // Falling off the chain leaves the field absent, or sends the value out
  // untouched: both surface far downstream rather than here.
  const schema = [{ name: 'v', type: 'nope' }];
  assert.throws(() => decodeFieldMap({ v: 1 }, schema), /unknown type "nope"/);

  const fm = new FieldMap();
  fm.setU32('v', 1);
  assert.throws(() => encodeFieldMap(fm, schema), /unknown type "nope"/);
});

class Rec {
  constructor() { this.n = 0; }
  marshal() { const b = Buffer.alloc(4); b.writeUInt32LE(this.n); return b; }
  static unmarshal(data) { const r = new Rec(); r.n = data.readUInt32LE(0); return r; }
}
Serify.Model()(Rec);
Serify.field()(Rec.prototype, 'n');

test('runSuite resolves both registration shapes', () => {
  // The test a conformance run cannot replace: an unresolved (type, format) is
  // reported SKIPPED, so a shape resolveRegistered fails to understand yields a
  // green run made entirely of SKIPs.
  const asType = { rec: type(Rec, {
    binary: { serialize: (m) => m.marshal(), deserialize: (d) => Rec.unmarshal(d) },
  }) };
  const asRecord = { rec: {
    binary: { serialize: () => Buffer.alloc(0), deserialize: () => new FieldMap() },
  } };

  for (const [name, suite] of [['TypeEntry', asType], ['record', asRecord]]) {
    const pair = resolveRegistered(suite, 'rec', 'binary');
    assert.ok(pair, `${name} registration resolved to nothing`);
    assert.equal(typeof pair.serialize, 'function', `${name} lost its serializer`);
    assert.equal(typeof pair.deserialize, 'function', `${name} lost its deserializer`);
  }

  assert.equal(resolveRegistered(asType, 'rec', 'json'), undefined);
  assert.equal(resolveRegistered(asType, 'nope', 'binary'), undefined);
  assert.equal(resolveRegistered(asRecord, 'nope', 'binary'), undefined);
});

test('a model-backed format converts FieldMap <-> model both ways', () => {
  const suite = { rec: type(Rec, {
    binary: { serialize: (m) => m.marshal(), deserialize: (d) => Rec.unmarshal(d) },
  }) };
  const pair = resolveRegistered(suite, 'rec', 'binary');

  const fm = new FieldMap();
  fm.setU32('n', 7);
  assert.equal(pair.serialize(fm).readUInt32LE(0), 7);

  const out = pair.deserialize(Buffer.from([9, 0, 0, 0]));
  assert.ok(out instanceof FieldMap, 'deserialize must hand back a FieldMap');
  // toFieldMap carries integer fields as BigInt, so compare numerically.
  assert.equal(Number(out.getU32('n')), 9);
});

test('a serialize-only model format leaves deserialize undefined', () => {
  // Not a wrapper that calls undefined: the runner must see the direction as
  // unregistered and report SKIPPED for it.
  const suite = { rec: type(Rec, { binary: { serialize: (m) => m.marshal() } }) };
  const pair = resolveRegistered(suite, 'rec', 'binary');
  assert.equal(typeof pair.serialize, 'function');
  assert.equal(pair.deserialize, undefined);
});

// toVariant converts a single model payload out to a FieldMap; fromVariant must
// rebuild the class, not hand back a raw FieldMap.

function makeArmClasses() {
  class Payload {
    constructor() { this.city = ''; }
    shout() { return this.city.toUpperCase(); }
  }
  Serify.field()(Payload.prototype, 'city');
  Serify.Model()(Payload);

  class Wrapped {
    constructor(value = new Payload()) { this.value = value; }
  }
  class Bare {}

  class Holder {
    constructor() { this.pick = new Bare(); }
  }
  Serify.sum([Bare, Wrapped])(Holder.prototype, 'pick');
  Serify.Model()(Holder);

  return { Payload, Wrapped, Bare, Holder };
}

test('a sum arm holding a model comes back as that model, not a FieldMap', () => {
  const { Payload, Wrapped, Holder } = makeArmClasses();
  const h = new Holder();
  const p = new Payload();
  p.city = 'Toronto';
  h.pick = new Wrapped(p);

  const back = Serify.fromFieldMap(Holder, Serify.toFieldMap(h));
  assert.ok(back.pick instanceof Wrapped);
  assert.ok(back.pick.value instanceof Payload, `payload is ${back.pick.value}`);
  assert.equal(back.pick.value.city, 'Toronto');
  // The methods are the point: a raw FieldMap has none of them.
  assert.equal(back.pick.value.shout(), 'TORONTO');
});

test('a sum arm holding a scalar is untouched by the model path', () => {
  const { Bare, Holder } = makeArmClasses();
  const h = new Holder();
  h.pick = new Bare();

  const back = Serify.fromFieldMap(Holder, Serify.toFieldMap(h));
  assert.ok(back.pick instanceof Bare);
});

// Each vector's schema is one the library implements, and kinds.json names
// what it must report missing.
test('unsupported kinds match the shared lists', () => {
  const dir = require('node:path').join(__dirname, '..', '..', 'vectors');
  const read = f => JSON.parse(require('node:fs').readFileSync(require('node:path').join(dir, f), 'utf8'));
  for (const v of read('vectors.json')) assert.deepEqual(unsupportedKinds(parseSchemaNode(v.schema)), [], v.name);
  for (const k of read('kinds.json')) {
    assert.deepEqual(unsupportedKinds(parseSchemaNode(k.schema)), k.unsupported, k.name);
  }
});

// An option travels as the sum none | some(T) and an enum as {arm: null}; the
// bare forms fail.
test('options and enums travel tagged', () => {
  const schema = [{ name: 'o', type: 'optional<uint64>' }, { name: 'e', type: 'enum<red,green>' }];
  for (const wire of [{ o: { some: '5' }, e: { green: null } }, { o: { none: null }, e: { red: null } }]) {
    assert.deepEqual(roundTrip(schema, wire).out, wire);
  }
  for (const bad of [
    { o: '5', e: { red: null } },
    { o: null, e: { red: null } },
    { o: { maybe: '5' }, e: { red: null } },
    { o: { none: null }, e: 'red' },
    { o: { none: null }, e: { blue: null } },
  ]) {
    assert.throws(() => decodeFieldMap(bad, schema), undefined, JSON.stringify(bad));
  }
});

// A sum under test travels bare: functions with no model take the Variant.
test('a sum under test decodes to a Variant', () => {
  const schema = parseSchemaNode({ type: 'sum<empty, circle: uint32>', variants: [
    { name: 'empty' }, { name: 'circle', payload: { name: 'circle', type: 'uint32' } }] });
  const v = decodeValue(schema, { circle: 9 });
  assert.ok(v instanceof Variant);
  assert.deepEqual([v.tag, v.value], ['circle', 9]);
  assert.deepEqual(encodeValue(schema, v), { circle: 9 });
});

// The vectors of kinds only some libraries implement: each whose kinds this one
// implements round-trips.
test('the partial vectors round-trip', () => {
  const path = require('node:path').join(__dirname, '..', '..', 'vectors', 'partial', 'vectors.json');
  for (const v of JSON.parse(require('node:fs').readFileSync(path, 'utf8'))) {
    const schema = parseSchemaNode(v.schema);
    if (unsupportedKinds(schema).length > 0) continue;
    setDefinitions(v.definitions ?? {});
    assert.deepEqual(encodeValue(schema, decodeValue(schema, v.data)), v.data, `${v.name} did not round-trip`);
  }
});

test('int is a bigint and bits a boolean[]', () => {
  const schema = [{ name: 'n', type: 'int' }, { name: 'b', type: 'bits' }];
  const fm = decodeFieldMap({ n: '-340282366920938463463374607431768211456', b: '101' }, schema);
  assert.equal(fm.getOptional('n'), -(2n ** 128n));
  assert.deepEqual(fm.getOptional('b'), [true, false, true]);
  for (const bad of [{ n: '', b: '1' }, { n: '1.5', b: '1' }, { n: '1', b: '12' }]) {
    assert.throws(() => decodeFieldMap(bad, schema), undefined, JSON.stringify(bad));
  }
});

// Every float16 and bfloat16 pattern but a NaN's survives decoding and rounding
// back, and a value between two rounds to the nearest.
test('16-bit floats round-trip every pattern', () => {
  for (let bits = 0; bits < 1 << 16; bits++) {
    const h = float16Value(bits);
    if (!Number.isNaN(h)) assert.equal(float16Bits(h), bits, `float16 ${bits.toString(16)}`);
    const bf = bfloat16Value(bits);
    if (!Number.isNaN(bf)) assert.equal(bfloat16Bits(bf), bits, `bfloat16 ${bits.toString(16)}`);
  }
  assert.equal(float16Bits(0.1), 0x2e66);
  assert.equal(float16Bits(65520), 0x7c00);
  assert.equal(float16Bits(NaN), 0x7e00);
});
