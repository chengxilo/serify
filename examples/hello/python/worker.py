# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

import os
import struct
import sys
from dataclasses import dataclass

# In your own project serify would be installed; here it comes from the repo.
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '../../../lib/python'))

from serify import Format, Type, run_suite, serify_model  # noqa: E402


# Each attribute names a field of User in ../cases/user.serify.
@serify_model
@dataclass
class User:
    id: int
    name: str
    active: bool

    # The byte layout is the one ../go/main.go documents.
    def marshal(self) -> bytes:
        name = self.name.encode()
        return struct.pack('<II', self.id, len(name)) + name + struct.pack('<?', self.active)

    @classmethod
    def unmarshal(cls, data: bytes) -> "User":
        id_, n = struct.unpack_from('<II', data, 0)
        name = data[8:8 + n].decode()
        (active,) = struct.unpack_from('<?', data, 8 + n)
        return cls(id_, name, active)


if __name__ == '__main__':
    run_suite({
        "user": Type(User, {"binary": Format(User.marshal, User.unmarshal)}),
    })
