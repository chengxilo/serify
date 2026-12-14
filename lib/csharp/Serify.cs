// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

using System;
using System.Buffers.Binary;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Net.Sockets;
using System.Numerics;
using System.Text;
using System.Text.Json;

namespace Serify;

public sealed class FieldMap
{
    private readonly Dictionary<string, object?> _fields = new();

    private object? Field(string key) =>
        _fields.TryGetValue(key, out var v) ? v : throw new KeyNotFoundException($"field \"{key}\" not found");

    public byte     GetU8(string key)   => (byte)Field(key)!;
    public ushort   GetU16(string key)  => (ushort)Field(key)!;
    public uint     GetU32(string key)  => (uint)Field(key)!;
    public ulong    GetU64(string key)  => (ulong)Field(key)!;
    public UInt128  GetU128(string key) => (UInt128)Field(key)!;
    public sbyte    GetI8(string key)   => (sbyte)Field(key)!;
    public short    GetI16(string key)  => (short)Field(key)!;
    public int      GetI32(string key)  => (int)Field(key)!;
    public long     GetI64(string key)  => (long)Field(key)!;
    public Int128   GetI128(string key) => (Int128)Field(key)!;
    public float    GetF32(string key)  => (float)Field(key)!;
    public double   GetF64(string key)  => (double)Field(key)!;
    public bool     GetBool(string key) => (bool)Field(key)!;
    public string   GetString(string key) => (string)Field(key)!;
    public byte[]   GetBytes(string key)  => (byte[])Field(key)!;
    public string[] GetListString(string key) => (string[])Field(key)!;
    public byte[]   GetListU8(string key) => (byte[])Field(key)!;
    public int[]    GetListI32(string key) => (int[])Field(key)!;
    public long[]   GetListI64(string key) => (long[])Field(key)!;
    public UInt128[] GetListU128(string key) => (UInt128[])Field(key)!;
    public Int128[]  GetListI128(string key) => (Int128[])Field(key)!;
    public bool[]   GetListBool(string key) => (bool[])Field(key)!;
    public string?  GetOptionalString(string key) => (string?)Field(key);
    public FieldMap GetStruct(string key) => (FieldMap)Field(key)!;
    public FieldMap? GetOptionalStruct(string key) => (FieldMap?)Field(key);
    public FieldMap[] GetListStruct(string key) => (FieldMap[])Field(key)!;
    public uint[]   GetListU32(string key) => (uint[])Field(key)!;
    public ulong[]  GetListU64(string key) => (ulong[])Field(key)!;
    public float[]  GetListF32(string key) => (float[])Field(key)!;
    public double[] GetListF64(string key) => (double[])Field(key)!;
    public ushort[] GetListU16(string key) => (ushort[])Field(key)!;
    public sbyte[]  GetListI8(string key) => (sbyte[])Field(key)!;
    public short[]  GetListI16(string key) => (short[])Field(key)!;
    public byte[][] GetListBytes(string key) => (byte[][])Field(key)!;
    public Dictionary<string, object?> GetMap(string key) =>
        (Dictionary<string, object?>)Field(key)!;

    public void SetU8(string key, byte v)     => _fields[key] = v;
    public void SetU16(string key, ushort v)  => _fields[key] = v;
    public void SetU32(string key, uint v)    => _fields[key] = v;
    public void SetU64(string key, ulong v)   => _fields[key] = v;
    // 128-bit values use .NET's native UInt128/Int128: ulong/long truncates
    // everything above 2^64.
    public void SetU128(string key, UInt128 v) => _fields[key] = v;
    public void SetI8(string key, sbyte v)    => _fields[key] = v;
    public void SetI16(string key, short v)   => _fields[key] = v;
    public void SetI32(string key, int v)     => _fields[key] = v;
    public void SetI64(string key, long v)    => _fields[key] = v;
    public void SetI128(string key, Int128 v) => _fields[key] = v;
    public void SetF32(string key, float v)   => _fields[key] = v;
    public void SetF64(string key, double v)  => _fields[key] = v;
    public void SetBool(string key, bool v)   => _fields[key] = v;
    public void SetString(string key, string v) => _fields[key] = v;
    public void SetBytes(string key, byte[] v)  => _fields[key] = v;
    public void SetListString(string key, string[] v) => _fields[key] = v;
    public void SetOptionalString(string key, string? v) => _fields[key] = v;
    public void SetStruct(string key, FieldMap v) => _fields[key] = v;
    public void SetOptionalStruct(string key, FieldMap? v) => _fields[key] = v;
    public void SetListStruct(string key, FieldMap[] v) => _fields[key] = v;
    public void SetListU32(string key, uint[] v)   => _fields[key] = v;
    public void SetListU64(string key, ulong[] v)  => _fields[key] = v;
    public void SetListU8(string key, byte[] v)    => _fields[key] = v;
    public void SetListI32(string key, int[] v)    => _fields[key] = v;
    public void SetListI64(string key, long[] v)   => _fields[key] = v;
    public void SetListU128(string key, UInt128[] v) => _fields[key] = v;
    public void SetListI128(string key, Int128[] v)  => _fields[key] = v;
    public void SetListF32(string key, float[] v)  => _fields[key] = v;
    public void SetListF64(string key, double[] v) => _fields[key] = v;
    public void SetListBool(string key, bool[] v)  => _fields[key] = v;
    public void SetListU16(string key, ushort[] v) => _fields[key] = v;
    public void SetListI8(string key, sbyte[] v)   => _fields[key] = v;
    public void SetListI16(string key, short[] v)  => _fields[key] = v;
    public void SetListBytes(string key, byte[][] v) => _fields[key] = v;
    public void SetMap(string key, Dictionary<string, object?> v) => _fields[key] = v;

    /// <summary>
    /// Stores a sum value: the active variant's tag and payload (null for a unit variant).
    /// </summary>
    public void SetVariant(string key, string tag, object? value = null) => _fields[key] = new Variant(tag, value);

    /// <summary>
    /// Returns the sum value stored at key.
    /// </summary>
    public Variant GetVariant(string key)
    {
        if (Field(key) is Variant variant) return variant;
        throw new InvalidOperationException($"field \"{key}\" is not a variant");
    }

    internal Dictionary<string, object?> Fields => _fields;
}

/// <summary>
/// One arm of a sum: a tag and its decoded payload (null for a unit variant).
/// A sum field stores a Variant.
/// </summary>
public sealed record Variant(string Tag, object? Value = null);

/// <summary>
/// The present value of an option whose element is itself an option, so that
/// some(none) stays apart from none: an option&lt;option&lt;T&gt;&gt; holds null,
/// <c>new Some(null)</c> or <c>new Some(x)</c>. Every other option holds its
/// value bare.
/// </summary>
public sealed record Some(object? Value);

public sealed class SchemaField
{
    public string Name   { get; }
    public string Type   { get; }
    public IReadOnlyList<SchemaField> Fields { get; }
    public IReadOnlyList<SchemaVariant> Variants { get; }
    public IReadOnlyDictionary<string, string> Tags { get; }
    /// <summary>
    /// The key's own schema, for a map or an omap that travels as [key, value]
    /// entries; null otherwise.
    /// </summary>
    public SchemaField? Key { get; }

    public SchemaField(string name, string type,
        IReadOnlyList<SchemaField>? fields = null,
        IReadOnlyDictionary<string, string>? tags = null,
        IReadOnlyList<SchemaVariant>? variants = null,
        SchemaField? key = null)
    {
        Name     = name;
        Type     = type;
        Fields   = fields   ?? Array.Empty<SchemaField>();
        Variants = variants ?? Array.Empty<SchemaVariant>();
        Tags     = tags     ?? new Dictionary<string, string>();
        Key      = key;
    }

    /// <summary>
    /// Returns the sum arm named <paramref name="tag"/>.
    /// </summary>
    public SchemaVariant FindVariant(string tag)
    {
        foreach (var sv in Variants)
            if (sv.Name == tag) return sv;
        throw new InvalidOperationException($"unknown variant \"{tag}\"");
    }

    public static IReadOnlyList<SchemaField> ParseArray(JsonElement arr)
    {
        var result = new List<SchemaField>();
        foreach (var el in arr.EnumerateArray())
            result.Add(ParseNode(el, el.GetProperty("name").GetString()!));
        return result;
    }

    /// <summary>Parses one schema node: a named field, or, named "", the type under test.</summary>
    public static SchemaField ParseNode(JsonElement el, string name = "")
    {
        var type   = el.GetProperty("type").GetString()!;
        var fields = el.TryGetProperty("fields", out var fe) && fe.ValueKind == JsonValueKind.Array
            ? ParseArray(fe)
            : (IReadOnlyList<SchemaField>)Array.Empty<SchemaField>();
        var tags = new Dictionary<string, string>();
        if (el.TryGetProperty("tags", out var te) && te.ValueKind == JsonValueKind.Object)
            foreach (var kv in te.EnumerateObject())
                tags[kv.Name] = kv.Value.GetString() ?? "";
        var variants = el.TryGetProperty("variants", out var ve) && ve.ValueKind == JsonValueKind.Array
            ? ParseVariants(ve)
            : (IReadOnlyList<SchemaVariant>)Array.Empty<SchemaVariant>();
        var key = el.TryGetProperty("key", out var ke) && ke.ValueKind == JsonValueKind.Object
            ? ParseNode(ke)
            : null;
        return new SchemaField(name, type, fields, tags, variants, key);
    }

