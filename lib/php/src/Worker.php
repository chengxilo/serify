<?php
// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

namespace Serify;

// resolveRegistered() below names Type, and a worker require_once's this
// library by hand rather than through an autoloader — so Worker.php loads its
// own dependency instead of making every worker remember a second line.
require_once __DIR__ . '/Type.php';

/**
 * Worker — NDJSON protocol loop for the serify conformance harness.
 *
 * Usage:
 *   Worker::run(
 *       serialize: fn(FieldMap $fm): string => $yourSerializer($fm),
 *       deserialize: fn(string $bytes): FieldMap => $yourDeserializer($bytes),
 *   );
 */
class Worker
{
    /**
     * Look one (type, format) up across both registration spellings: a Type,
     * which may carry a model, or the older format -> [serialize, deserialize]
     * array. Null means the worker does not implement it. '*' matches any
     * type/format and backs the single-type run() below.
     *
     * Public, and separate from runSuite, so it can be tested without a runner: a
     * registration shape this fails to understand is reported SKIPPED, which
     * reads exactly like a worker that does not implement the type.
     *
     * @param array<string, Type|array<string, array{0: ?callable, 1: ?callable}>> $suite
     * @return array{0: ?callable, 1: ?callable}|null
     */
    public static function resolveRegistered(array $suite, string $type, string $format): ?array
    {
        $entry = $suite[$type] ?? $suite['*'] ?? null;
        if ($entry instanceof Type) {
            return $entry->resolve($format);
        }
        if (!is_array($entry)) {
            return null;
        }
        $pair = $entry[$format] ?? $entry['*'] ?? null;
        return is_array($pair) ? $pair : null;
    }

    /**
     * The protocol revision this library speaks. The runner requires an exact
     * match and refuses to start a worker reporting anything else.
     */
    private const PROTOCOL_VERSION = 3;

    /** Single-type worker: handles whatever type/format the runner asks for. */
    public static function run(callable $serialize, callable $deserialize): void
    {
        self::runSuite(['*' => ['*' => [$serialize, $deserialize]]]);
    }

