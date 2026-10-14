// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


/**
 * The conformance worker: serify's entire footprint in the Node follower.
 *
 * It registers the two types that cross the socket and hands each the very
 * functions client.ts calls — `Request.marshal` is not a test double.
 */

import { runSuite, type } from '@chengxilo/serify';

import { Request, Response } from './message';

runSuite({
  request: type(Request, {
    binary: {
      serialize: (r: Request) => r.marshal(),
      deserialize: (d: Buffer) => Request.unmarshal(d),
    },
  }),
  response: type(Response, {
    binary: {
      serialize: (r: Response) => r.marshal(),
      deserialize: (d: Buffer) => Response.unmarshal(d),
    },
  }),
});