    private static IReadOnlyList<SchemaVariant> ParseVariants(JsonElement arr)
    {
        var result = new List<SchemaVariant>();
        foreach (var el in arr.EnumerateArray())
        {
            var name = el.GetProperty("name").GetString()!;
            SchemaField? payload = null;
            if (el.TryGetProperty("payload", out var pe) && pe.ValueKind == JsonValueKind.Object)
                payload = ParseNode(pe, pe.GetProperty("name").GetString()!);
            result.Add(new SchemaVariant(name, payload));
        }
        return result;
    }
}

/// <summary>
/// One arm of a sum: a tag and its payload schema (null for a unit variant).
/// </summary>
public sealed record SchemaVariant(string Name, SchemaField? Payload);

// TypeEntry - how a worker registers one data type

/// <summary>
/// The pair the run loop calls, taking and returning the value under test: a
/// FieldMap for a record, a Variant for a sum, the arm's name for an enum.
/// Either half may be null, which says that direction is not supported.
/// </summary>
public readonly record struct FormatPair(
    Func<object, byte[]>? Serialize,
    Func<byte[], object>? Deserialize,
    ModelAuditHook? ModelAudit = null)
{
    /// <summary>A pair whose functions take and return a <typeparamref name="V"/>.</summary>
    public static FormatPair Of<V>(Func<V, byte[]>? serialize, Func<byte[], V>? deserialize) where V : class
        => new(serialize is null ? null : value => value is V v
                   ? serialize(v)
                   : throw new InvalidOperationException(
                       $"the serializer takes a {typeof(V).Name}, but the value under test is a {value.GetType().Name}"),
               deserialize is null ? null : data => deserialize(data));
}

/// <summary>
/// Lets <c>--audit</c> read the model a call actually used, rather than the
/// caller's FieldMap the worker never touched.
///
/// No deserialize counterpart: a C# string or array cannot view part of another
/// buffer, so a model can never alias the input.
/// </summary>
public sealed class ModelAuditHook
{
    /// <summary>The model's state on entry — the mutation check's baseline.</summary>
    public object? Before { get; internal set; }

    /// <summary>The model's current state, or null before the first call.</summary>
    public Func<object?> Probe { get; internal set; } = () => null;
}

/// <summary>
/// One registered type, in one of two spellings.
///
/// <see cref="Model{M}"/> carries a model class, and the format functions then
/// take and return that class — the FieldMap never reaches the worker:
///
/// <code>
/// ["ledger"] = TypeEntry.Model&lt;LedgerEntry&gt;(new()
/// {
///     ["binary"] = (e => e.Marshal(), LedgerEntry.Unmarshal),
/// })
/// </code>
///
/// A sum under test has a closed record hierarchy for its model.
///
/// <see cref="Formats"/> is the other path, for a type with no natural class
/// (the audit fixtures mutate a FieldMap on purpose): the functions take and
/// return the value under test itself.
///
/// Telling the two apart is the compiler's job: they are separate factories
/// returning separate subclasses, so a registration serify cannot resolve does
/// not compile. An unresolved (type, format) would otherwise be reported
/// SKIPPED, yielding a green run made entirely of SKIPs.
/// </summary>
public abstract class TypeEntry
{
    private protected TypeEntry() { }

    /// <summary>Look one format up; null means this type does not implement it.</summary>
    internal abstract FormatPair? Resolve(string format);

    /// <summary>
    /// A model, and the formats whose functions speak it. serify converts
    /// FieldMap &lt;-&gt; model on the way in and out, using the
    /// <c>[SerifyModel]</c>/<c>[SerifyField]</c> binding on <typeparamref name="M"/>.
    /// </summary>
    public static TypeEntry Model<M>(Dictionary<string, (Func<M, byte[]>? Serialize, Func<byte[], M>? Deserialize)> formats)
        where M : class
        => new ModelTypeEntry<M>(formats);

    /// <summary>
    /// The model-less path for a record: the functions take and return the
    /// FieldMap itself.
    /// </summary>
    public static TypeEntry Formats(Dictionary<string, (Func<FieldMap, byte[]>? Serialize, Func<byte[], FieldMap>? Deserialize)> formats)
        => new ValueTypeEntry<FieldMap>(formats);

    /// <summary>
    /// The model-less path for any type under test: the functions take and
    /// return a <typeparamref name="V"/>, a Variant for a sum or a string for an
    /// enum.
    /// </summary>
    public static TypeEntry Formats<V>(Dictionary<string, (Func<V, byte[]>? Serialize, Func<byte[], V>? Deserialize)> formats)
        where V : class
        => new ValueTypeEntry<V>(formats);
}

internal sealed class ValueTypeEntry<V> : TypeEntry where V : class
{
    private readonly Dictionary<string, (Func<V, byte[]>?, Func<byte[], V>?)> _formats;

    internal ValueTypeEntry(Dictionary<string, (Func<V, byte[]>?, Func<byte[], V>?)> formats)
        => _formats = formats;

    internal override FormatPair? Resolve(string format)
        => _formats.TryGetValue(format, out var pair) ? FormatPair.Of(pair.Item1, pair.Item2) : null;
}

internal sealed class ModelTypeEntry<M> : TypeEntry where M : class
{
    private readonly Dictionary<string, (Func<M, byte[]>?, Func<byte[], M>?)> _formats;

    internal ModelTypeEntry(Dictionary<string, (Func<M, byte[]>?, Func<byte[], M>?)> formats)
        => _formats = formats;

    internal override FormatPair? Resolve(string format)
    {
        if (!_formats.TryGetValue(format, out var pair)) return null;
        var (ser, deser) = pair;

        var hook = new ModelAuditHook();
        M? live = null;
        hook.Probe = () => live is null ? null : SerifyModel.ToValue<M>(live);

        return new FormatPair(
            ser is null ? null : value =>
            {
                var m = SerifyModel.FromValue<M>(value);
                hook.Before = Worker.SnapshotValue(SerifyModel.ToValue(m));
                var outBytes = ser(m);
                live = m;
                return outBytes;
            },
            deser is null ? null : data => SerifyModel.ToValue(deser(data)),
            hook);
    }
}

public static class Worker
{
    /// <summary>
    /// The protocol revision this library speaks. The runner requires an exact
    /// match and refuses to start a worker reporting anything else.
    /// </summary>
    private const int ProtocolVersion = 3;

    /// <summary>
    /// Every kind this library implements: the names a schema type string starts with.
    /// </summary>
    private static readonly HashSet<string> Kinds = new()
    {
        "uint8", "uint16", "uint32", "uint64", "uint128", "int8", "int16", "int32", "int64", "int128",
        "float32", "float64", "bool", "string", "bytes", "struct", "optional", "list", "array", "map",
        "enum", "sum", "int", "bits", "float16", "bfloat16", "set", "bag", "omap", "ref",
    };

    /// <summary>
    /// Every kind in the schema this library does not implement, sorted. An
    /// unknown kind's parameters are not looked into, since nothing here knows
    /// their shape.
    /// </summary>
    public static IReadOnlyList<string> UnsupportedKinds(SchemaField schema)
    {
        var missing = new SortedSet<string>(StringComparer.Ordinal);
        void Typ(string t)
        {
            var open = t.IndexOf('<');
            var kind = open < 0 ? t : t[..open];
            if (!Kinds.Contains(kind)) { missing.Add(kind); return; }
            if (open < 0 || kind is "enum" or "sum" or "ref") return;
            var parts = SplitTopLevel(t[(open + 1)..(t.EndsWith('>') ? t.Length - 1 : t.Length)]);
            foreach (var p in kind == "array" ? parts.Take(1) : parts) Typ(p.Trim());
        }
        void Field(SchemaField sf)
        {
            Typ(sf.Type);
            foreach (var f in sf.Fields) Field(f);
            foreach (var v in sf.Variants) if (v.Payload is not null) Field(v.Payload);
            if (sf.Key is not null) Field(sf.Key);
        }
        Field(schema);
        return missing.ToList();
    }

    /// <summary>Splits on every comma not nested inside &lt;&gt; or [].</summary>
    private static List<string> SplitTopLevel(string s)
    {
        var parts = new List<string>();
        int depth = 0, start = 0;
        for (var i = 0; i < s.Length; i++)
        {
            switch (s[i])
            {
                case '<' or '[': depth++; break;
                case '>' or ']': depth--; break;
                case ',' when depth == 0: parts.Add(s[start..i]); start = i + 1; break;
            }
        }
        parts.Add(s[start..]);
        return parts;
    }

    // Audit helpers. They stay private: DetectZeroCopy mutates its buffer
    // argument in place with no synchronization, which is safe only because the
    // NDJSON loop that calls it is strictly sequential.

