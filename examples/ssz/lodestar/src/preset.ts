// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Lodestar reads its preset once, when @lodestar/params first loads, so this
// module has to be imported before anything that imports @lodestar/types.
import { PresetName, setActivePreset } from '@lodestar/params/setPreset';

setActivePreset(PresetName.minimal);