    /**
     * Multi-type worker. $suite maps a type name to a Type — which carries the
     * model its format functions speak — or to the older format name ->
     * [serialize, deserialize] array, which still works and is what a type with
     * no natural class wants. A (type, format) that is not registered is
     * reported to the runner as SKIPPED rather than failing the run.
     *
     * @param array<string, Type|array<string, array{0: ?callable, 1: ?callable}>> $suite
     */
    public static function runSuite(array $suite): void
    {
        $schema = null;
        $serialize = null;
        $deserialize = null;
        $auditEnabled = false;

        $runner = self::connectToRunner();

        while (($line = fgets($runner)) !== false) {
            $line = trim($line);
            if ($line === '') {
                continue;
            }

            $msg = json_decode($line, true);
            if (!is_array($msg)) {
                // Answered rather than dropped: the runner would otherwise wait
                // out its timeout.
                self::emit($runner, ['op' => '', 'status' => 'ERROR', 'error' => 'malformed request: ' . json_last_error_msg()]);
                continue;
            }

            $op = $msg['op'] ?? '';
            $id = (string) ($msg['id'] ?? '');

            switch ($op) {
                case 'ping':
                    self::emit($runner, [
                        'op' => 'ping',
                        'status' => 'OK',
                        'protocol_version' => self::PROTOCOL_VERSION,
                        'domains' => new \stdClass(),
                    ]);
                    break;

                case 'bind':
                    $schema = self::parseSchemaNode($msg['schema'], '');
                    $auditEnabled = (bool) ($msg['audit'] ?? false);
                    $pair = self::resolveRegistered($suite, (string) ($msg['type'] ?? ''), (string) ($msg['format'] ?? ''));
                    if ($pair === null) {
                        $serialize = null;
                        $deserialize = null;
                        self::emit($runner, ['op' => 'bind', 'status' => 'SKIPPED']);
                        break;
                    }
                    $kinds = self::unsupportedKinds($schema);
                    if ($kinds !== []) {
                        $serialize = null;
                        $deserialize = null;
                        self::emit($runner, ['op' => 'bind', 'status' => 'UNSUPPORTED', 'kinds' => $kinds]);
                        break;
                    }
                    [$serialize, $deserialize] = $pair;
                    self::emit($runner, ['op' => 'bind', 'status' => 'OK']);
                    break;

                case 'serialize':
                    try {
                        $fm = self::decodeValue($schema, $msg['data']);

                        $before = $auditEnabled ? self::auditView($schema, $fm) : null;

                        $bytes = $serialize($fm);
                        $hex = bin2hex($bytes);

                        $audit = [];
                        if ($auditEnabled && $before !== null) {
                            // Mutation: compare before/after. On a model format
                            // the live state is the model, not the caller's $fm.
                            if ($serialize instanceof ModelSerializer) {
                                $mb = $serialize->auditBefore();
                                $mp = $serialize->auditProbe();
                                if ($mb !== null) {
                                    $before = self::auditView($schema, $mb);
                                }
                                $after = self::auditView($schema, $mp ?? $fm);
                            } else {
                                $after = self::auditView($schema, $fm);
                            }
                            $diffs = self::dictDiffs($before, $after);
                            if (!empty($diffs)) {
                                $audit['mutations'] = $diffs;
                            }

                            // Output zero-copy is not detectable (or possible) in
                            // PHP: strings are copy-on-write values, so model
                            // fields can never mutably alias the output buffer.

                            // Stability: serialize again
                            $bytes2 = null;
                            try {
                                $bytes2 = $serialize($fm);
                            } catch (\Throwable $e) {
                                $audit['stable'] = false;
                                $audit['stable_error'] = $e->getMessage();
                            }
                            if ($bytes2 !== null && $hex !== bin2hex($bytes2)) {
                                $audit['stable'] = false;
                            }
                        }

                        $resp = ['id' => $id, 'op' => 'serialize', 'status' => 'OK', 'hex' => $hex];
                        if (!empty($audit)) {
                            $resp['audit'] = $audit;
                        }
                        self::emit($runner, $resp);
                    } catch (\Throwable $e) {
                        self::emit($runner, ['id' => $id, 'op' => 'serialize', 'status' => 'ERROR', 'error' => $e->getMessage()]);
                    }
                    break;

                case 'deserialize':
                    try {
                        $bytes = hex2bin($msg['hex']);
                        $bufSnapshot = $auditEnabled ? $bytes : null;

                        $fm = $deserialize($bytes);
                        $data = self::encodeValue($schema, $fm);

                        $audit = [];
                        if ($auditEnabled && $bufSnapshot !== null) {
                            // Input-buffer mutation
                            if ($bufSnapshot !== $bytes) {
                                $audit['input_mutated'] = true;
                            }

                            // Deser-stability: re-deserialize from a clone
                            $fm2 = null;
                            try {
                                $bufClone = $bufSnapshot;
                                $fm2 = $deserialize($bufClone);
                            } catch (\Throwable $e) {
                                $audit['deser_stable'] = false;
                                $audit['deser_stable_error'] = $e->getMessage();
                            }
                            if ($fm2 !== null && self::encodeValue($schema, $fm2) !== $data) {
                                $audit['deser_stable'] = false;
                            }

                            // Zero-copy: XOR-flip, check, restore
                            $zc = self::detectRootZeroCopy($fm, $bytes);
                            if (!empty($zc)) {
                                $audit['zero_copy_fields'] = $zc;
                            }
                        }

                        $resp = ['id' => $id, 'op' => 'deserialize', 'status' => 'OK', 'data' => $data];
                        if (!empty($audit)) {
                            $resp['audit'] = $audit;
                        }
                        self::emit($runner, $resp);
                    } catch (\Throwable $e) {
                        self::emit($runner, ['id' => $id, 'op' => 'deserialize', 'status' => 'ERROR', 'error' => $e->getMessage()]);
                    }
                    break;

                case 'exit':
                    exit(0);

                default:
                    self::emit($runner, ['id' => $id, 'op' => $op, 'status' => 'ERROR', 'error' => "unknown op \"$op\""]);
            }
        }
        fclose($runner);
    }

    // ── Schema parsing ────────────────────────────────────────────────────

    private static function parseSchemaFields(array $arr): array
    {
        $result = [];
        foreach ($arr as $f) {
            $result[] = self::parseSchemaNode($f, (string) $f['name']);
        }
        return $result;
    }

    /** Parses one schema node: a named field, or, named '', the type under test. */
    private static function parseSchemaNode(array $f, string $name): array
    {
        if (!isset($f['type'])) {
            throw new \InvalidArgumentException("schema node \"$name\" has no type");
        }
        return [
            'name' => $name,
            'type' => (string) $f['type'],
            'fields' => self::parseSchemaFields($f['fields'] ?? []),
            'variants' => self::parseSchemaVariants($f['variants'] ?? []),
            'tags' => (array) ($f['tags'] ?? []),
            'key' => isset($f['key']) ? self::parseSchemaNode($f['key'], 'k') : null,
        ];
    }

    /** Every kind this library implements: the names a schema type string starts with. */
    private const KINDS = [
        'uint8', 'uint16', 'uint32', 'uint64', 'uint128', 'int8', 'int16', 'int32', 'int64', 'int128',
        'float32', 'float64', 'bool', 'string', 'bytes', 'struct', 'optional', 'list', 'array', 'map',
        'enum', 'sum', 'int', 'bits', 'float16', 'bfloat16', 'set', 'bag', 'omap',
    ];

