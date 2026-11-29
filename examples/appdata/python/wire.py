# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

"""Byte-level reading shared by the models in this worker.

Go is the --ref language and owns the layout; see the comment at the top of
examples/appdata/go/wire.go.
"""


def take(data: bytes, pos: int, n: int) -> bytes:
    """The n bytes at pos. A slice would quietly return fewer at the end of the
    input, so a truncated field would decode instead of failing."""
    if pos + n > len(data):
        raise ValueError('truncated')
    return data[pos:pos + n]
