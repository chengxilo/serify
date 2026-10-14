<?php
// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


/**
 * The conformance worker: serify's entire footprint in the PHP follower.
 *
 * It registers the two types that cross the socket and hands each the very
 * functions client.php calls — Request::marshal is not a test double.
 *
 * Requires ext-gmp (apt install php-gmp).
 */

declare(strict_types=1);

require_once __DIR__ . '/../../../lib/php/src/FieldMap.php';
require_once __DIR__ . '/../../../lib/php/src/Worker.php';
require_once __DIR__ . '/../../../lib/php/src/Attributes/SerifyModel.php';
require_once __DIR__ . '/../../../lib/php/src/Attributes/SerifyField.php';
require_once __DIR__ . '/../../../lib/php/src/SerifyModelHelper.php';

require_once __DIR__ . '/wire.php';
require_once __DIR__ . '/model.php';
require_once __DIR__ . '/message.php';

use Serify\Type;
use Serify\Worker;

Worker::runSuite([
    'request' => new Type(Request::class, ['binary' => [
        fn(Request $r): string => $r->marshal(),
        fn(string $d): Request => Request::unmarshal($d),
    ]]),
    'response' => new Type(Response::class, ['binary' => [
        fn(Response $r): string => $r->marshal(),
        fn(string $d): Response => Response::unmarshal($d),
    ]]),
]);