    /**
     * Every kind in the schema this library does not implement, sorted. An
     * unknown kind's parameters are not looked into, since nothing here knows
     * their shape.
     *
     * @return list<string>
     */
    private static function unsupportedKinds(array $root): array
    {
        $missing = [];
        $typ = function (string $t) use (&$typ, &$missing): void {
            $open = strpos($t, '<');
            $base = $open === false ? $t : substr($t, 0, $open);
            if (!in_array($base, self::KINDS, true)) {
                $missing[$base] = true;
                return;
            }
            if ($open === false || $base === 'enum' || $base === 'sum') {
                return;
            }
            $params = self::splitTopLevel(substr($t, $open + 1, str_ends_with($t, '>') ? -1 : null));
            foreach ($base === 'array' ? array_slice($params, 0, 1) : $params as $p) {
                $typ(trim($p));
            }
        };
        $field = function (array $sf) use (&$field, $typ): void {
            $typ($sf['type']);
            foreach ($sf['fields'] as $f) {
                $field($f);
            }
            foreach ($sf['variants'] as $v) {
                if ($v['payload'] !== null) {
                    $field($v['payload']);
                }
            }
            if (($sf['key'] ?? null) !== null) {
                $field($sf['key']);
            }
        };
        $field($root);
        $kinds = array_map('strval', array_keys($missing));
        sort($kinds, SORT_STRING);
        return $kinds;
    }

    /** Splits on every comma not nested inside <> or []. */
    private static function splitTopLevel(string $s): array
    {
        $parts = [];
        $depth = 0;
        $start = 0;
        for ($i = 0, $n = strlen($s); $i < $n; $i++) {
            $c = $s[$i];
            if ($c === '<' || $c === '[') {
                $depth++;
            } elseif ($c === '>' || $c === ']') {
                $depth--;
            } elseif ($c === ',' && $depth === 0) {
                $parts[] = substr($s, $start, $i - $start);
                $start = $i + 1;
            }
        }
        $parts[] = substr($s, $start);
        return $parts;
    }

    /** One arm of a sum: a tag and its payload schema (null for a unit variant). */
    private static function parseSchemaVariants(?array $arr): array
    {
        $result = [];
        foreach ($arr ?? [] as $v) {
            $payload = $v['payload'] ?? null;
            $result[] = [
                'name' => (string) ($v['name'] ?? ''),
                'payload' => $payload === null ? null : self::parseSchemaNode($payload, (string) $payload['name']),
            ];
        }
        return $result;
    }

    private static function findSchemaVariant(array $sf, string $tag): array
    {
        foreach ($sf['variants'] ?? [] as $sv) {
            if ($sv['name'] === $tag) {
                return $sv;
            }
        }
        throw new \RuntimeException("unknown variant \"$tag\"");
    }

    // ── 16-bit floats ────────────────────────────────────────────────────
    //
    // A float16 is rounded by hand, the way the Go and Rust libraries do it; a
    // bfloat16 is a float32's top 16 bits.

    private static function halfBits($v): int
    {
        $b = is_string($v) ? hex2bin($v) : false;
        if ($b === false || strlen($b) !== 2) {
            throw new \InvalidArgumentException('expected 2 bytes of hex, got ' . json_encode($v));
        }
        return unpack('v', $b)[1];
    }

    /** $x rounded to the nearest float16, ties to even; a NaN is made quiet. */
    public static function float16Bits(float $x): int
    {
        $b = unpack('P', pack('e', $x))[1];
        $sign = (($b >> 63) & 1) << 15;
        $exp = ($b >> 52) & 0x7ff;
        $mant = $b & 0xFFFFFFFFFFFFF;
        $inf = $sign | 0x7c00;
        if ($exp === 0x7ff) {
            return $mant === 0 ? $inf : $inf | ($mant >> 42) | 0x200;
        }
        if ($exp === 0) {
            return $sign;
        }
        $m = $mant | (1 << 52);
        $e = $exp - 1023 + 15;
        if ($e <= 0) {
            return $sign | self::roundShift($m, 42 + (1 - $e));
        }
        $r = self::roundShift($m, 42);
        if ($r === 1 << 11) {
            $r >>= 1;
            $e++;
        }
        return $e >= 31 ? $inf : $sign | ($e << 10) | ($r & 0x3ff);
    }

    /** The value a float16 holds, exactly. */
    public static function float16Value(int $bits): float
    {
        $e = ($bits >> 10) & 0x1f;
        $m = $bits & 0x3ff;
        if ($e === 31) {
            $x = $m === 0 ? INF : unpack('e', pack('P', (0x7ff << 52) | ($m << 42)))[1];
        } else {
            $x = $e === 0 ? $m * 2 ** -24 : ($m | 0x400) * 2.0 ** ($e - 25);
        }
        return ($bits & 0x8000) !== 0 ? -$x : $x;
    }

    /** $x rounded to the nearest bfloat16, ties to even; a NaN is made quiet. */
    public static function bfloat16Bits(float $x): int
    {
        $bits = unpack('V', pack('g', $x))[1];
        if (($bits & 0x7fffffff) > 0x7f800000) {
            return ($bits >> 16) | 0x0040;
        }
        return (($bits + 0x7fff + (($bits >> 16) & 1)) >> 16) & 0xffff;
    }

