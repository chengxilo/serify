<?php declare(strict_types=1);
// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

require_once __DIR__.'/../../../../lib/php/src/FieldMap.php';
require_once __DIR__.'/../../../../lib/php/src/Worker.php';
use Serify\Worker;
function ser($fm){return $fm->getString('id');}
function deser($d){$fm=new Serify\FieldMap();$fm->setString('id',$d);return $fm;}
Worker::runSuite(['invalid_schema'=>['byte'=>['ser','deser']]]);
