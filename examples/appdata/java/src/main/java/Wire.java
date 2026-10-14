// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.charset.StandardCharsets;

/**
 * Byte-level primitives shared by the models in this worker.
 *
 * <p>Go is the --ref language and owns the layout these reproduce; see the
 * comment at the top of examples/appdata/go/wire.go.
 */
final class Wire {

    static void writeLenPrefixed(ByteArrayOutputStream out, byte[] body) {
        out.writeBytes(ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(body.length).array());
        out.writeBytes(body);
    }

    static void writeLenPrefixed(ByteArrayOutputStream out, String s) {
        writeLenPrefixed(out, s.getBytes(StandardCharsets.UTF_8));
    }

    static byte[] readLenPrefixed(ByteBuffer buf) {
        byte[] body = new byte[buf.getInt()];
        buf.get(body); // copies out of the input buffer
        return body;
    }

    static String readLenString(ByteBuffer buf) {
        return new String(readLenPrefixed(buf), StandardCharsets.UTF_8);
    }

    private Wire() {}
}