    private static function roundShift(int $m, int $s): int
    {
        if ($s > 62) {
            return 0;
        }
        $q = $m >> $s;
        $rem = $m & ((1 << $s) - 1);
        $half = 1 << ($s - 1);
        return $rem > $half || ($rem === $half && ($q & 1) === 1) ? $q + 1 : $q;
    }

    // ── Decode ────────────────────────────────────────────────────────────

    /**
     * The one-key object a sum, an option or an enum travels as.
     *
     * @return array{0: string, 1: mixed}
     */
    private static function singleTag($v): array
    {
        if (!is_array($v) || count($v) !== 1) {
            throw new \InvalidArgumentException('expected a one-key object, got ' . json_encode($v));
        }
        $tag = array_key_first($v);
        return [(string) $tag, $v[$tag]];
    }

    /**
     * Decodes the "data" of a request, a value of the type under test: a
     * FieldMap for a record, a Variant for a sum, the arm's name for an enum.
     */
    public static function decodeValue(array $root, $data)
    {
        $tmp = new FieldMap();
        self::decodeField($tmp, $root, $data);
        return $tmp->raw()[$root['name']];
    }

    /** The inverse of decodeValue. */
    public static function encodeValue(array $root, $v)
    {
        return self::encodeField($root, $v);
    }

    public static function decodeFieldMap(array $data, array $schema): FieldMap
    {
        $fm = new FieldMap();
        foreach ($schema as $sf) {
            $name = $sf['name'];
            if (!array_key_exists($name, $data)) {
                continue;
            }
            self::decodeField($fm, $sf, $data[$name]);
        }
        return $fm;
    }

    private static function decodeField(FieldMap $fm, array $sf, $v): void
    {
        $name = $sf['name'];
        $type = $sf['type'];

        switch ($type) {
            case 'uint8':
            case 'uint16':
            case 'uint32':
                $fm->setU32($name, (int) $v);
                break;
            case 'uint64':
            case 'uint128':
                $fm->setU64($name, (string) $v);
                break;
            case 'int8':
            case 'int16':
            case 'int32':
                $fm->setI32($name, (int) $v);
                break;
            case 'int64':
            case 'int128':
                $fm->setI64($name, (string) $v);
                break;
            case 'float32':
                // PHP unpack: 'g' = little-endian float (the wire byte order).
                $b = hex2bin($v);
                $fm->setF32($name, unpack('g', $b)[1]);
                break;
            case 'float64':
                $b = hex2bin($v);
                $fm->setF64($name, unpack('e', $b)[1]);
                break;
            // float16 and bfloat16 are held as the float that holds every value
            // of either exactly.
            case 'float16':
                $fm->setF32($name, self::float16Value(self::halfBits($v)));
                break;
            case 'bfloat16':
                $fm->setF32($name, unpack('g', pack('V', self::halfBits($v) << 16))[1]);
                break;
            case 'bool':
                $fm->setBool($name, (bool) $v);
                break;
            case 'string':
                $fm->setString($name, (string) $v);
                break;
            case 'bytes':
                $fm->setBytes($name, hex2bin($v));
                break;
            // int: a decimal string of any size, held as that string, as a
            // 64-bit integer is: a PHP int holds neither.
            case 'int':
                if (!is_string($v) || preg_match('/^-?[0-9]+$/', $v) !== 1) {
                    throw new \InvalidArgumentException('int must be a decimal string, got ' . json_encode($v));
                }
                $fm->setRaw($name, $v);
                break;
            // bits: a string of 0 and 1, held as the bool array a list<bool> is.
            case 'bits':
                if (!is_string($v) || preg_match('/^[01]*$/', $v) !== 1) {
                    throw new \InvalidArgumentException('bits must be a string of 0 and 1, got ' . json_encode($v));
                }
                $fm->setRaw($name, array_map(fn(string $c): bool => $c === '1', $v === '' ? [] : str_split($v)));
                break;
            case 'struct':
                $fm->setStruct($name, self::decodeFieldMap((array) $v, $sf['fields']));
                break;
            default:
                if (str_starts_with($type, 'list<')) {
                    $elem = substr($type, 5, -1);
                    self::decodeList($fm, $sf, $elem, (array) $v);
                } elseif (str_starts_with($type, 'set<') || str_starts_with($type, 'bag<')) {
                    // Held as the list it travels as; the order is the runner's to ignore.
                    self::decodeList($fm, $sf, substr($type, 4, -1), (array) $v);
                } elseif (($sf['key'] ?? null) !== null) {
                    $fm->setRaw($name, self::decodeEntries($sf, $v));
                } elseif (str_starts_with($type, 'optional<')) {
                    $elem = substr($type, 9, -1);
                    self::decodeOptional($fm, $sf, $elem, $v);
                } elseif (str_starts_with($type, 'array<')) {
                    // An array<T,N> is a list whose length the schema fixes, so
                    // it shares decodeList outright and adds only the length
                    // check.
                    [$elem, $n] = self::splitArrayType($type);
                    self::decodeList($fm, $sf, $elem, (array) $v);
                    $got = count($fm->raw()[$name]);
                    if ($got !== $n) {
                        throw new \InvalidArgumentException("array $name: expected $n elements, got $got");
                    }
                } elseif (str_starts_with($type, 'enum<')) {
                    // enum<a,b,c>: {arm: null}, like a sum's unit arm, held as
                    // the arm's name.
                    [$arm, $payload] = self::singleTag($v);
                    if ($payload !== null) {
                        throw new \InvalidArgumentException("enum arm \"$arm\" carries " . json_encode($payload) . ', not null');
                    }
                    if (!in_array($arm, array_map('trim', explode(',', substr($type, 5, -1))), true)) {
                        throw new \InvalidArgumentException("\"$arm\" is not an arm of $type");
                    }
                    $fm->setString($name, $arm);
                } elseif (str_starts_with($type, 'sum<')) {
                    self::decodeSum($fm, $sf, $v);
                } elseif (str_starts_with($type, 'map<')) {
                    [, $valType] = self::splitMapTypes($type);
                    $fm->setMap($name, self::decodeMap($valType, $sf['fields'], (array) $v));
                } else {
                    // Breaking out would leave the field absent from the
                    // FieldMap, surfacing far downstream as a missing value.
                    throw new \InvalidArgumentException("unknown type \"$type\"");
                }
                break;
        }
    }