    /// <summary>
    /// Recursively walks a FieldMap and collects snapshots of every byte[] value.
    /// </summary>
    private static void CollectByteSnaps(FieldMap fm, List<(FieldMap fm, string key, object orig)> snaps)
    {
        foreach (var key in fm.Fields.Keys.OrderBy(k => k))
        {
            var v = fm.Fields[key];
            // The CLR lets an sbyte[] pass `is byte[]`; snapshotting a list<int8>
            // as bytes would restore it as a byte[] and re-encode it unsigned.
            if (v is byte[] bytes && IsBytes(v))
            {
                snaps.Add((fm, key, CloneBytes(bytes)));
            }
            else if (v is FieldMap nested)
            {
                CollectByteSnaps(nested, snaps);
            }
            else if (v is FieldMap[] arr)
            {
                foreach (var item in arr) CollectByteSnaps(item, snaps);
            }
            else if (v is Dictionary<string, object?> dict)
            {
                foreach (var item in dict.Values)
                    if (item is FieldMap nestedFm) CollectByteSnaps(nestedFm, snaps);
            }
            else if (v is Variant variant)
            {
                // The variant itself cannot alias, but its payload can: snapshot
                // the whole field so a zero-copy payload shows up as a change.
                if (variant.Value is byte[] payload && IsBytes(payload))
                    snaps.Add((fm, key, new Variant(variant.Tag, CloneBytes(payload))));
                else if (variant.Value is FieldMap payloadFm)
                    CollectByteSnaps(payloadFm, snaps);
            }
        }
    }

    private static bool IsBytes(object v) => v.GetType() == typeof(byte[]);

    private static byte[] CloneBytes(byte[] src)
    {
        var clone = new byte[src.Length];
        Array.Copy(src, clone, src.Length);
        return clone;
    }

    /// <summary>
    /// Compares two dictionaries and returns the keys whose values differ.
    /// </summary>
    private static string[] DictDiffs(Dictionary<string, object?> before, Dictionary<string, object?> after)
    {
        var diffs = new List<string>();
        var allKeys = new SortedSet<string>(before.Keys);
        foreach (var k in after.Keys) allKeys.Add(k);
        foreach (var k in allKeys)
        {
            var bv = before.TryGetValue(k, out var b) ? b : null;
            var av = after.TryGetValue(k, out var a) ? a : null;
            if (!ValuesEqual(bv, av)) diffs.Add(k);
        }
        return diffs.ToArray();
    }

    /// <summary>
    /// Structural equality for encoded FieldMap values.
    /// </summary>
    /// <remarks>
    /// object.Equals is value equality for the boxed scalars but reference
    /// equality for arrays, lists and dictionaries, and encoding the same
    /// FieldMap twice yields fresh collection instances — so a clean worker
    /// would be reported as mutating, unstable and output-aliasing at once.
    /// </remarks>
    private static bool ValuesEqual(object? a, object? b)
    {
        if (ReferenceEquals(a, b)) return true;
        if (a is null || b is null) return false;

        if (a is byte[] ab && b is byte[] bb) return ab.AsSpan().SequenceEqual(bb);

        if (a is System.Collections.IDictionary ad && b is System.Collections.IDictionary bd)
        {
            if (ad.Count != bd.Count) return false;
            foreach (System.Collections.DictionaryEntry e in ad)
            {
                if (!bd.Contains(e.Key)) return false;
                if (!ValuesEqual(e.Value, bd[e.Key])) return false;
            }
            return true;
        }

        // Strings are IEnumerable; let them fall through to Equals below.
        if (a is System.Collections.IEnumerable ae && b is System.Collections.IEnumerable be
            && a is not string && b is not string)
        {
            var ai = ae.GetEnumerator();
            var bi = be.GetEnumerator();
            while (true)
            {
                bool an = ai.MoveNext(), bn = bi.MoveNext();
                if (an != bn) return false;
                if (!an) return true;
                if (!ValuesEqual(ai.Current, bi.Current)) return false;
            }
        }

        return Equals(a, b);
    }

    /// <summary>
    /// Detects whether any byte[] fields in the FieldMap alias the input buffer by XOR-flipping the buffer and checking for changes, then restoring the original values.
    /// </summary>
    // A deep copy of a FieldMap, arrays included. A model hands its byte[] fields
    // to its FieldMap as the same arrays, so a baseline that kept them would
    // change with the model and hide an in-place edit.
    internal static FieldMap Snapshot(FieldMap fm)
    {
        var copy = new FieldMap();
        foreach (var (k, v) in fm.Fields) copy.Fields[k] = SnapshotValue(v);
        return copy;
    }

    internal static object? SnapshotValue(object? v) => v switch
    {
        FieldMap f => Snapshot(f),
        Variant var => var with { Value = SnapshotValue(var.Value) },
        Some some => some with { Value = SnapshotValue(some.Value) },
        Dictionary<string, object?> d => d.ToDictionary(e => e.Key, e => SnapshotValue(e.Value)),
        Array a => CloneArray(a),
        _ => v,
    };

    private static Array CloneArray(Array a)
    {
        var copy = (Array)a.Clone();
        for (int i = 0; i < copy.Length; i++) copy.SetValue(SnapshotValue(copy.GetValue(i)), i);
        return copy;
    }

    /// <summary>
    /// Names, in a finding, a value under test that is not a record: with no
    /// fields to name, the finding is about the whole value.
    /// </summary>
    private const string RootFinding = "(root)";

    /// <summary>
    /// The encoded value under test as the dictionary the audit diffs: a
    /// record's fields, or any other value as a single entry.
    /// </summary>
    private static Dictionary<string, object?> AuditView(SchemaField schema, object root)
    {
        var enc = EncodeValue(schema, root);
        return schema.Type == "struct"
            ? (Dictionary<string, object?>)enc!
            : new Dictionary<string, object?> { [RootFinding] = enc };
    }

    /// <summary>DetectZeroCopy for any value under test.</summary>
    private static string[] DetectRootZeroCopy(object root, byte[] buf)
    {
        if (root is FieldMap fm) return DetectZeroCopy(fm, buf);
        var view = new FieldMap();
        view.Fields[RootFinding] = root;
        return DetectZeroCopy(view, buf);
    }

    private static string[] DetectZeroCopy(FieldMap fm, byte[] buf)
    {
        if (buf.Length == 0) return Array.Empty<string>();

        var snaps = new List<(FieldMap fm, string key, object orig)>();
        CollectByteSnaps(fm, snaps);

        for (int i = 0; i < buf.Length; i++) buf[i] ^= 0xFF;

        var aliased = new List<string>();
        foreach (var (targetFm, key, orig) in snaps)
        {
            switch (orig)
            {
                case byte[] origBytes
                    when targetFm.Fields[key] is byte[] cur && !origBytes.AsSpan().SequenceEqual(cur):
                    aliased.Add(key);
                    break;
                case Variant origVariant
                    when targetFm.Fields[key] is Variant curVariant
                         && origVariant.Value is byte[] origPayload
                         && curVariant.Value is byte[] curPayload
                         && !origPayload.AsSpan().SequenceEqual(curPayload):
                    aliased.Add(key);
                    break;
            }
        }

        foreach (var (targetFm, key, orig) in snaps)
            targetFm.Fields[key] = orig;

        return aliased.ToArray();
    }

    /// <summary>Single-type worker: handles whatever type/format the runner asks for.</summary>
    public static void Run(Func<FieldMap, byte[]> serialize, Func<byte[], FieldMap>? deserialize = null)
        => RunSuite(new Dictionary<string, TypeEntry>(),
                    (_, _) => FormatPair.Of(serialize, deserialize));

    /// <summary>
    /// Look one (type, format) up. Null means the worker does not implement it,
    /// which the run loop reports to the runner as SKIPPED.
    /// </summary>
    public static FormatPair? ResolveRegistered(
        Dictionary<string, TypeEntry> suite, string typeName, string formatName)
        => suite.TryGetValue(typeName, out var entry) ? entry.Resolve(formatName) : null;

