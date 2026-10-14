<?php
// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

namespace Serify\Attributes;

/**
 * Marks a class as a Serify model.
 *
 * Usage:
 *   #[SerifyModel]
 *   class User { ... }
 */
#[\Attribute(\Attribute::TARGET_CLASS)]
class SerifyModel
{
}