    /**
     * Decode a sum wire value {tag: payload} (payload null for a unit variant)
     * into a Variant, decoding the payload per the variant's own schema.
     */
    private static function decodeSum(FieldMap $fm, array $sf, $v): void
    {
        [$tag, $payload] = self::singleTag($v);
        $sv = self::findSchemaVariant($sf, $tag);
        if ($sv['payload'] === null) {
            if ($payload !== null) {
                throw new \InvalidArgumentException("variant \"$tag\" carries nothing, got " . json_encode($payload));
            }
            $fm->setVariant($sf['name'], $tag);
            return;
        }
        $tmp = new FieldMap();
        self::decodeField($tmp, $sv['payload'], $payload);
        $fm->setVariant($sf['name'], $tag, $tmp->raw()[$sv['payload']['name']]);
    }

    /** Split "array<T,N>" into its element type and length. */
    private static function splitArrayType(string $type): array
    {
        $inner = substr($type, 6, -1);
        $comma = strrpos($inner, ',');
        return [trim(substr($inner, 0, $comma)), (int) trim(substr($inner, $comma + 1))];
    }

    /**
     * Element types a list may carry: every scalar, plus a nested struct.
     *
     * @var string[]
     */
    private const LIST_ELEMS = [
        'uint8', 'uint16', 'uint32', 'uint64', 'uint128',
        'int8', 'int16', 'int32', 'int64', 'int128',
        'float32', 'float64', 'bool', 'string', 'bytes', 'int', 'bits', 'float16', 'bfloat16',
        'struct',
    ];

    /**
     * Decode every element through decodeField, so a list supports exactly the
     * element types a bare field does.
     */
    private static function decodeList(FieldMap $fm, array $sf, string $elem, array $arr): void
    {
        if (!in_array($elem, self::LIST_ELEMS, true)) {
            throw new \InvalidArgumentException("unsupported list element type \"$elem\"");
        }
        if ($elem === 'struct') {
            $fm->setListStruct($sf['name'], array_map(
                fn($x) => self::decodeFieldMap((array) $x, $sf['fields']),
                $arr
            ));
            return;
        }

        $elemSf = ['name' => 'e', 'type' => $elem, 'fields' => $sf['fields'] ?? []];
        $out = [];
        foreach ($arr as $i => $item) {
            $tmp = new FieldMap();
            self::decodeField($tmp, $elemSf, $item);
            $out[] = $tmp->raw()['e'];
        }
        $fm->setRaw($sf['name'], $out);
    }

    private static function decodeOptional(FieldMap $fm, array $sf, string $elem, $tagged): void
    {
        [$tag, $v] = self::singleTag($tagged);
        if ($tag !== 'none' && $tag !== 'some') {
            throw new \InvalidArgumentException("an option is none or some, not \"$tag\"");
        }
        if ($tag === 'none') {
            if ($v !== null) {
                throw new \InvalidArgumentException('option none carries ' . json_encode($v) . ', not null');
            }
            switch ($elem) {
                case 'string':
                    $fm->setOptionalString($sf['name'], null);
                    break;
                case 'struct':
                    $fm->setOptionalStruct($sf['name'], null);
                    break;
                default:
                    $fm->setRaw($sf['name'], null);
                    break;
            }
            return;
        }
        if (str_starts_with($elem, 'optional<')) {
            $tmp = new FieldMap();
            self::decodeField($tmp, ['name' => $sf['name'], 'type' => $elem, 'fields' => $sf['fields'], 'tags' => $sf['tags']], $v);
            $fm->setRaw($sf['name'], new Some($tmp->raw()[$sf['name']]));
            return;
        }
        switch ($elem) {
            case 'string':
                $fm->setOptionalString($sf['name'], (string) $v);
                break;
            case 'struct':
                $fm->setOptionalStruct($sf['name'], self::decodeFieldMap((array) $v, $sf['fields']));
                break;
            default:
                $tmp = new FieldMap();
                self::decodeField($tmp, ['name' => $sf['name'], 'type' => $elem, 'fields' => $sf['fields'], 'tags' => $sf['tags']], $v);
                $raw = $tmp->raw();
                if (array_key_exists($sf['name'], $raw)) {
                    $fm->setRaw($sf['name'], $raw[$sf['name']]);
                }
                break;
        }
    }

