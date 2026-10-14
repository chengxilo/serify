// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;

import io.serify.WorkerLib;

/**
 * Mirrors the reusable examples/appdata/cases/line_item.yaml, imported by order.
 *
 * <p>Its own {@code unit_price} is a money, which makes any type using it the
 * suite's only struct-inside-struct.
 */
@WorkerLib.SerifyModel
public final class LineItem {

    @WorkerLib.SerifyField public String sku = "";
    @WorkerLib.SerifyField("product_name") public String productName = "";
    @WorkerLib.SerifyField public short quantity;
    @WorkerLib.SerifyField("unit_price") public Money unitPrice = new Money();
    @WorkerLib.SerifyField("discount_pct") public byte discountPct;
    @WorkerLib.SerifyField("gift_wrap") public boolean giftWrap;

    public void pack(ByteArrayOutputStream out) {
        Wire.writeLenPrefixed(out, sku);
        Wire.writeLenPrefixed(out, productName);
        out.writeBytes(ByteBuffer.allocate(2).order(ByteOrder.LITTLE_ENDIAN).putShort(quantity).array());
        unitPrice.pack(out);
        out.write(discountPct);
        out.write(giftWrap ? 1 : 0);
    }

    public static LineItem unpack(ByteBuffer buf) {
        var it = new LineItem();
        it.sku = Wire.readLenString(buf);
        it.productName = Wire.readLenString(buf);
        it.quantity = buf.getShort();
        it.unitPrice = Money.unpack(buf);
        it.discountPct = buf.get();
        it.giftWrap = buf.get() != 0;
        return it;
    }
}
