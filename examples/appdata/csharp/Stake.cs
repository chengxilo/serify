// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Stake mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped
// container. An int reaches the model as a BigInteger and bits as the bool[] a
// list<bool> is; the layout is at the top of cases/stake.serify.

using System;
using System.Buffers.Binary;
using System.IO;
using System.Linq;
using System.Numerics;
using Serify;

[SerifyModel]
internal sealed class Stake
{
    private const int Uint256Bytes = 32;
    private const int FlagCount = 8;

    [SerifyField] public ulong Validator { get; set; }
    [SerifyField] public BigInteger Balance { get; set; }
    [SerifyField] public BigInteger Delta { get; set; }
    [SerifyField] public bool[] Committee { get; set; } = Array.Empty<bool>();
    [SerifyField] public bool[] Flags { get; set; } = Array.Empty<bool>();

    public byte[] Marshal()
    {
        if (Balance.Sign < 0) throw new InvalidOperationException($"balance {Balance} is not a uint256");
        if (Flags.Length != FlagCount)
            throw new InvalidOperationException($"flags: want {FlagCount} bits, got {Flags.Length}");
        var ms = new MemoryStream();
        Span<byte> u64 = stackalloc byte[8];
        BinaryPrimitives.WriteUInt64LittleEndian(u64, Validator);
        ms.Write(u64);
        ms.Write(Int256LE(Balance, isUnsigned: true));
        ms.Write(Int256LE(Delta, isUnsigned: false));
        var committee = PackBits(Committee, delimited: true);
        Span<byte> u32 = stackalloc byte[4];
        BinaryPrimitives.WriteUInt32LittleEndian(u32, (uint)committee.Length);
        ms.Write(u32);
        ms.Write(committee);
        ms.Write(PackBits(Flags, delimited: false));
        return ms.ToArray();
    }

    public static Stake Unmarshal(byte[] data)
    {
        var committeeLength = (int)BinaryPrimitives.ReadUInt32LittleEndian(Take(data, 72, 4));
        var s = new Stake
        {
            Validator = BinaryPrimitives.ReadUInt64LittleEndian(Take(data, 0, 8)),
            Balance = new BigInteger(Take(data, 8, Uint256Bytes), isUnsigned: true),
            Delta = new BigInteger(Take(data, 40, Uint256Bytes), isUnsigned: false),
            Committee = UnpackBitlist(Take(data, 76, committeeLength)),
            Flags = UnpackBits(Take(data, 76 + committeeLength, 1), FlagCount),
        };
        if (data.Length != 77 + committeeLength)
            throw new InvalidOperationException($"{data.Length - 77 - committeeLength} trailing bytes");
        return s;
    }

    // The n bytes at off: a slice past the end is a truncated input, not a
    // shorter field.
    private static byte[] Take(byte[] data, int off, int n) =>
        off + n <= data.Length ? data[off..(off + n)] : throw new InvalidOperationException("truncated");

    // 32 little-endian bytes; a negative is sign-extended, which is two's complement.
    private static byte[] Int256LE(BigInteger v, bool isUnsigned)
    {
        var minimal = v.ToByteArray(isUnsigned);
        if (minimal.Length > Uint256Bytes) throw new InvalidOperationException($"{v} does not fit in 256 bits");
        var out_ = Enumerable.Repeat(v.Sign < 0 ? (byte)0xff : (byte)0, Uint256Bytes).ToArray();
        minimal.CopyTo(out_, 0);
        return out_;
    }

    // Least-significant first; a Bitlist adds one more 1 bit after the last,
    // which carries its length.
    private static byte[] PackBits(bool[] bits, bool delimited)
    {
        var n = bits.Length;
        var out_ = new byte[delimited ? n / 8 + 1 : (n + 7) / 8];
        for (var i = 0; i < n; i++) if (bits[i]) out_[i / 8] |= (byte)(1 << (i % 8));
        if (delimited) out_[n / 8] |= (byte)(1 << (n % 8));
        return out_;
    }

    private static bool[] UnpackBits(ReadOnlySpan<byte> b, int n)
    {
        var out_ = new bool[n];
        for (var i = 0; i < n; i++) out_[i] = (b[i / 8] & (1 << (i % 8))) != 0;
        return out_;
    }

    // A Bitlist's length is the position of its highest set bit, which must sit
    // in the last byte.
    private static bool[] UnpackBitlist(byte[] b)
    {
        if (b.Length == 0 || b[^1] == 0)
            throw new InvalidOperationException("committee: a Bitlist must end in a byte holding its delimiter bit");
        return UnpackBits(b, 8 * (b.Length - 1) + 31 - BitOperations.LeadingZeroCount((uint)b[^1]));
    }
}