    /// <summary>
    /// Multi-type worker. <paramref name="suite"/> maps a type name to a
    /// <see cref="TypeEntry"/> — either <c>TypeEntry.Model&lt;M&gt;</c> or
    /// <c>TypeEntry.Formats</c>. A (type, format) that is not registered is
    /// reported to the runner as SKIPPED rather than failing the run.
    /// </summary>
    public static void RunSuite(
        Dictionary<string, TypeEntry> suite,
        Func<string, string, FormatPair?>? resolve = null)
    {
        resolve ??= (t, f) => ResolveRegistered(suite, t, f);
        Func<object, byte[]>? serialize = null;
        Func<byte[], object>? deserialize = null;
        ModelAuditHook? modelAudit = null;
        using var runner = ConnectToRunner();
        using var requests = new StreamReader(runner, new UTF8Encoding(false));
        using var responses = new StreamWriter(runner, new UTF8Encoding(false)) { NewLine = "\n", AutoFlush = true };
        void Emit(object obj) => responses.WriteLine(JsonSerializer.Serialize(obj));

        var schema = new SchemaField("", "");
        bool auditEnabled = false;
        string? line;

        while ((line = requests.ReadLine()) != null)
        {
            line = line.Trim();
            if (line.Length == 0) continue;

            using var doc = JsonDocument.Parse(line);
            var root = doc.RootElement;
            var op   = root.GetProperty("op").GetString() ?? "";
            var id   = root.TryGetProperty("id", out var idEl) ? idEl.GetString() ?? "" : "";

            switch (op)
            {
                case "ping":
                    Emit(new { op = "ping", status = "OK", protocol_version = ProtocolVersion, domains = new Dictionary<string, string>() });
                    break;

                case "bind":
                {
                    schema = SchemaField.ParseNode(root.GetProperty("schema"));
                    SetDefinitions(root.TryGetProperty("definitions", out var defsEl) ? defsEl : default);
                    auditEnabled = root.TryGetProperty("audit", out var aEl) && aEl.GetBoolean();

                    var typeName = root.TryGetProperty("type", out var tEl) ? tEl.GetString() ?? "" : "";
                    var formatName = root.TryGetProperty("format", out var fEl) ? fEl.GetString() ?? "" : "";
                    var pair = resolve(typeName, formatName);
                    if (pair is null)
                    {
                        serialize = null;
                        deserialize = null;
                        modelAudit = null;
                        Emit(new { op = "bind", status = "SKIPPED" });
                        break;
                    }
                    var kinds = UnsupportedKinds(schema);
                    if (kinds.Count > 0)
                    {
                        serialize = null;
                        deserialize = null;
                        modelAudit = null;
                        Emit(new { op = "bind", status = "UNSUPPORTED", kinds });
                        break;
                    }
                    (serialize, deserialize, modelAudit) = pair.Value;
                    Emit(new { op = "bind", status = "OK" });
                    break;
                }

                case "serialize":
                    try
                    {
                        if (serialize == null)
                        {
                            if (deserialize != null)
                                Emit(new { id, op = "serialize", status = "SKIPPED", reason = "direction not registered" });
                            else
                                Emit(new { id, op = "serialize", status = "ERROR", error = "no serializer configured (call bind first)" });
                            break;
                        }
                        var fm  = DecodeValue(schema, root.GetProperty("data"));

                        var before = auditEnabled ? AuditView(schema, fm) : null;

                        var rawBytes = serialize(fm);
                        var hex = Convert.ToHexString(rawBytes).ToLowerInvariant();

                        var audit = new Dictionary<string, object>();
                        if (auditEnabled && before != null)
                        {
                            // Mutation. On a model format the live state is the
                            // model, not the caller's FieldMap.
                            var baseline = before;
                            // The live state: the model on a model format, the
                            // caller's FieldMap otherwise. Both probes below read
                            // it, so neither can go blind on the model path.
                            Dictionary<string, object?> Current() =>
                                AuditView(schema, modelAudit?.Probe() ?? fm);

                            if (modelAudit?.Before is { } mb) baseline = AuditView(schema, mb);
                            var after = Current();
                            var diffs = DictDiffs(baseline, after);
                            if (diffs.Length > 0) audit["mutations"] = diffs;

                            // Output zero-copy: does the returned buffer alias
                            // the model's memory?
                            for (int i = 0; i < rawBytes.Length; i++) rawBytes[i] ^= 0xFF;
                            var zcAfter = Current();
                            for (int i = 0; i < rawBytes.Length; i++) rawBytes[i] ^= 0xFF;
                            var zcDiffs = DictDiffs(after, zcAfter);
                            if (zcDiffs.Length > 0) audit["output_zero_copy_fields"] = zcDiffs;

                            // Stability
                            byte[]? b2 = null;
                            try
                            {
                                b2 = serialize(fm);
                            }
                            catch (Exception e)
                            {
                                audit["stable"] = false;
                                audit["stable_error"] = e.Message;
                            }
                            if (b2 != null && hex != Convert.ToHexString(b2).ToLowerInvariant())
                                audit["stable"] = false;
                        }

                        if (audit.Count > 0)
                            Emit(new { id, op = "serialize", status = "OK", hex, audit });
                        else
                            Emit(new { id, op = "serialize", status = "OK", hex });
                    }
                    catch (Exception e) { Emit(new { id, op = "serialize", status = "ERROR", error = e.Message }); }
                    break;

                case "deserialize":
                    try
                    {
                        if (deserialize == null)
                        {
                            if (serialize != null)
                                Emit(new { id, op = "deserialize", status = "SKIPPED", reason = "direction not registered" });
                            else
                                Emit(new { id, op = "deserialize", status = "ERROR", error = "no deserializer configured (call bind first)" });
                            break;
                        }
                        var bytes = Convert.FromHexString(root.GetProperty("hex").GetString()!);
                        var bufSnapshot = auditEnabled ? (byte[])bytes.Clone() : null;

                        var fm = deserialize(bytes);

                        var audit = new Dictionary<string, object>();
                        if (auditEnabled && bufSnapshot != null)
                        {
                            // Deserialize stability
                            object? fm2 = null;
                            try
                            {
                                fm2 = deserialize((byte[])bufSnapshot.Clone());
                            }
                            catch (Exception e)
                            {
                                audit["deser_stable"] = false;
                                audit["deser_stable_error"] = e.Message;
                            }
                            if (fm2 != null && DictDiffs(AuditView(schema, fm), AuditView(schema, fm2)).Length > 0)
                                audit["deser_stable"] = false;

                            // Input-buffer mutation
                            if (!bufSnapshot.AsSpan().SequenceEqual(bytes))
                                audit["input_mutated"] = true;

                            // Zero-copy
                            var zc = DetectRootZeroCopy(fm, bytes);
                            if (zc.Length > 0) audit["zero_copy_fields"] = zc;
                        }

                        var data = EncodeValue(schema, fm);
                        if (audit.Count > 0)
                            Emit(new { id, op = "deserialize", status = "OK", data, audit });
                        else
                            Emit(new { id, op = "deserialize", status = "OK", data });
                    }
                    catch (Exception e) { Emit(new { id, op = "deserialize", status = "ERROR", error = e.Message }); }
                    break;

                case "exit":
                    Environment.Exit(0);
                    break;

                default:
                    Emit(new { id, op, status = "ERROR", error = $"unknown op \"{op}\"" });
                    break;
            }
        }
    }


    /// <summary>The one-key object a sum, an option or an enum travels as.</summary>
    private static JsonProperty SingleTag(JsonElement el)
    {
        var props = el.ValueKind == JsonValueKind.Object ? el.EnumerateObject().ToArray() : Array.Empty<JsonProperty>();
        if (props.Length != 1)
            throw new InvalidOperationException($"expected a one-key object, got {el.GetRawText()}");
        return props[0];
    }

    /// <summary>
    /// Decodes the "data" of a request, a value of the type under test: a
    /// FieldMap for a record, a Variant for a sum, the arm's name for an enum.
    /// </summary>
    public static object DecodeValue(SchemaField root, JsonElement data)
    {
        var tmp = new FieldMap();
        DecodeField(tmp, root, data);
        return tmp.Fields[root.Name]!;
    }

    /// <summary>The inverse of DecodeValue.</summary>
    public static object? EncodeValue(SchemaField root, object v) => EncodeField(root, v);

    public static FieldMap DecodeFieldMap(JsonElement data, IReadOnlyList<SchemaField> schema)
    {
        foreach (var prop in data.EnumerateObject())
            if (!schema.Any(sf => sf.Name == prop.Name))
                throw new KeyNotFoundException($"field \"{prop.Name}\" is not in the schema");
        var fm = new FieldMap();
        foreach (var sf in schema)
        {
            if (!data.TryGetProperty(sf.Name, out var el))
                throw new KeyNotFoundException($"field \"{sf.Name}\" is missing from the data");
            DecodeField(fm, sf, el);
        }
        return fm;
    }

    /// <summary>
    /// What each ref&lt;Name&gt; in the bound schema stands for, from the bind
    /// message's definitions. The worker loop binds one schema at a time, so
    /// only the bound schema's definitions are ever in use.
    /// </summary>
    private static Dictionary<string, SchemaField> definitions = new();

    /// <summary>Makes defs, a bind message's definitions object, what refs resolve against.</summary>
    public static void SetDefinitions(JsonElement defs)
    {
        definitions = defs.ValueKind == JsonValueKind.Object
            ? defs.EnumerateObject().ToDictionary(p => p.Name, p => SchemaField.ParseNode(p.Value))
            : new Dictionary<string, SchemaField>();
    }

    /// <summary>A node whose type is ref&lt;Name&gt; stands for the definition Name, under its own name.</summary>
    private static SchemaField ResolveRef(SchemaField sf)
    {
        if (!sf.Type.StartsWith("ref<")) return sf;
        if (!definitions.TryGetValue(sf.Type[4..^1], out var def))
            throw new InvalidOperationException($"{sf.Type} refers to a definition the bind message does not hold");
        return new SchemaField(sf.Name, def.Type, def.Fields, def.Tags, def.Variants, def.Key);
    }

