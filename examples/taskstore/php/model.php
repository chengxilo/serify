<?php
// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


/**
 * The records the server stores and sends. Each mirrors the case file of the
 * same name and owns its own byte layout.
 *
 * `#[SerifyModel]` plus one `#[SerifyField]` per property is the entire schema
 * binding. An enum needs nothing from it — it travels as its variant *name*, so
 * `$priority` is a plain string and PRIORITIES fixes the ordinal this codec
 * writes. The 64-bit values are strings for the reason wire.php explains.
 */

declare(strict_types=1);

use Serify\Attributes\SerifyField;
use Serify\Attributes\SerifyModel;

/** A stored task: `Task` in cases/taskstore.serify. */
#[SerifyModel]
class Task
{
    #[SerifyField] public string $id = '0';
    #[SerifyField] public string $title = '';
    #[SerifyField] public bool $done = false;
    #[SerifyField] public string $priority = 'normal';
    /** @var list<string> */
    #[SerifyField] public array $tags = [];
    #[SerifyField] public ?string $dueAt = null;

    public function pack(): string
    {
        return encodeInt($this->id, 8)
            . putStr($this->title)
            . pack('C', $this->done ? 1 : 0)
            . putEnum(PRIORITIES, $this->priority)
            . putTags($this->tags)
            . putOptionalI64($this->dueAt);
    }

    public static function take(Reader $r): self
    {
        $t           = new self();
        $t->id       = $r->u64();
        $t->title    = $r->str();
        $t->done     = $r->bool();
        $t->priority = $r->enumOf(PRIORITIES);
        $t->tags     = $r->tags();
        $t->dueAt    = $r->optionalI64();
        return $t;
    }
}

/** A task the server has not assigned an id to yet: `Draft` in cases/taskstore.serify. */
#[SerifyModel]
class Draft
{
    #[SerifyField] public string $title = '';
    #[SerifyField] public string $priority = 'normal';
    /** @var list<string> */
    #[SerifyField] public array $tags = [];
    #[SerifyField] public ?string $dueAt = null;

    public function pack(): string
    {
        return putStr($this->title)
            . putEnum(PRIORITIES, $this->priority)
            . putTags($this->tags)
            . putOptionalI64($this->dueAt);
    }

    public static function take(Reader $r): self
    {
        $d           = new self();
        $d->title    = $r->str();
        $d->priority = $r->enumOf(PRIORITIES);
        $d->tags     = $r->tags();
        $d->dueAt    = $r->optionalI64();
        return $d;
    }
}

/** The body of a list response: `TaskPage` in cases/taskstore.serify. */
#[SerifyModel]
class TaskPage
{
    /** @var list<Task> */
    #[SerifyField(elem: Task::class)] public array $items = [];
    #[SerifyField] public int $total = 0;

    public function pack(): string
    {
        $out = pack('V', count($this->items));
        foreach ($this->items as $t) {
            $out .= $t->pack();
        }
        return $out . pack('V', $this->total);
    }

    public static function take(Reader $r): self
    {
        $p = new self();
        $n = $r->u32();
        for ($i = 0; $i < $n; $i++) {
            $p->items[] = Task::take($r);
        }
        $p->total = $r->u32();
        return $p;
    }
}

/** A failed request: `ApiError` in cases/taskstore.serify. */
#[SerifyModel]
class ApiError
{
    #[SerifyField] public string $code = 'not_found';
    #[SerifyField] public string $message = '';

    public function pack(): string
    {
        return putEnum(ERROR_CODES, $this->code) . putStr($this->message);
    }

    public static function take(Reader $r): self
    {
        $e          = new self();
        $e->code    = $r->enumOf(ERROR_CODES);
        $e->message = $r->str();
        return $e;
    }
}
