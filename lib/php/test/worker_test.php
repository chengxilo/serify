<?php

// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

/**
 * Unit tests for the PHP worker library. Run with `php lib/php/test/worker_test.php`;
 * it exits non-zero on the first failure.
 *
 * No PHPUnit and no composer: the library itself has no dependencies, and a
 * worker loads it with plain require_once, so the tests load it the same way.
 * What is under test here is the part a conformance run cannot reach — see
 * the registration test below.
 */

declare(strict_types=1);

require_once __DIR__ . '/../src/FieldMap.php';
require_once __DIR__ . '/../src/Attributes/SerifyModel.php';
require_once __DIR__ . '/../src/Attributes/SerifyField.php';
require_once __DIR__ . '/../src/SerifyModelHelper.php';
require_once __DIR__ . '/../src/Worker.php';

use Serify\Attributes\SerifyField;
use Serify\Attributes\SerifyModel;
use Serify\FieldMap;
use Serify\SerifyModelHelper;
use Serify\Type;
use Serify\Variant;
use Serify\Worker;

$failures = 0;

function check(bool $ok, string $what): void
{
    global $failures;
    if ($ok) {
        echo "ok   $what\n";
        return;
    }
    echo "FAIL $what\n";
    $failures++;
}

/** A model with a byte layout of its own: one u32, little-endian. */
#[SerifyModel]
class Rec
{
    #[SerifyField('n')]
    public int $n = 0;

    public function marshal(): string
    {
        return pack('V', $this->n);
    }

    public static function unmarshal(string $data): self
    {
        $r = new self();
        $r->n = unpack('V', $data)[1];
        return $r;
    }
}

// ── the shared vectors ───────────────────────────────────────────────────
//
// Every library decodes each wire value and encodes it back, and must give the
// value it came from. The input is decoded the way Worker::run decodes a
// request; the comparison re-reads both sides as objects, so `{}` and `[]`
// stay distinct, and compares them as key-sorted JSON, so "0" and 0 do not.

function canonicalJson(string $json): string
{
    $sort = function (mixed $v) use (&$sort): mixed {
        if ($v instanceof stdClass) {
            $a = (array) $v;
            ksort($a, SORT_STRING);
            return (object) array_map($sort, $a);
        }
        return is_array($v) ? array_map($sort, $v) : $v;
    };
    return json_encode($sort(json_decode($json, false, 512, JSON_THROW_ON_ERROR)), JSON_THROW_ON_ERROR);
}

$parseSchema = Closure::bind(fn (array $a): array => Worker::parseSchemaNode($a, ''), null, Worker::class);
$vectorsJson = file_get_contents(__DIR__ . '/../../vectors/vectors.json');
foreach (json_decode($vectorsJson, false, 512, JSON_THROW_ON_ERROR) as $v) {
    $data = json_encode($v->data, JSON_THROW_ON_ERROR);
    $schema = $parseSchema(json_decode(json_encode($v->schema), true));
    $out = Worker::encodeValue($schema, Worker::decodeValue($schema, json_decode($data, true)));
    check(canonicalJson(json_encode($out)) === canonicalJson($data), "vector {$v->name} round-trips");
}

// Each vector's schema is one the library implements, and kinds.json names
// what it must report missing.
$unsupportedKinds = Closure::bind(fn (array $a): array => Worker::unsupportedKinds($parseSchema($a)), null, Worker::class);
foreach (json_decode($vectorsJson, true, 512, JSON_THROW_ON_ERROR) as $v) {
    check($unsupportedKinds($v['schema']) === [], "vector {$v['name']} needs no unsupported kind");
}
$kindsJson = file_get_contents(__DIR__ . '/../../vectors/kinds.json');
foreach (json_decode($kindsJson, true, 512, JSON_THROW_ON_ERROR) as $k) {
    check($unsupportedKinds($k['schema']) === $k['unsupported'], $k['name']);
}

// The vectors of kinds only some libraries implement: each whose kinds this one
// implements round-trips.
$partialRan = 0;
$partialJson = file_get_contents(__DIR__ . '/../../vectors/partial/vectors.json');
foreach (json_decode($partialJson, false, 512, JSON_THROW_ON_ERROR) as $v) {
    $schemaArr = json_decode(json_encode($v->schema), true);
    if ($unsupportedKinds($schemaArr) !== []) {
        continue;
    }
    $data = json_encode($v->data, JSON_THROW_ON_ERROR);
    $schema = $parseSchema($schemaArr);
    $out = Worker::encodeValue($schema, Worker::decodeValue($schema, json_decode($data, true)));
    check(canonicalJson(json_encode($out)) === canonicalJson($data), "partial vector {$v->name} round-trips");
    $partialRan++;
}
check($partialRan > 0, 'int and bits are implemented, so their vectors run');

