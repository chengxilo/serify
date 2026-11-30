// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// Round-trips the vectors every library shares: decoding each wire value and
// encoding it back must give the value it came from. No test framework, so the
// library's tests add no dependency. From the repo root:
//
//     dotnet run --project lib/csharp/test -- lib/vectors/vectors.json
//
// Exits non-zero if any vector fails.

using System.Text.Json;
using System.Text.Json.Nodes;
using Serify;

if (args.Length != 1)
    throw new ArgumentException("usage: VectorsCheck <path to vectors.json>");

using var doc = JsonDocument.Parse(File.ReadAllText(args[0]));
var failures = 0;
foreach (var v in doc.RootElement.EnumerateArray())
{
    var schema = SchemaField.ParseArray(v.GetProperty("schema"));
    var data = v.GetProperty("data");
    // Serialized the way the worker emits a response.
    var got = JsonSerializer.Serialize(Worker.EncodeFieldMap(Worker.DecodeFieldMap(data, schema), schema));
    var ok = JsonNode.DeepEquals(JsonNode.Parse(got), JsonNode.Parse(data.GetRawText()));
    Console.WriteLine($"{(ok ? "ok  " : "FAIL")} {v.GetProperty("name").GetString()} round-trips");
    if (!ok)
    {
        Console.WriteLine($"     got {got}");
        failures++;
    }
}
// Each vector's schema is one the library implements, and kinds.json, beside
// vectors.json, names what it must report missing.
foreach (var v in doc.RootElement.EnumerateArray())
{
    var got = Worker.UnsupportedKinds(SchemaField.ParseArray(v.GetProperty("schema")));
    failures += Report(got.Count == 0, $"{v.GetProperty("name").GetString()} needs no unsupported kind", got);
}
using var kinds = JsonDocument.Parse(File.ReadAllText(Path.Combine(Path.GetDirectoryName(args[0])!, "kinds.json")));
foreach (var k in kinds.RootElement.EnumerateArray())
{
    var got = Worker.UnsupportedKinds(SchemaField.ParseArray(k.GetProperty("schema")));
    var want = k.GetProperty("unsupported").EnumerateArray().Select(e => e.GetString()!).ToList();
    failures += Report(got.SequenceEqual(want), k.GetProperty("name").GetString()!, got);
}
if (failures > 0)
{
    Console.WriteLine($"{failures} vector(s) failed");
    Environment.Exit(1);
}

static int Report(bool ok, string what, IReadOnlyList<string> got)
{
    Console.WriteLine($"{(ok ? "ok  " : "FAIL")} {what}");
    if (!ok) Console.WriteLine($"     got [{string.Join(", ", got)}]");
    return ok ? 0 : 1;
}