    private static void DecodeField(FieldMap fm, SchemaField node, JsonElement el)
    {
        var sf = ResolveRef(node);
        var name = sf.Name;
        var type = sf.Type;

        switch (type)
        {
            case "uint8":  fm.SetU8(name,  el.GetByte());   break;
            case "uint16": fm.SetU16(name, el.GetUInt16()); break;
            case "uint32": fm.SetU32(name, el.GetUInt32()); break;
            case "uint64":  fm.SetU64(name,  ulong.Parse(el.GetString()!));   break;
            case "uint128": fm.SetU128(name, UInt128.Parse(el.GetString()!)); break;
            case "int8":  fm.SetI8(name,  el.GetSByte());  break;
            case "int16": fm.SetI16(name, el.GetInt16());  break;
            case "int32": fm.SetI32(name, el.GetInt32());  break;
            case "int64":  fm.SetI64(name,  long.Parse(el.GetString()!));   break;
            case "int128": fm.SetI128(name, Int128.Parse(el.GetString()!)); break;
            case "float32":
            {
                var b = Convert.FromHexString(el.GetString()!);
                fm.SetF32(name, BinaryPrimitives.ReadSingleLittleEndian(b));
                break;
            }
            case "float64":
            {
                var b = Convert.FromHexString(el.GetString()!);
                fm.SetF64(name, BinaryPrimitives.ReadDoubleLittleEndian(b));
                break;
            }
            // float16 and bfloat16 are held as the float that holds every value
            // of either exactly.
            case "float16":
            {
                var b = HalfBytes(el);
                fm.SetF32(name, (float)BitConverter.UInt16BitsToHalf(BinaryPrimitives.ReadUInt16LittleEndian(b)));
                break;
            }
            case "bfloat16":
            {
                var b = HalfBytes(el);
                fm.SetF32(name, BitConverter.Int32BitsToSingle(BinaryPrimitives.ReadUInt16LittleEndian(b) << 16));
                break;
            }
            case "bool":   fm.SetBool(name, el.GetBoolean()); break;
            case "string": fm.SetString(name, el.GetString()!); break;
            case "bytes":  fm.SetBytes(name, Convert.FromHexString(el.GetString()!)); break;
            // int: a decimal string of any size, held as a BigInteger.
            case "int":
            {
                var text = el.ValueKind == JsonValueKind.String ? el.GetString()! : "";
                if (!System.Text.RegularExpressions.Regex.IsMatch(text, "^-?[0-9]+$"))
                    throw new InvalidOperationException($"int must be a decimal string, got {el.GetRawText()}");
                fm.Fields[name] = BigInteger.Parse(text, System.Globalization.CultureInfo.InvariantCulture);
                break;
            }
            // bits: a string of 0 and 1, held as the bool[] a list<bool> is.
            case "bits":
            {
                var text = el.ValueKind == JsonValueKind.String ? el.GetString()! : "-";
                if (!System.Text.RegularExpressions.Regex.IsMatch(text, "^[01]*$"))
                    throw new InvalidOperationException($"bits must be a string of 0 and 1, got {el.GetRawText()}");
                fm.Fields[name] = text.Select(c => c == '1').ToArray();
                break;
            }
            case "struct":
                fm.SetStruct(name, DecodeFieldMap(el, sf.Fields));
                break;
            default:
                if (type.StartsWith("list<"))   { DecodeList(fm, sf, type[5..^1], el); break; }
                // Held as the list it travels as; the order is the runner's to ignore.
                if (type.StartsWith("set<") || type.StartsWith("bag<")) { DecodeList(fm, sf, type[4..^1], el); break; }
                if (sf.Key is not null) { fm.Fields[name] = DecodeEntries(sf, el); break; }
                if (type.StartsWith("optional<")) { DecodeOptional(fm, sf, type[9..^1], el); break; }
                if (type.StartsWith("array<"))
                {
                    // An array<T,N> is a list whose length the schema fixes, so it
                    // shares DecodeList outright and adds only the length check.
                    var (aElem, aLen) = SplitArrayType(type);
                    DecodeList(fm, sf, aElem, el);
                    var got = ((System.Collections.IEnumerable)fm.Fields[name]!).Cast<object?>().Count();
                    if (got != aLen)
                        throw new InvalidOperationException($"array {name}: expected {aLen} elements, got {got}");
                    break;
                }
                // enum<a,b,c>: {arm: null}, like a sum's unit arm, held as the
                // arm's name.
                if (type.StartsWith("enum<"))
                {
                    var arm = SingleTag(el);
                    if (arm.Value.ValueKind != JsonValueKind.Null)
                        throw new InvalidOperationException($"enum arm \"{arm.Name}\" carries {arm.Value.GetRawText()}, not null");
                    if (!type[5..^1].Split(',').Select(a => a.Trim()).Contains(arm.Name))
                        throw new InvalidOperationException($"\"{arm.Name}\" is not an arm of {type}");
                    fm.SetString(name, arm.Name);
                    return;
                }
                if (type.StartsWith("sum<")) { DecodeSum(fm, sf, el); return; }
                if (type.StartsWith("map<"))
                {
                    var (_, valType) = SplitMapTypes(type);
                    fm.SetMap(name, DecodeMap(valType, sf.Fields, el));
                    break;
                }
                // Breaking out would leave the field absent from the FieldMap,
                // surfacing far downstream as a missing value.
                throw new InvalidOperationException($"unknown type \"{type}\"");
        }
    }

    /// <summary>
    /// Decodes a sum wire value {tag: payload} (payload null for a unit variant)
    /// into a Variant, decoding the payload per the variant's own schema.
    /// </summary>
    private static void DecodeSum(FieldMap fm, SchemaField sf, JsonElement el)
    {
        var arm = SingleTag(el);
        var tag = arm.Name;
        var sv  = sf.FindVariant(tag);
        if (sv.Payload is null)
        {
            if (arm.Value.ValueKind != JsonValueKind.Null)
                throw new InvalidOperationException($"variant \"{tag}\" carries nothing, got {arm.Value.GetRawText()}");
            fm.SetVariant(sf.Name, tag);
            return;
        }
        var tmp = new FieldMap();
        DecodeField(tmp, sv.Payload, arm.Value);
        fm.SetVariant(sf.Name, tag, tmp.Fields[sv.Payload.Name]);
    }

    /// <summary>Splits "array&lt;T,N&gt;" into its element type and length.</summary>
    private static (string, int) SplitArrayType(string type)
    {
        var inner = type[6..^1];
        var comma = inner.LastIndexOf(',');
        return (inner[..comma].Trim(), int.Parse(inner[(comma + 1)..].Trim()));
    }

    /// <summary>Element types a list may carry: every scalar, plus a nested struct.</summary>
    private static readonly HashSet<string> ListElems = new()
    {
        "uint8", "uint16", "uint32", "uint64", "uint128",
        "int8", "int16", "int32", "int64", "int128",
        "float32", "float64", "bool", "string", "bytes", "int", "bits", "float16", "bfloat16",
        "struct",
    };

    /// <summary>
    /// Decodes every element through DecodeField, so a list supports exactly the
    /// element types a bare field does. The switch below only names the array
    /// each element type packs into.
    /// </summary>
    private static void DecodeList(FieldMap fm, SchemaField listSf, string elemType, JsonElement el)
    {
        var resolved = ResolveRef(new SchemaField(listSf.Name, elemType, listSf.Fields, listSf.Tags));
        var elem = resolved.Type;
        var sf = new SchemaField(listSf.Name, listSf.Type, resolved.Fields, listSf.Tags);
        if (!ListElems.Contains(elem))
            throw new InvalidOperationException($"unsupported list element type \"{elem}\"");

        var elemSf = new SchemaField("e", elem, sf.Fields, sf.Tags);
        var vals = new List<object?>();
        var i = 0;
        foreach (var item in el.EnumerateArray())
        {
            var tmp = new FieldMap();
            try { DecodeField(tmp, elemSf, item); }
            catch (Exception e) { throw new InvalidOperationException($"[{i}]: {e.Message}", e); }
            vals.Add(tmp.Fields["e"]);
            i++;
        }

        fm.Fields[sf.Name] = elem switch
        {
            "uint8"   => vals.Cast<byte>().ToArray(),
            "uint16"  => vals.Cast<ushort>().ToArray(),
            "uint32"  => vals.Cast<uint>().ToArray(),
            "uint64"  => vals.Cast<ulong>().ToArray(),
            "int8"    => vals.Cast<sbyte>().ToArray(),
            "int16"   => vals.Cast<short>().ToArray(),
            "int32"   => vals.Cast<int>().ToArray(),
            "int64"   => vals.Cast<long>().ToArray(),
            "uint128" => vals.Cast<UInt128>().ToArray(),
            "int128"  => vals.Cast<Int128>().ToArray(),
            "float32" or "float16" or "bfloat16" => vals.Cast<float>().ToArray(),
            "float64" => vals.Cast<double>().ToArray(),
            "bool"    => vals.Cast<bool>().ToArray(),
            "string"  => vals.Cast<string>().ToArray(),
            "bytes"   => vals.Cast<byte[]>().ToArray(),
            "struct"  => vals.Cast<FieldMap>().ToArray(),
            "int"     => vals.Cast<BigInteger>().ToArray(),
            "bits"    => vals.Cast<bool[]>().ToArray(),
            _ => throw new InvalidOperationException($"unsupported list element type \"{elem}\""),
        };
    }

