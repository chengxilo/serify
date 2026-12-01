// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import io.serify.WorkerLib;
import io.serify.WorkerLib.SerifyField;

import java.io.ByteArrayOutputStream;
import java.math.BigInteger;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.ArrayList;
import java.util.List;

/**
 * Mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped container. An
 * {@code int} reaches the model as a BigInteger and {@code bits} as the
 * List&lt;Boolean&gt; a list&lt;bool&gt; is; the layout is at the top of
 * cases/stake.serify.
 */
@WorkerLib.SerifyModel
public final class Stake {

    @SerifyField public Long validator = 0L;
    @SerifyField public BigInteger balance = BigInteger.ZERO;
    @SerifyField public BigInteger delta = BigInteger.ZERO;
    @SerifyField public List<Boolean> committee = List.of();
    @SerifyField public List<Boolean> flags = List.of();

    private static final int UINT256_BYTES = 32;
    private static final int FLAG_COUNT = 8;
    private static final BigInteger TWO_256 = BigInteger.ONE.shiftLeft(8 * UINT256_BYTES);

    public byte[] marshal() {
        if (balance.signum() < 0 || balance.bitLength() > 8 * UINT256_BYTES)
            throw new IllegalArgumentException("balance " + balance + " is not a uint256");
        if (delta.bitLength() > 8 * UINT256_BYTES - 1)
            throw new IllegalArgumentException("delta " + delta + " is not a 256-bit signed integer");
        if (flags.size() != FLAG_COUNT)
            throw new IllegalArgumentException("flags: want " + FLAG_COUNT + " bits, got " + flags.size());
        var out = new ByteArrayOutputStream();
        out.writeBytes(ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN).putLong(validator).array());
        out.writeBytes(int256LE(balance));
        out.writeBytes(int256LE(delta));
        byte[] packed = packBits(committee, true);
        out.writeBytes(ByteBuffer.allocate(4).order(ByteOrder.LITTLE_ENDIAN).putInt(packed.length).array());
        out.writeBytes(packed);
        out.writeBytes(packBits(flags, false));
        return out.toByteArray();
    }

    public static Stake unmarshal(byte[] data) {
        var buf = ByteBuffer.wrap(data).order(ByteOrder.LITTLE_ENDIAN);
        var s = new Stake();
        s.validator = buf.getLong();
        s.balance = readInt256LE(buf, false);
        s.delta = readInt256LE(buf, true);
        var committee = new byte[buf.getInt()];
        buf.get(committee);
        s.committee = unpackBitlist(committee);
        var flags = new byte[1];
        buf.get(flags);
        s.flags = unpackBits(flags, FLAG_COUNT);
        if (buf.hasRemaining()) throw new IllegalArgumentException(buf.remaining() + " trailing bytes");
        return s;
    }

    /** 32 little-endian bytes; a negative maps onto its residue mod 2^256, which is two's complement. */
    private static byte[] int256LE(BigInteger v) {
        byte[] be = v.mod(TWO_256).toByteArray();
        byte[] le = new byte[UINT256_BYTES];
        for (int i = 0; i < UINT256_BYTES && i < be.length; i++) le[i] = be[be.length - 1 - i];
        return le;
    }

    private static BigInteger readInt256LE(ByteBuffer buf, boolean signed) {
        byte[] be = new byte[UINT256_BYTES];
        for (int i = UINT256_BYTES - 1; i >= 0; i--) be[i] = buf.get();
        return signed ? new BigInteger(be) : new BigInteger(1, be);
    }

    /** Least-significant first; a Bitlist adds one more 1 bit after the last, which carries its length. */
    private static byte[] packBits(List<Boolean> bits, boolean delimited) {
        int n = bits.size();
        byte[] out = new byte[delimited ? n / 8 + 1 : (n + 7) / 8];
        for (int i = 0; i < n; i++) if (bits.get(i)) out[i / 8] |= (byte) (1 << (i % 8));
        if (delimited) out[n / 8] |= (byte) (1 << (n % 8));
        return out;
    }

    private static List<Boolean> unpackBits(byte[] b, int n) {
        var out = new ArrayList<Boolean>(n);
        for (int i = 0; i < n; i++) out.add((b[i / 8] & (1 << (i % 8))) != 0);
        return out;
    }

    /** A Bitlist's length is the position of its highest set bit, which must sit in the last byte. */
    private static List<Boolean> unpackBitlist(byte[] b) {
        if (b.length == 0 || b[b.length - 1] == 0)
            throw new IllegalArgumentException("committee: a Bitlist must end in a byte holding its delimiter bit");
        int high = 31 - Integer.numberOfLeadingZeros(b[b.length - 1] & 0xff);
        return unpackBits(b, 8 * (b.length - 1) + high);
    }
}
