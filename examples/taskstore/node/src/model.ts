// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


/**
 * The records the server stores and sends. Each mirrors the case file of the
 * same name and owns its own byte layout.
 *
 * `@Serify.Model()` plus one `@Serify.field()` per property is the entire schema
 * binding. An enum needs nothing from it — it travels as its variant *name*, so
 * `priority` is a plain string and PRIORITIES fixes the ordinal this codec
 * writes.
 */

import { Serify } from '@chengxilo/serify';

import { Reader, putEnum, putOptionalI64, putStr, putTags, putU32, putU64 } from './wire';

/** Declaration order of `Priority` in cases/taskstore.serify. */
export const PRIORITIES = ['low', 'normal', 'high'] as const;

/** Declaration order of `ErrorCode` in cases/taskstore.serify. */
export const ERROR_CODES = ['not_found', 'invalid', 'conflict'] as const;

/** A stored task: `Task` in cases/taskstore.serify. */
@Serify.Model()
export class Task {
  @Serify.field() id = 0n;
  @Serify.field() title = '';
  @Serify.field() done = false;
  @Serify.field() priority = 'normal';
  @Serify.field() tags: string[] = [];
  @Serify.field() due_at: bigint | null = null;

  pack(): Buffer {
    return Buffer.concat([
      putU64(this.id),
      putStr(this.title),
      Buffer.from([this.done ? 1 : 0]),
      putEnum(PRIORITIES, this.priority),
      putTags(this.tags),
      putOptionalI64(this.due_at),
    ]);
  }

  static unpack(r: Reader): Task {
    const t = new Task();
    t.id = r.u64();
    t.title = r.str();
    t.done = r.bool();
    t.priority = r.enumOf(PRIORITIES);
    t.tags = r.tags();
    t.due_at = r.optionalI64();
    return t;
  }
}

/** A task the server has not assigned an id to yet: `Draft` in cases/taskstore.serify. */
@Serify.Model()
export class Draft {
  @Serify.field() title = '';
  @Serify.field() priority = 'normal';
  @Serify.field() tags: string[] = [];
  @Serify.field() due_at: bigint | null = null;

  pack(): Buffer {
    return Buffer.concat([
      putStr(this.title),
      putEnum(PRIORITIES, this.priority),
      putTags(this.tags),
      putOptionalI64(this.due_at),
    ]);
  }

  static unpack(r: Reader): Draft {
    const d = new Draft();
    d.title = r.str();
    d.priority = r.enumOf(PRIORITIES);
    d.tags = r.tags();
    d.due_at = r.optionalI64();
    return d;
  }
}

/** The body of a list response: `TaskPage` in cases/taskstore.serify. */
@Serify.Model()
export class TaskPage {
  @Serify.field({ model: Task }) items: Task[] = [];
  @Serify.field() total = 0;

  pack(): Buffer {
    return Buffer.concat([
      putU32(this.items.length),
      ...this.items.map((t) => t.pack()),
      putU32(this.total),
    ]);
  }

  static unpack(r: Reader): TaskPage {
    const p = new TaskPage();
    const n = r.u32();
    for (let i = 0; i < n; i++) p.items.push(Task.unpack(r));
    p.total = r.u32();
    return p;
  }
}

/** A failed request: `ApiError` in cases/taskstore.serify. */
@Serify.Model()
export class ApiError {
  @Serify.field() code = 'not_found';
  @Serify.field() message = '';

  pack(): Buffer {
    return Buffer.concat([putEnum(ERROR_CODES, this.code), putStr(this.message)]);
  }

  static unpack(r: Reader): ApiError {
    const e = new ApiError();
    e.code = r.enumOf(ERROR_CODES);
    e.message = r.str();
    return e;
  }
}