    private static void DecodeOptional(FieldMap fm, SchemaField sf, string elem, JsonElement tagged)
    {
        var option = SingleTag(tagged);
        var el = option.Value;
        if (option.Name is not ("none" or "some"))
            throw new InvalidOperationException($"an option is none or some, not \"{option.Name}\"");
        if (option.Name == "none")
        {
            if (el.ValueKind != JsonValueKind.Null)
                throw new InvalidOperationException($"option none carries {el.GetRawText()}, not null");
            switch (elem)
            {
                case "string": fm.SetOptionalString(sf.Name, null); break;
                case "struct": fm.SetOptionalStruct(sf.Name, null); break;
                default: fm.Fields[sf.Name] = null; break;
            }
            return;
        }
        if (elem.StartsWith("optional<"))
        {
            var tmp = new FieldMap();
            DecodeField(tmp, new SchemaField(sf.Name, elem, sf.Fields, sf.Tags), el);
            fm.Fields[sf.Name] = new Some(tmp.Fields[sf.Name]);
            return;
        }
        switch (elem)
        {
            case "string": fm.SetOptionalString(sf.Name, el.GetString()); break;
            case "struct":
                fm.SetOptionalStruct(sf.Name, DecodeFieldMap(el, sf.Fields));
                break;
            default:
            {
                var inner = new SchemaField(sf.Name, elem, sf.Fields, sf.Tags);
                var tmp = new FieldMap();
                DecodeField(tmp, inner, el);
                if (tmp.Fields.TryGetValue(sf.Name, out var v)) fm.Fields[sf.Name] = v;
                break;
            }
        }
    }


    public static Dictionary<string, object?> EncodeFieldMap(FieldMap fm, IReadOnlyList<SchemaField> schema)
    {
        var out_ = new Dictionary<string, object?>();
        foreach (var sf in schema)
        {
            if (!fm.Fields.TryGetValue(sf.Name, out var v))
                throw new KeyNotFoundException($"field \"{sf.Name}\" is not set");
            out_[sf.Name] = EncodeField(sf, v);
        }
        return out_;
    }

    private static object? EncodeField(SchemaField node, object? v)
    {
        var sf = ResolveRef(node);
        var type = sf.Type;
        return type switch
        {
            "uint8" or "uint16" or "uint32" or "int8" or "int16" or "int32" => v,
            "uint64"  => ((ulong)v!).ToString(),
            "uint128" => ((UInt128)v!).ToString(),
            "int64"  => ((long)v!).ToString(),
            "int128" => ((Int128)v!).ToString(),
            "float32" => EncodeF32((float)v!),
            "float64" => EncodeF64((double)v!),
            "float16" => EncodeU16(BitConverter.HalfToUInt16Bits((Half)(float)v!)),
            "bfloat16" => EncodeU16(BFloat16Bits((float)v!)),
            "bool" => v,
            "string" => v,
            "bytes" => Convert.ToHexString((byte[])v!).ToLowerInvariant(),
            "int" => ((BigInteger)v!).ToString(System.Globalization.CultureInfo.InvariantCulture),
            "bits" => new string(((bool[])v!).Select(b => b ? '1' : '0').ToArray()),
            "struct" => EncodeFieldMap((FieldMap)v!, sf.Fields),
            _ when type.StartsWith("list<")    => EncodeList(sf, type[5..^1], v),
            _ when type.StartsWith("set<") || type.StartsWith("bag<") => EncodeList(sf, type[4..^1], v),
            _ when sf.Key is not null => EncodeEntries(sf, v),
            _ when type.StartsWith("optional<") => EncodeOptional(sf, type[9..^1], v),
            _ when type.StartsWith("array<")   => EncodeList(sf, SplitArrayType(type).Item1, v),
            _ when type.StartsWith("enum<") => new Dictionary<string, object?> { [(string)v!] = null },
            _ when type.StartsWith("sum<") => EncodeSum(sf, v),
            _ when type.StartsWith("map<") => EncodeMap(SplitMapTypes(type).Item2, sf.Fields, v),
            _ => throw new InvalidOperationException($"unknown type \"{type}\""),
        };
    }

    /// <summary>
    /// Inverse of DecodeSum: a Variant becomes {tag: payload}.
    /// </summary>
    private static object? EncodeSum(SchemaField sf, object? v)
    {
        if (v is not Variant variant)
            throw new InvalidOperationException($"expected a Variant for sum field \"{sf.Name}\"");
        var sv = sf.FindVariant(variant.Tag);
        return new Dictionary<string, object?>
        {
            [variant.Tag] = sv.Payload is null ? null : EncodeField(sv.Payload, variant.Value),
        };
    }

    /// <summary>
    /// Inverse of DecodeList: every element goes back out through EncodeField, so
    /// the two directions cannot cover different element types.
    /// </summary>
    private static object? EncodeList(SchemaField listSf, string elemType, object? v)
    {
        var resolved = ResolveRef(new SchemaField(listSf.Name, elemType, listSf.Fields, listSf.Tags));
        var elem = resolved.Type;
        var sf = new SchemaField(listSf.Name, listSf.Type, resolved.Fields, listSf.Tags);
        if (!ListElems.Contains(elem))
            throw new InvalidOperationException($"unsupported list element type \"{elem}\"");
        if (elem == "struct")
            return ((FieldMap[])v!).Select(fm => EncodeFieldMap(fm, sf.Fields)).ToArray();

        var elemSf = new SchemaField("e", elem, sf.Fields, sf.Tags);
        return ((System.Collections.IEnumerable)v!).Cast<object?>()
            .Select(x => EncodeField(elemSf, x)).ToArray();
    }

    private static object? EncodeOptional(SchemaField sf, string elem, object? v)
    {
        if (v is null) return new Dictionary<string, object?> { ["none"] = null };
        if (elem.StartsWith("optional<"))
        {
            if (v is not Some some)
                throw new InvalidOperationException($"expected a Some for nested option field \"{sf.Name}\"");
            return new Dictionary<string, object?>
            {
                ["some"] = EncodeField(new SchemaField(sf.Name, elem, sf.Fields, sf.Tags), some.Value),
            };
        }
        return new Dictionary<string, object?>
        {
            ["some"] = elem switch
            {
                "string" => v,
                "struct" => EncodeFieldMap((FieldMap)v!, sf.Fields),
                _ => EncodeField(new SchemaField(sf.Name, elem, sf.Fields, sf.Tags), v),
            },
        };
    }

    private static byte[] HalfBytes(JsonElement el)
    {
        var b = Convert.FromHexString(el.GetString()!);
        if (b.Length != 2) throw new InvalidOperationException($"expected 2 bytes of hex, got {el.GetRawText()}");
        return b;
    }

    private static string EncodeU16(ushort bits)
    {
        var b = new byte[2];
        BinaryPrimitives.WriteUInt16LittleEndian(b, bits);
        return Convert.ToHexString(b).ToLowerInvariant();
    }

    /// <summary>
    /// f rounded to a bfloat16, ties to even: a bfloat16 is a float32's top 16
    /// bits. A NaN keeps the top of its payload and is made quiet.
    /// </summary>
    private static ushort BFloat16Bits(float f)
    {
        var bits = (uint)BitConverter.SingleToInt32Bits(f);
        if ((bits & 0x7FFFFFFF) > 0x7F800000) return (ushort)((bits >> 16) | 0x0040);
        return (ushort)((bits + 0x7FFF + ((bits >> 16) & 1)) >> 16);
    }

    private static string EncodeF32(float f)
    {
        var b = new byte[4];
        BinaryPrimitives.WriteSingleLittleEndian(b, f);
        return Convert.ToHexString(b).ToLowerInvariant();
    }

    private static string EncodeF64(double d)
    {
        var b = new byte[8];
        BinaryPrimitives.WriteDoubleLittleEndian(b, d);
        return Convert.ToHexString(b).ToLowerInvariant();
    }

    /// <summary>The schemas of an entry's key and value, named "k" and "v".</summary>
    private static (SchemaField, SchemaField) EntrySchemas(SchemaField sf)
    {
        var k = sf.Key!;
        return (new SchemaField("k", k.Type, k.Fields, k.Tags, k.Variants, k.Key),
                new SchemaField("v", SplitMapTypes(sf.Type).Item2, sf.Fields));
    }

    /// <summary>
    /// An omap, or a map whose key no JSON object can carry, travels as [key,
    /// value] entries and is held as a list of KeyValuePair, in order.
    /// </summary>
    private static List<KeyValuePair<object?, object?>> DecodeEntries(SchemaField sf, JsonElement el)
    {
        var (keySf, valSf) = EntrySchemas(sf);
        var out_ = new List<KeyValuePair<object?, object?>>();
        foreach (var pair in el.EnumerateArray())
        {
            if (pair.ValueKind != JsonValueKind.Array || pair.GetArrayLength() != 2)
                throw new InvalidOperationException($"an entry is a [key, value] pair, got {pair.GetRawText()}");
            var tmp = new FieldMap();
            DecodeField(tmp, keySf, pair[0]);
            DecodeField(tmp, valSf, pair[1]);
            out_.Add(new KeyValuePair<object?, object?>(tmp.Fields["k"], tmp.Fields["v"]));
        }
        return out_;
    }