// Every float16 and bfloat16 pattern but a NaN's survives decoding and
// rounding back, and a value between two rounds to the nearest.
$halfMismatches = 0;
for ($bits = 0; $bits < 1 << 16; $bits++) {
    $h = Worker::float16Value($bits);
    if (!is_nan($h) && Worker::float16Bits($h) !== $bits) {
        $halfMismatches++;
    }
    $bf = unpack('g', pack('V', $bits << 16))[1];
    if (!is_nan($bf) && Worker::bfloat16Bits($bf) !== $bits) {
        $halfMismatches++;
    }
}
check($halfMismatches === 0, "every 16-bit float pattern round-trips ($halfMismatches mismatches)");
check(Worker::float16Bits(0.1) === 0x2e66, '0.1 rounds to float16 0x2e66');

foreach (['getU32', 'getListU32', 'getStruct', 'getOptionalString', 'getMap'] as $getter) {
    try {
        (new FieldMap())->$getter('gone');
        check(false, "$getter of a missing field throws");
    } catch (\OutOfBoundsException $e) {
        check($e->getMessage() === 'field "gone" not found', "$getter of a missing field throws, naming it");
    }
}
$twoFields = [['name' => 'a', 'type' => 'uint32'], ['name' => 'b', 'type' => 'string']];
try {
    Worker::decodeFieldMap(['a' => 5], $twoFields);
    check(false, 'decoding data that lacks a field throws');
} catch (\RuntimeException $e) {
    check($e->getMessage() === 'field "b" is missing from the data', 'decoding data that lacks a field throws, naming it');
}
try {
    Worker::decodeFieldMap(['a' => 5, 'b' => 'x', 'c' => 1], $twoFields);
    check(false, 'decoding data with a field not in the schema throws');
} catch (\RuntimeException $e) {
    check($e->getMessage() === 'field "c" is not in the schema', 'decoding data with a field not in the schema throws, naming it');
}
$onlyA = new FieldMap();
$onlyA->setU32('a', 5);
try {
    Worker::encodeFieldMap($onlyA, $twoFields);
    check(false, 'encoding a FieldMap that lacks a field throws');
} catch (\RuntimeException $e) {
    check($e->getMessage() === 'field "b" is not set', 'encoding a FieldMap that lacks a field throws, naming it');
}
$withNone = new FieldMap();
$withNone->setOptionalString('note', null);
check($withNone->getOptionalString('note') === null, 'an optional getter returns null for a present none');
check(Worker::float16Bits(65520.0) === 0x7c00, '65520 rounds past the largest float16');

// An option travels as the sum none | some(T) and an enum as {arm: null}; the
// bare forms fail.
$tagged = $parseSchema(['type' => 'struct', 'fields' => [
    ['name' => 'o', 'type' => 'optional<uint64>'],
    ['name' => 'e', 'type' => 'enum<red,green>'],
]]);
foreach ([
    '{"o":"5","e":{"red":null}}',
    '{"o":null,"e":{"red":null}}',
    '{"o":{"maybe":"5"},"e":{"red":null}}',
    '{"o":{"none":null},"e":"red"}',
    '{"o":{"none":null},"e":{"blue":null}}',
] as $bad) {
    $rejected = false;
    try {
        Worker::decodeValue($tagged, json_decode($bad, true));
    } catch (InvalidArgumentException) {
        $rejected = true;
    }
    check($rejected, "rejects $bad");
}

// A sum under test travels bare: functions with no model take the Variant.
$shape = $parseSchema(['type' => 'sum<empty, circle: uint32>', 'variants' => [
    ['name' => 'empty'],
    ['name' => 'circle', 'payload' => ['name' => 'circle', 'type' => 'uint32']],
]]);
$circle = Worker::decodeValue($shape, ['circle' => 9]);
check($circle instanceof Variant && $circle->tag === 'circle' && $circle->value === 9, 'a sum under test decodes to a Variant');
check(Worker::encodeValue($shape, $circle) === ['circle' => 9], 'a Variant under test encodes back');

