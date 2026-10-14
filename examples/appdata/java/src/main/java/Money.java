// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;

import com.fasterxml.jackson.databind.node.JsonNodeFactory;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.fasterxml.jackson.databind.JsonNode;

import io.serify.WorkerLib;

/** Mirrors the reusable examples/appdata/cases/money.yaml, imported by customer and order. */
@WorkerLib.SerifyModel
public final class Money {

    @WorkerLib.SerifyField public String currency = "";
    @WorkerLib.SerifyField("amount_minor") public long amountMinor;

    public void pack(ByteArrayOutputStream out) {
        Wire.writeLenPrefixed(out, currency);
        out.writeBytes(ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN).putLong(amountMinor).array());
    }

    public static Money unpack(ByteBuffer buf) {
        var m = new Money();
        m.currency = Wire.readLenString(buf);
        m.amountMinor = buf.getLong();
        return m;
    }

    public ObjectNode toJson() {
        var o = JsonNodeFactory.instance.objectNode();
        o.put("currency", currency);
        o.put("amount_minor", amountMinor);
        return o;
    }

    public static Money fromJson(JsonNode n) {
        var m = new Money();
        m.currency = n.get("currency").asText();
        m.amountMinor = n.get("amount_minor").asLong();
        return m;
    }
}