    private static object?[] EncodeEntries(SchemaField sf, object? v)
    {
        var (keySf, valSf) = EntrySchemas(sf);
        return ((List<KeyValuePair<object?, object?>>)v!)
            .Select(e => (object?)new[] { EncodeField(keySf, e.Key), EncodeField(valSf, e.Value) })
            .ToArray();
    }

    private static (string, string) SplitMapTypes(string type)
    {
        var inner = type[(type.IndexOf('<') + 1)..^1];
        int depth = 0;
        for (int i = 0; i < inner.Length; i++)
        {
            if (inner[i] == '<' || inner[i] == '[') depth++;
            else if (inner[i] == '>' || inner[i] == ']') depth--;
            else if (inner[i] == ',' && depth == 0)
                return (inner[..i].Trim(), inner[(i+1)..].Trim());
        }
        return ("", inner.Trim());
    }

    /// <summary>
    /// Decodes every value through DecodeField, so a map supports exactly the
    /// value types a bare field does.
    /// </summary>
    private static Dictionary<string, object?> DecodeMap(string valType,
        IReadOnlyList<SchemaField> nestedSchema, JsonElement el)
    {
        var valSf = new SchemaField("v", valType, nestedSchema);
        var m = new Dictionary<string, object?>();
        foreach (var kv in el.EnumerateObject())
        {
            var tmp = new FieldMap();
            DecodeField(tmp, valSf, kv.Value);
            m[kv.Name] = tmp.Fields["v"];
        }
        return m;
    }

    /// <summary>Inverse of DecodeMap: every value goes back out through EncodeField.</summary>
    private static Dictionary<string, object?> EncodeMap(string valType,
        IReadOnlyList<SchemaField> nestedSchema, object? v)
    {
        var valSf = new SchemaField("v", valType, nestedSchema);
        var src = (Dictionary<string, object?>)v!;
        var out_ = new Dictionary<string, object?>();
        foreach (var k in src.Keys.OrderBy(k => k, StringComparer.Ordinal))
            out_[k] = EncodeField(valSf, src[k]);
        return out_;
    }

    private const string AddrEnv = "SERIFY_ADDR";
    private const string TokenEnv = "SERIFY_TOKEN";

    /// <summary>
    /// Connects to the runner and sends it the token: the protocol has a stream
    /// of its own because anything the worker prints to stdout would corrupt it
    /// there.
    /// </summary>
    private static NetworkStream ConnectToRunner()
    {
        var addr = Environment.GetEnvironmentVariable(AddrEnv);
        var token = Environment.GetEnvironmentVariable(TokenEnv);
        if (string.IsNullOrEmpty(addr) || string.IsNullOrEmpty(token))
            throw new InvalidOperationException(
                $"{AddrEnv} and {TokenEnv} are not set: a worker runs under the serify runner, which sets them");
        int sep = addr.LastIndexOf(':');
        // One small message per round trip: Nagle's algorithm would hold each
        // behind the ACK of the last.
        var client = new TcpClient { NoDelay = true };
        client.Connect(addr[..sep], int.Parse(addr[(sep + 1)..], CultureInfo.InvariantCulture));
        var stream = client.GetStream();
        stream.Write(Encoding.UTF8.GetBytes(token + "\n"));
        return stream;
    }
}

/// <summary>Marks a class as a Serify model, enabling ToFieldMap / FromFieldMap.</summary>
[AttributeUsage(AttributeTargets.Class, Inherited = false)]
public sealed class SerifyModelAttribute : Attribute { }

/// <summary>Maps a property to a serify schema key.  Defaults to the property name.</summary>
[AttributeUsage(AttributeTargets.Property | AttributeTargets.Field, Inherited = false)]
public sealed class SerifyFieldAttribute : Attribute
{
    public string? Name { get; }
    public SerifyFieldAttribute() { }
    public SerifyFieldAttribute(string name) => Name = name;
}

/// <summary>Reflection-based helpers for [SerifyModel] / [SerifyField] classes.</summary>
public static class SerifyModel
{
    /// <summary>
    /// Default schema key for a member: <c>EntryId</c> becomes <c>entry_id</c>.
    /// C# members are PascalCase and schema keys are snake_case, so bridging the
    /// two is the library's job — pass a name to [SerifyField] to override.
    /// </summary>
    private static string DefaultKey(string memberName)
    {
        var sb = new StringBuilder(memberName.Length + 4);
        for (int i = 0; i < memberName.Length; i++)
        {
            char c = memberName[i];
            if (char.IsUpper(c))
            {
                if (i != 0) sb.Append('_');
                sb.Append(char.ToLowerInvariant(c));
            }
            else sb.Append(c);
        }
        return sb.ToString();
    }

    /// <summary>Convert a [SerifyModel] instance to a FieldMap.</summary>
    public static FieldMap ToFieldMap<T>(T obj) where T : class => ToFieldMapOf(typeof(T), obj);

    /// <summary>Is this type a [SerifyModel]? How a nested struct is recognised.</summary>
    private static bool IsModel(Type t) => Attribute.IsDefined(t, typeof(SerifyModelAttribute));

    private static FieldMap ToFieldMapOf(Type type, object obj)
    {
        var fm = new FieldMap();
        foreach (var prop in type.GetProperties(System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.Instance))
        {
            if (!Attribute.IsDefined(prop, typeof(SerifyFieldAttribute))) continue;
            var key = (Attribute.GetCustomAttribute(prop, typeof(SerifyFieldAttribute)) as SerifyFieldAttribute)?.Name ?? DefaultKey(prop.Name);
            var val = prop.GetValue(obj);
            // A closed record hierarchy is C#'s sum type, so a member declared
            // with one is a sum — see ToVariant.
            if (SumArms(prop.PropertyType) is { } arms) fm.Fields[key] = ToVariant(arms, key, val);
            else SetFieldMapValue(fm, key, val);
        }
        foreach (var fld in type.GetFields(System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.Instance))
        {
            if (!Attribute.IsDefined(fld, typeof(SerifyFieldAttribute))) continue;
            var key = (Attribute.GetCustomAttribute(fld, typeof(SerifyFieldAttribute)) as SerifyFieldAttribute)?.Name ?? DefaultKey(fld.Name);
            var val = fld.GetValue(obj);
            SetFieldMapValue(fm, key, val);
        }
        return fm;
    }

    /// <summary>Create a [SerifyModel] instance from a FieldMap.</summary>
    public static T FromFieldMap<T>(FieldMap fm) where T : class, new() => (T)FromFieldMapOf(typeof(T), fm);

    /// <summary>
    /// Convert a model to the value under test: a closed record hierarchy is a
    /// sum, rendered as its Variant; any other model is a record.
    /// </summary>
    public static object ToValue<T>(T obj) where T : class
        => SumArms(typeof(T)) is { } arms ? ToVariant(arms, typeof(T).Name, obj) : ToFieldMapOf(typeof(T), obj);

    /// <summary>The inverse of <see cref="ToValue{T}"/>.</summary>
    public static T FromValue<T>(object value) where T : class
    {
        if (SumArms(typeof(T)) is { } arms)
        {
            return value is Variant v
                ? (T)FromVariant(arms, typeof(T), v)
                : throw new InvalidOperationException(
                    $"{typeof(T).Name} is a sum, but the value under test is a {value.GetType().Name}");
        }
        return value is FieldMap fm
            ? (T)FromFieldMapOf(typeof(T), fm)
            : throw new InvalidOperationException(
                $"{typeof(T).Name} is a record, but the value under test is a {value.GetType().Name}: "
                + "a sum under test has a closed record hierarchy for its model");
    }

    private static object FromFieldMapOf(Type type, FieldMap fm)
    {
        var obj = Activator.CreateInstance(type)!;
        foreach (var prop in type.GetProperties(System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.Instance))
        {
            if (!Attribute.IsDefined(prop, typeof(SerifyFieldAttribute))) continue;
            var key = (Attribute.GetCustomAttribute(prop, typeof(SerifyFieldAttribute)) as SerifyFieldAttribute)?.Name ?? DefaultKey(prop.Name);
            if (!prop.CanWrite) continue;
            var val = ModelField(fm, key);
            if (SumArms(prop.PropertyType) is { } arms && val is Variant variant)
                prop.SetValue(obj, FromVariant(arms, prop.PropertyType, variant));
            else
                prop.SetValue(obj, ConvertValue(val, prop.PropertyType));
        }
        foreach (var fld in type.GetFields(System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.Instance))
        {
            if (!Attribute.IsDefined(fld, typeof(SerifyFieldAttribute))) continue;
            var key = (Attribute.GetCustomAttribute(fld, typeof(SerifyFieldAttribute)) as SerifyFieldAttribute)?.Name ?? DefaultKey(fld.Name);
            fld.SetValue(obj, ConvertValue(ModelField(fm, key), fld.FieldType));
        }
        return obj;
    }

