<?php

// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

declare(strict_types=1);

namespace Serify;

// resolve() calls SerifyModelHelper whenever a model is registered, and a
// worker loads this library with require_once rather than an autoloader — so
// the model path pulls in what it needs instead of failing at bind time in a
// worker that required one file too few.
require_once __DIR__ . '/SerifyModelHelper.php';

/**
 * One data type: a model, and the formats whose functions speak it.
 *
 * With a model, serify converts FieldMap <-> model on the way in and out, so
 * the worker's functions never see a FieldMap:
 *
 *     'ledger' => new Type(LedgerEntry::class, [
 *         'binary' => [fn(LedgerEntry $e) => $e->marshal(), LedgerEntry::unmarshal(...)],
 *     ])
 *
 * Passing null for $model is the other path, for a type with no natural class
 * (the audit fixtures mutate a FieldMap on purpose): the functions then take
 * and return the FieldMap itself.
 */
class Type
{
    /**
     * @param class-string|null                       $model
     * @param array<string, array{0: ?callable, 1: ?callable}> $formats
     */
    public function __construct(
        private readonly ?string $model,
        private readonly array $formats,
    ) {
    }

    /**
     * The FieldMap-level pair the run loop calls, or null if this type does not
     * implement $format. '*' matches any format name.
     *
     * @return array{0: ?callable, 1: ?callable}|null
     */
    public function resolve(string $format): ?array
    {
        $pair = $this->formats[$format] ?? $this->formats['*'] ?? null;
        if (!is_array($pair)) {
            return null;
        }
        if ($this->model === null) {
            return $pair;
        }

        $model = $this->model;
        $ser = $pair[0] ?? null;
        $deser = $pair[1] ?? null;

        return [
            $ser === null ? null : new ModelSerializer($ser, $model),
            $deser === null
                ? null
                : fn(string $data): FieldMap => SerifyModelHelper::toFieldMap($deser($data)),
        ];
    }
}

/**
 * A model-path serializer that audit can see through: it retains the instance
 * each call used, so Worker's mutation check reads the model live. An invokable
 * object rather than a closure, because a closure cannot carry the state.
 *
 * No deserialize counterpart: PHP strings are copy-on-write values, so a model
 * can never view the input buffer and the zero-copy probe has nothing to find.
 */
final class ModelSerializer
{
    /** @var callable */
    private $ser;
    /** @var class-string */
    private string $model;
    private ?FieldMap $before = null;
    private ?object $live = null;

    /** @param callable $ser @param class-string $model */
    public function __construct(callable $ser, string $model)
    {
        $this->ser = $ser;
        $this->model = $model;
    }

    public function __invoke(mixed $fm): string
    {
        if (!$fm instanceof FieldMap) {
            throw new \InvalidArgumentException(
                "model {$this->model} is a record class, but the type under test is not a record: "
                . 'register it with no model, its functions taking the ' . get_debug_type($fm));
        }
        $m = SerifyModelHelper::fromFieldMap($fm, $this->model);
        $this->before = SerifyModelHelper::toFieldMap($m);
        $out = ($this->ser)($m);
        $this->live = $m;
        return $out;
    }

    /** The model's state on entry — the mutation check's baseline. */
    public function auditBefore(): ?FieldMap
    {
        return $this->before;
    }

    /** The model's current state. */
    public function auditProbe(): ?FieldMap
    {
        return $this->live === null ? null : SerifyModelHelper::toFieldMap($this->live);
    }
}