    // ── Encode ────────────────────────────────────────────────────────────

    public static function encodeFieldMap(FieldMap $fm, array $schema): array
    {
        $out = [];
        foreach ($schema as $sf) {
            $name = $sf['name'];
            if (!$fm->has($name)) {
                continue;
            }
            $out[$name] = self::encodeField($sf, $fm->raw()[$name]);
        }
        return $out;
    }

    private static function encodeField(array $sf, $v)
    {
        $type = $sf['type'];
        switch ($type) {
            case 'uint8':
            case 'uint16':
            case 'uint32':
            case 'int8':
            case 'int16':
            case 'int32':
                // Cast: setI64 stores every integer as a decimal string, since
                // PHP's int cannot hold the 64-bit range. At 32 bits or less it
                // always can, and the wire wants a JSON number here, not "1".
                return (int) $v;
            case 'bool':
            case 'string':
                return $v;
            case 'uint64':
            case 'uint128':
            case 'int64':
            case 'int128':
            case 'int':
                return (string) $v;
            case 'bits':
                return implode('', array_map(fn(bool $b): string => $b ? '1' : '0', $v));
            case 'float32':
                return bin2hex(pack('g', (float) $v));
            case 'float64':
                return bin2hex(pack('e', (float) $v));
            case 'float16':
                return bin2hex(pack('v', self::float16Bits((float) $v)));
            case 'bfloat16':
                return bin2hex(pack('v', self::bfloat16Bits((float) $v)));
            case 'bytes':
                return bin2hex((string) $v);
            case 'struct':
                return self::encodeFieldMap($v, $sf['fields']);
            default:
                if (str_starts_with($type, 'list<')) {
                    $elem = substr($type, 5, -1);
                    return self::encodeList($sf, $elem, $v);
                } elseif (str_starts_with($type, 'set<') || str_starts_with($type, 'bag<')) {
                    return self::encodeList($sf, substr($type, 4, -1), $v);
                } elseif (($sf['key'] ?? null) !== null) {
                    return self::encodeEntries($sf, $v);
                } elseif (str_starts_with($type, 'optional<')) {
                    $elem = substr($type, 9, -1);
                    return self::encodeOptional($sf, $elem, $v);
                } elseif (str_starts_with($type, 'array<')) {
                    [$elem, ] = self::splitArrayType($type);
                    return self::encodeList($sf, $elem, $v);
                } elseif (str_starts_with($type, 'enum<')) {
                    return [(string) $v => null];
                } elseif (str_starts_with($type, 'sum<')) {
                    return self::encodeSum($sf, $v);
                } elseif (str_starts_with($type, 'map<')) {
                    [, $valType] = self::splitMapTypes($type);
                    return self::encodeMap($valType, $sf['fields'], (array) $v);
                } else {
                    throw new \InvalidArgumentException("unknown type \"$type\"");
                }
                return $v;
        }
    }

    /** Inverse of decodeSum: a Variant becomes {tag: payload}. */
    private static function encodeSum(array $sf, $v): array
    {
        if (!$v instanceof Variant) {
            throw new \RuntimeException("expected a Variant for sum field \"{$sf['name']}\"");
        }
        $sv = self::findSchemaVariant($sf, $v->tag);
        return [$v->tag => $sv['payload'] === null ? null : self::encodeField($sv['payload'], $v->value)];
    }

    /**
     * Inverse of decodeList: every element goes back out through encodeField, so
     * the two directions cannot cover different element types. The old version
     * fell through to returning the array untouched for anything it did not name.
     */
    private static function encodeList(array $sf, string $elem, $v): array
    {
        if (!in_array($elem, self::LIST_ELEMS, true)) {
            throw new \InvalidArgumentException("unsupported list element type \"$elem\"");
        }
        if ($elem === 'struct') {
            return array_map(fn($x) => self::encodeFieldMap($x, $sf['fields']), (array) $v);
        }

        $elemSf = ['name' => 'e', 'type' => $elem, 'fields' => $sf['fields'] ?? []];
        return array_map(fn($x) => self::encodeField($elemSf, $x), (array) $v);
    }