// ── Worker::resolveRegistered ────────────────────────────────────────────
//
// The test a conformance run cannot replace: an unresolved (type, format) is
// reported SKIPPED, so a spelling resolveRegistered fails to understand yields a
// green run made entirely of SKIPs. The `instanceof Type` separating the two
// spellings is a run-time check, and instanceof against a class that was never
// loaded is silently false.

$asType = ['rec' => new Type(Rec::class, [
    'binary' => [fn(Rec $r): string => $r->marshal(), Rec::unmarshal(...)],
])];
$asArray = ['rec' => [
    'binary' => [fn(FieldMap $fm): string => '', fn(string $d): FieldMap => new FieldMap()],
]];

foreach (['Type' => $asType, 'array' => $asArray] as $name => $suite) {
    $pair = Worker::resolveRegistered($suite, 'rec', 'binary');
    check($pair !== null, "$name registration resolves");
    check(is_callable($pair[0] ?? null), "$name registration keeps its serializer");
    check(is_callable($pair[1] ?? null), "$name registration keeps its deserializer");
}

check(Worker::resolveRegistered($asType, 'rec', 'json') === null, 'unknown format resolves to null');
check(Worker::resolveRegistered($asType, 'nope', 'binary') === null, 'unknown type resolves to null (Type)');
check(Worker::resolveRegistered($asArray, 'nope', 'binary') === null, 'unknown type resolves to null (array)');

// ── A model-backed format converts FieldMap <-> model on both sides ───────

$pair = Worker::resolveRegistered($asType, 'rec', 'binary');
if ($pair === null) {
    // Already reported above; going on would only turn those failures into a
    // fatal that hides the tests below.
    check(false, 'model conversion (skipped: the Type registration resolved to nothing)');
} else {
    $fm = new FieldMap();
    $fm->setU32('n', 7);
    check(bin2hex($pair[0]($fm)) === '07000000', 'model serializer receives the model, not the FieldMap');
    check($pair[1](pack('V', 9))->getU32('n') === 9, 'model deserializer returns the model, and serify maps it back');
}

// ── A Type with no model passes the FieldMap straight through ─────────────
//
// The path a type with no natural class needs; the audit fixtures mutate a
// FieldMap on purpose and would break if serify tried to bind one to a model.

$modelLess = ['raw' => new Type(null, [
    'binary' => [fn(FieldMap $fm): string => $fm->getString('s'), fn(string $d): FieldMap => new FieldMap()],
])];
$pair = Worker::resolveRegistered($modelLess, 'raw', 'binary');
if ($pair === null) {
    check(false, 'a Type with no model resolves at all');
} else {
    $fm = new FieldMap();
    $fm->setString('s', 'through');
    check($pair[0]($fm) === 'through', 'a Type with no model hands the serializer the FieldMap itself');
}

// ── The '*' wildcard, which backs the single-type Worker::run ─────────────

$wild = ['*' => ['*' => [fn(FieldMap $fm): string => 'w', fn(string $d): FieldMap => new FieldMap()]]];
check(Worker::resolveRegistered($wild, 'anything', 'anyhow') !== null, 'the * wildcard still matches any (type, format)');

// ── A sum arm whose payload is a model ────────────────────────────────────
//
// Both directions need converting: a duck-type check satisfies no model going
// out, and coming back a raw FieldMap cannot be assigned to a typed property.

#[SerifyModel]
class ArmPayload
{
    #[SerifyField] public string $city = '';
}

/** arity 1, and the one property is a model. */
class Wrapped
{
    public function __construct(public ArmPayload $value = new ArmPayload()) {}
}

class Bare {}

#[SerifyModel]
class ArmHolder
{
    #[SerifyField] public Bare|Wrapped $pick;
}

$payload = new ArmPayload();
$payload->city = 'Toronto';
$holder = new ArmHolder();
$holder->pick = new Wrapped($payload);

$back = SerifyModelHelper::fromFieldMap(SerifyModelHelper::toFieldMap($holder), ArmHolder::class);
check($back->pick instanceof Wrapped, 'a sum arm holding a model stays its own arm class');
check($back->pick->value instanceof ArmPayload,
    'a sum arm holding a model comes back as that model, not a FieldMap');
check($back->pick->value->city === 'Toronto', 'the arm payload keeps its field values');

$holder->pick = new Bare();
$back = SerifyModelHelper::fromFieldMap(SerifyModelHelper::toFieldMap($holder), ArmHolder::class);
check($back->pick instanceof Bare, 'a unit arm is untouched by the model path');

echo $failures === 0 ? "\nall tests passed\n" : "\n$failures test(s) failed\n";
exit($failures === 0 ? 0 : 1);
