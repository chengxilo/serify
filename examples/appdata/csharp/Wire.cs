// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Byte-level primitives shared by the models in this worker.
//
// Go is the --ref language and owns the layout these reproduce; see the comment
// at the top of examples/appdata/go/wire.go.

using System;
using System.Buffers.Binary;
using System.IO;
using System.Text;

internal static class Wire
{
    internal static void WriteLenPrefixed(MemoryStream ms, ReadOnlySpan<byte> body)
    {
        Span<byte> len = stackalloc byte[4];
        BinaryPrimitives.WriteUInt32LittleEndian(len, (uint)body.Length);
        ms.Write(len);
        ms.Write(body);
    }

    internal static void WriteLenPrefixed(MemoryStream ms, string s) =>
        WriteLenPrefixed(ms, Encoding.UTF8.GetBytes(s));

    internal static ReadOnlySpan<byte> ReadLenPrefixed(ReadOnlySpan<byte> data, ref int off)
    {
        int n = (int)BinaryPrimitives.ReadUInt32LittleEndian(data[off..]);
        off += 4;
        var body = data.Slice(off, n);
        off += n;
        return body;
    }

    internal static string ReadLenString(ReadOnlySpan<byte> data, ref int off) =>
        Encoding.UTF8.GetString(ReadLenPrefixed(data, ref off));
}