    private static function encodeOptional(array $sf, string $elem, $v): array
    {
        if ($v === null) {
            return ['none' => null];
        }
        if (str_starts_with($elem, 'optional<')) {
            if (!$v instanceof Some) {
                throw new \InvalidArgumentException("expected a Some for nested option field \"{$sf['name']}\"");
            }
            return ['some' => self::encodeField(['name' => $sf['name'], 'type' => $elem, 'fields' => $sf['fields'], 'tags' => $sf['tags']], $v->value)];
        }
        switch ($elem) {
            case 'string':
                return ['some' => $v];
            case 'struct':
                return ['some' => self::encodeFieldMap($v, $sf['fields'])];
            default:
                return ['some' => self::encodeField(['name' => $sf['name'], 'type' => $elem, 'fields' => $sf['fields'], 'tags' => $sf['tags']], $v)];
        }
    }

    // ── Map helpers ───────────────────────────────────────────────────────

    /** The schemas of an entry's key and value, named "k" and "v". */
    private static function entrySchemas(array $sf): array
    {
        [, $valType] = self::splitMapTypes($sf['type']);
        return [
            ['name' => 'k'] + $sf['key'],
            ['name' => 'v', 'type' => $valType, 'fields' => $sf['fields'], 'variants' => [], 'tags' => [], 'key' => null],
        ];
    }

    /**
     * An omap, or a map whose key no JSON object can carry, travels as [key,
     * value] entries and is held as a list of [key, value] pairs, in order.
     */
    private static function decodeEntries(array $sf, $v): array
    {
        [$keySf, $valSf] = self::entrySchemas($sf);
        $out = [];
        foreach ((array) $v as $i => $pair) {
            if (!is_array($pair) || count($pair) !== 2) {
                throw new \InvalidArgumentException("[$i]: an entry is a [key, value] pair, got " . json_encode($pair));
            }
            $tmp = new FieldMap();
            self::decodeField($tmp, $keySf, $pair[0]);
            self::decodeField($tmp, $valSf, $pair[1]);
            $out[] = [$tmp->raw()['k'], $tmp->raw()['v']];
        }
        return $out;
    }

    private static function encodeEntries(array $sf, $v): array
    {
        [$keySf, $valSf] = self::entrySchemas($sf);
        return array_map(
            fn(array $e): array => [self::encodeField($keySf, $e[0]), self::encodeField($valSf, $e[1])],
            $v,
        );
    }

    private static function splitMapTypes(string $type): array
    {
        $inner = substr($type, strpos($type, '<') + 1, -1);
        $depth = 0;
        for ($i = 0; $i < strlen($inner); $i++) {
            $ch = $inner[$i];
            if ($ch === '<' || $ch === '[') {
                $depth++;
            } elseif ($ch === '>' || $ch === ']') {
                $depth--;
            } elseif ($ch === ',' && $depth === 0) {
                return [trim(substr($inner, 0, $i)), trim(substr($inner, $i + 1))];
            }
        }
        return ['', trim($inner)];
    }

    /**
     * Decodes every value through decodeField, so a map supports exactly the
     * value types a bare field does.
     */
    private static function decodeMap(string $valType, array $nestedSchema, array $obj): array
    {
        $valSf = ['name' => 'v', 'type' => $valType, 'fields' => $nestedSchema, 'variants' => [], 'tags' => []];
        $m = [];
        foreach ($obj as $k => $item) {
            $tmp = new FieldMap();
            self::decodeField($tmp, $valSf, $item);
            $m[$k] = $tmp->raw()['v'];
        }
        return $m;
    }

    private static function encodeMap(string $valType, array $nestedSchema, array $m): object
    {
        $valSf = ['name' => 'v', 'type' => $valType, 'fields' => $nestedSchema, 'variants' => [], 'tags' => []];
        ksort($m);
        $out = [];
        foreach ($m as $k => $item) {
            $out[$k] = self::encodeField($valSf, $item);
        }
        // Cast so an empty map JSON-encodes as {}, not [] (a PHP array cannot
        // tell the two apart).
        return (object) $out;
    }

    // ── Audit helpers ─────────────────────────────────────────────────────
    //
    // The methods below are low-level audit helpers used only by the run loop
    // (below) when --audit is passed. A worker driven by the serify runner
    // never calls them directly: register serialize/deserialize in a suite and
    // the run loop handles audit itself. They are private, not public —
    // detectZeroCopy mutates its buffer argument in place with no
    // synchronization, which is only safe because the NDJSON loop that calls
    // it is strictly sequential; a public method would invite a caller to run
    // it against a buffer shared with concurrent code.

    /**
     * Recursively walks a FieldMap and collects a snapshot of every byte-string value.
     */
    private static function collectByteSnaps(FieldMap $fm, array &$snaps): void
    {
        $keys = array_keys($fm->raw());
        sort($keys);
        foreach ($keys as $k) {
            $v = $fm->raw()[$k];
            if (is_string($v) && !self::isPrintableUtf8($v)) {
                $snaps[] = ['fm' => $fm, 'key' => $k, 'orig' => $v];
            } elseif ($v instanceof FieldMap) {
                self::collectByteSnaps($v, $snaps);
            } elseif (is_array($v)) {
                foreach ($v as $item) {
                    if ($item instanceof FieldMap) {
                        self::collectByteSnaps($item, $snaps);
                    }
                }
            }
        }
    }