    private static object? ModelField(FieldMap fm, string key) =>
        fm.Fields.TryGetValue(key, out var v) ? v : throw new KeyNotFoundException($"field \"{key}\" not found");

    // C# has no discriminated union keyword, but an abstract record with a
    // private constructor and nested sealed records is the closed hierarchy that
    // stands in for one — and it is all the binding needs: the nested types name
    // the arms and each arm's primary-constructor parameters give its payload.
    // No converter, no registration.
    //
    // The arity rule is the same one every serify binding uses, because a sum
    // is a sum-of-products:
    //
    //     0 parameters -> a unit variant, no payload
    //     1 parameter  -> that parameter's value is the payload
    //     N parameters -> the payload is a struct holding the N parameters

    /// <summary>The arms of a closed record hierarchy, or null if <paramref name="t"/> is not one.</summary>
    private static Type[]? SumArms(Type t)
    {
        if (!t.IsAbstract || t.IsInterface || t == typeof(object)) return null;
        // NonPublic too: GetNestedTypes() alone returns only public nested types,
        // and an `internal` hierarchy is perfectly ordinary.
        var nested = t.GetNestedTypes(System.Reflection.BindingFlags.Public
                                      | System.Reflection.BindingFlags.NonPublic);
        var arms = Array.FindAll(nested, n => n.BaseType == t);
        return arms.Length > 0 ? arms : null;
    }

    /// <summary>Schema tag for an arm: its name in snake_case.</summary>
    private static string ArmTag(Type arm) => DefaultKey(arm.Name);

    private static System.Reflection.ParameterInfo[] ArmParams(Type arm) =>
        arm.GetConstructors()[0].GetParameters();

    /// <summary>Render the active arm of a closed hierarchy as a Variant.</summary>
    private static Variant ToVariant(Type[] arms, string key, object? val)
    {
        if (val == null) throw new InvalidOperationException($"{key} is unset");
        var arm = val.GetType();
        if (Array.IndexOf(arms, arm) < 0)
        {
            throw new InvalidOperationException(
                $"{key}: {arm.Name} is not one of {string.Join(", ", Array.ConvertAll(arms, a => a.Name))}");
        }

        var ps = ArmParams(arm);
        if (ps.Length == 0) return new Variant(ArmTag(arm), null);
        if (ps.Length == 1)
        {
            var payload1 = ArmValue(arm, val, ps[0]);
            // A single payload that is itself a model travels as a struct.
            if (payload1 is { } m && IsModel(m.GetType())) payload1 = ToFieldMapOf(m.GetType(), m);
            return new Variant(ArmTag(arm), payload1);
        }

        var payload = new FieldMap();                       // N parameters -> a struct
        foreach (var p in ps) SetFieldMapValue(payload, DefaultKey(p.Name!), ArmValue(arm, val, p));
        return new Variant(ArmTag(arm), payload);
    }

    /// <summary>A positional record parameter is exposed as a property of the same name.</summary>
    private static object? ArmValue(Type arm, object val, System.Reflection.ParameterInfo p) =>
        arm.GetProperty(p.Name!)?.GetValue(val)
        ?? throw new InvalidOperationException($"{arm.Name}: no property for parameter {p.Name}");

    /// <summary>Rebuild the active arm of a closed hierarchy from a Variant.</summary>
    private static object FromVariant(Type[] arms, Type declared, Variant v)
    {
        foreach (var arm in arms)
        {
            if (ArmTag(arm) != v.Tag) continue;
            var ps = ArmParams(arm);
            var args = new object?[ps.Length];
            if (ps.Length == 1)
            {
                args[0] = ConvertValue(v.Value, ps[0].ParameterType);
            }
            else if (ps.Length > 1)
            {
                if (v.Value is not FieldMap payload)
                    throw new InvalidOperationException($"variant \"{v.Tag}\" needs a struct payload");
                for (int i = 0; i < ps.Length; i++)
                {
                    args[i] = ConvertValue(ModelField(payload, DefaultKey(ps[i].Name!)), ps[i].ParameterType);
                }
            }
            return Activator.CreateInstance(arm, args)!;
        }
        throw new InvalidOperationException(
            $"unknown variant \"{v.Tag}\" for {declared.Name} " +
            $"(declared: {string.Join(", ", Array.ConvertAll(arms, ArmTag))})");
    }

    private static void SetFieldMapValue(FieldMap fm, string key, object? val)
    {
        // A null is a field, not an absent one: it is how an optional<T> says
        // "no value", and skipping it would silently omit the key.
        if (val == null) { fm.Fields[key] = null; return; }
        switch (val)
        {
            case byte   v: fm.SetU8(key, v); break;
            case ushort v: fm.SetU16(key, v); break;
            case uint   v: fm.SetU32(key, v); break;
            case ulong  v: fm.SetU64(key, v); break;
            case sbyte  v: fm.SetI8(key, v); break;
            case short  v: fm.SetI16(key, v); break;
            case int    v: fm.SetI32(key, v); break;
            case long   v: fm.SetI64(key, v); break;
            case UInt128 v: fm.SetU128(key, v); break;
            case Int128  v: fm.SetI128(key, v); break;
            case BigInteger v: fm.Fields[key] = v; break;
            case float  v: fm.SetF32(key, v); break;
            case double v: fm.SetF64(key, v); break;
            case bool   v: fm.SetBool(key, v); break;
            case string v: fm.SetString(key, v); break;
            case byte[] v: fm.SetBytes(key, v); break;
            case FieldMap v: fm.SetStruct(key, v); break;
            case FieldMap[] v: fm.SetListStruct(key, v); break;
            // A list<struct> arrives as an array of models; convert the elements.
            // Every other array is stored as-is, since the schema — not the
            // runtime element type — decides the wire form.
            case System.Array v when v.GetType().GetElementType() is { } et && IsModel(et):
                fm.SetListStruct(key, v.Cast<object>().Select(x => ToFieldMapOf(x.GetType(), x)).ToArray());
                break;
            case System.Array v: fm.Fields[key] = v; break;
            case Dictionary<string, object?> v: fm.SetMap(key, v); break;
            // Every other string-keyed dictionary, for the same reason as the
            // array above: the schema decides a map<K,V>'s wire form, not the
            // runtime value type.
            case System.Collections.IDictionary v:
            {
                var m = new Dictionary<string, object?>(v.Count);
                foreach (System.Collections.DictionaryEntry e in v)
                {
                    // map<K,struct>: the values are models and become FieldMaps,
                    // the same conversion the array case above does.
                    m[(string)e.Key] = e.Value is { } ev && IsModel(ev.GetType())
                        ? ToFieldMapOf(ev.GetType(), ev)
                        : e.Value;
                }
                fm.SetMap(key, m);
                break;
            }
            case Variant v: fm.Fields[key] = v; break;
            // A nested [SerifyModel] is a struct. Without this it reaches the
            // ToString() default below and goes out as its own type name.
            case { } v when IsModel(v.GetType()): fm.SetStruct(key, ToFieldMapOf(v.GetType(), v)); break;
            default:
                throw new InvalidOperationException($"field {key}: unsupported type {val.GetType()}");
        }
    }

    private static object? ConvertValue(object? val, Type targetType)
    {
        if (val == null)
        {
            if (targetType.IsValueType && Nullable.GetUnderlyingType(targetType) == null)
                throw new InvalidOperationException($"null cannot be assigned to non-nullable {targetType}");
            return null;
        }
        if (targetType.IsInstanceOfType(val)) return val;
        if (targetType == typeof(FieldMap) && val is FieldMap fm) return fm;
        // The way back for the two cases above. A struct arrives as a FieldMap
        // and a list<struct> as FieldMap[]; without these the property
        // assignment throws, so a nested struct could go out but never return.
        if (val is FieldMap nested && IsModel(targetType)) return FromFieldMapOf(targetType, nested);
        if (val is System.Array arr && targetType.IsArray
            && targetType.GetElementType() is { } elemType && IsModel(elemType))
        {
            var built = Array.CreateInstance(elemType, arr.Length);
            for (int i = 0; i < arr.Length; i++)
                built.SetValue(ConvertValue(arr.GetValue(i), elemType), i);
            return built;
        }
        // The other half of the IDictionary case in SetFieldMapValue: a map
        // comes back as Dictionary<string, object?> and has to be rebuilt as
        // whatever the model declared, converting each value on the way. Without
        // this the property assignment throws InvalidCastException, so the map
        // could go out but never come back.
        if (val is Dictionary<string, object?> boxed
            && targetType.IsGenericType
            && targetType.GetGenericTypeDefinition() == typeof(Dictionary<,>)
            && targetType.GetGenericArguments()[0] == typeof(string))
        {
            var valueType = targetType.GetGenericArguments()[1];
            var typed = (System.Collections.IDictionary)Activator.CreateInstance(targetType)!;
            foreach (var e in boxed) typed[e.Key] = ConvertValue(e.Value, valueType);
            return typed;
        }
        try { return Convert.ChangeType(val, targetType); }
        catch (Exception e) when (e is InvalidCastException or FormatException or OverflowException)
        {
            throw new InvalidOperationException($"cannot convert {val.GetType()} to {targetType}: {e.Message}", e);
        }
    }
}
