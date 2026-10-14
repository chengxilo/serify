# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

import os, sys
_lib_dir = os.path.join(os.path.dirname(__file__), '../../../../lib/python')
if not os.path.isdir(_lib_dir):
    raise RuntimeError(f"serify library not found at {_lib_dir}; fix the relative path")
sys.path.insert(0, _lib_dir)
from serify import run_suite
def ser(fm): return fm["id"].encode()
def deser(data): return {"id": data.decode()}
if __name__ == '__main__': run_suite({"invalid_schema": {"byte": (ser, deser)}})