    private static function isPrintableUtf8(string $s): bool
    {
        // Heuristic: if the string is valid UTF-8 and mostly printable, it's not binary bytes.
        // The UTF-8 test goes through PCRE's /u flag rather than mb_check_encoding:
        // ext-mbstring is not a declared dependency of this package, and calling it
        // where it is absent takes down every deserialize with a fatal error.
        return preg_match('//u', $s) === 1 && !preg_match('/[^\x20-\x7E\r\n\t]/u', $s);
    }

    /**
     * Compares two arrays and returns the keys whose values differ.
     */
    private static function dictDiffs(array $before, array $after): array
    {
        $diffs = [];
        $keys = array_unique(array_merge(array_keys($before), array_keys($after)));
        sort($keys);
        foreach ($keys as $k) {
            $bv = $before[$k] ?? null;
            $av = $after[$k] ?? null;
            if (json_encode($bv) !== json_encode($av)) {
                $diffs[] = $k;
            }
        }
        return $diffs;
    }

    /**
     * Names, in a finding, a value under test that is not a record: with no
     * fields to name, the finding is about the whole value.
     */
    private const ROOT_FINDING = '(root)';

    /**
     * The encoded value under test as the array the audit diffs: a record's
     * fields, or any other value as a single entry.
     */
    private static function auditView(array $schema, $root): array
    {
        $enc = self::encodeValue($schema, $root);
        return $schema['type'] === 'struct' ? $enc : [self::ROOT_FINDING => $enc];
    }

    /** detectZeroCopy for any value under test. */
    private static function detectRootZeroCopy($root, string &$buf): array
    {
        if ($root instanceof FieldMap) {
            return self::detectZeroCopy($root, $buf);
        }
        $view = new FieldMap();
        $view->setRaw(self::ROOT_FINDING, $root);
        return self::detectZeroCopy($view, $buf);
    }

    /**
     * XOR-flips the input buffer and reports which FieldMap fields changed with it,
     * i.e. which alias it. Restores the original values before returning.
     */
    private static function detectZeroCopy(FieldMap $fm, string &$buf): array
    {
        if (strlen($buf) === 0) {
            return [];
        }

        $snaps = [];
        self::collectByteSnaps($fm, $snaps);

        for ($i = 0; $i < strlen($buf); $i++) {
            $buf[$i] = chr(ord($buf[$i]) ^ 0xFF);
        }

        $aliased = [];
        foreach ($snaps as $snap) {
            $cur = $snap['fm']->raw()[$snap['key']] ?? null;
            if (is_string($cur) && $cur !== $snap['orig']) {
                $aliased[] = $snap['key'];
            }
        }

        foreach ($snaps as $snap) {
            $snap['fm']->setBytes($snap['key'], $snap['orig']);
        }

        return array_values(array_unique($aliased));
    }

    // ── Emit ──────────────────────────────────────────────────────────────

    private const ADDR_ENV = 'SERIFY_ADDR';
    private const TOKEN_ENV = 'SERIFY_TOKEN';

    /**
     * Connects to the runner and sends it the token: the protocol has a stream
     * of its own because anything the worker prints to stdout, PHP's own
     * warnings included, would corrupt it there.
     *
     * @return resource
     */
    private static function connectToRunner()
    {
        $addr = getenv(self::ADDR_ENV);
        $token = getenv(self::TOKEN_ENV);
        if ($addr === false || $addr === '' || $token === false || $token === '') {
            throw new \RuntimeException(self::ADDR_ENV . ' and ' . self::TOKEN_ENV
                . ' are not set: a worker runs under the serify runner, which sets them');
        }
        // One small message per round trip: Nagle's algorithm would hold each
        // behind the ACK of the last.
        $context = stream_context_create(['socket' => ['tcp_nodelay' => true]]);
        $runner = stream_socket_client("tcp://$addr", $errno, $errstr, 30, STREAM_CLIENT_CONNECT, $context);
        if ($runner === false) {
            throw new \RuntimeException("connect to the runner at $addr: $errstr");
        }
        // The runner can be quiet for longer than default_socket_timeout, after
        // which a read would fail as though the runner had gone; -1 waits forever.
        stream_set_timeout($runner, -1);
        self::send($runner, $token . "\n");
        return $runner;
    }

    /** @param resource $runner */
    private static function emit($runner, array $obj): void
    {
        self::send($runner, json_encode($obj) . "\n");
    }

    /** @param resource $runner */
    private static function send($runner, string $text): void
    {
        while ($text !== '') {
            $n = fwrite($runner, $text);
            if ($n === false || $n === 0) {
                throw new \RuntimeException('write to the runner failed');
            }
            $text = substr($text, $n);
        }
    }
}
