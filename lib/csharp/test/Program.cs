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
if (failures > 0)
{
    Console.WriteLine($"{failures} vector(s) failed");
    Environment.Exit(1);
}
