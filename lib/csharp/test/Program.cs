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
    var schema = SchemaField.ParseNode(v.GetProperty("schema"));
    var data = v.GetProperty("data");
    // Serialized the way the worker emits a response.
    var got = JsonSerializer.Serialize(Worker.EncodeValue(schema, Worker.DecodeValue(schema, data)));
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
    var got = Worker.UnsupportedKinds(SchemaField.ParseNode(v.GetProperty("schema")));
    failures += Report(got.Count == 0, $"{v.GetProperty("name").GetString()} needs no unsupported kind", got);
}
using var kinds = JsonDocument.Parse(File.ReadAllText(Path.Combine(Path.GetDirectoryName(args[0])!, "kinds.json")));
foreach (var k in kinds.RootElement.EnumerateArray())
{
    var got = Worker.UnsupportedKinds(SchemaField.ParseNode(k.GetProperty("schema")));
    var want = k.GetProperty("unsupported").EnumerateArray().Select(e => e.GetString()!).ToList();
    failures += Report(got.SequenceEqual(want), k.GetProperty("name").GetString()!, got);
}
// The vectors of kinds only some libraries implement: each whose kinds this one
// implements round-trips.
using var partial = JsonDocument.Parse(File.ReadAllText(Path.Combine(Path.GetDirectoryName(args[0])!, "partial", "vectors.json")));
var partialRan = 0;
foreach (var v in partial.RootElement.EnumerateArray())
{
    var schema = SchemaField.ParseNode(v.GetProperty("schema"));
    if (Worker.UnsupportedKinds(schema).Count > 0) continue;
    Worker.SetDefinitions(v.TryGetProperty("definitions", out var defs) ? defs : default);
    var data = v.GetProperty("data");
    var got = JsonSerializer.Serialize(Worker.EncodeValue(schema, Worker.DecodeValue(schema, data)));
    failures += Report(JsonNode.DeepEquals(JsonNode.Parse(got), JsonNode.Parse(data.GetRawText())),
        $"{v.GetProperty("name").GetString()} (partial) round-trips", new[] { got });
    partialRan++;
}
failures += Report(partialRan > 0, "int and bits are implemented, so their vectors run", new[] { "none ran" });

// An option travels as the sum none | some(T) and an enum as {arm: null}; the
// bare forms fail.
using var taggedDoc = JsonDocument.Parse(
    """{"type":"struct","fields":[{"name":"o","type":"optional<uint64>"},{"name":"e","type":"enum<red,green>"}]}""");
var tagged = SchemaField.ParseNode(taggedDoc.RootElement);
foreach (var bad in new[]
{
    """{"o":"5","e":{"red":null}}""",
    """{"o":null,"e":{"red":null}}""",
    """{"o":{"maybe":"5"},"e":{"red":null}}""",
    """{"o":{"none":null},"e":"red"}""",
    """{"o":{"none":null},"e":{"blue":null}}""",
})
{
    using var badDoc = JsonDocument.Parse(bad);
    var rejected = false;
    try { Worker.DecodeValue(tagged, badDoc.RootElement); }
    catch (InvalidOperationException) { rejected = true; }
    failures += Report(rejected, $"rejects {bad}", new[] { "accepted" });
}

// A sum under test has a closed record hierarchy for its model.
using var shapeDoc = JsonDocument.Parse(
    """{"type":"sum<empty, circle: uint32>","variants":[{"name":"empty"},{"name":"circle","payload":{"name":"circle","type":"uint32"}}]}""");
var shape = SchemaField.ParseNode(shapeDoc.RootElement);
using var circleDoc = JsonDocument.Parse("""{"circle":9}""");
var model = SerifyModel.FromValue<Shape>(Worker.DecodeValue(shape, circleDoc.RootElement));
failures += Report(model == new Shape.Circle(9), "a sum under test reaches its record hierarchy", new[] { $"{model}" });
var back = JsonSerializer.Serialize(Worker.EncodeValue(shape, SerifyModel.ToValue(model)));
failures += Report(back == """{"circle":9}""", "a record hierarchy goes back out as its variant", new[] { back });

foreach (var (name, get) in new (string, Action<FieldMap>)[]
{
    ("GetU32", fm => fm.GetU32("gone")),
    ("GetListU32", fm => fm.GetListU32("gone")),
    ("GetStruct", fm => fm.GetStruct("gone")),
    ("GetOptionalString", fm => fm.GetOptionalString("gone")),
    ("GetMap", fm => fm.GetMap("gone")),
})
{
    string message;
    try
    {
        get(new FieldMap());
        message = "returned";
    }
    catch (KeyNotFoundException e)
    {
        message = e.Message;
    }
    failures += Report(message == "field \"gone\" not found", $"{name} of a missing field throws, naming it", new[] { message });
}
using var twoFieldsDoc = JsonDocument.Parse(
    """{"type":"struct","fields":[{"name":"a","type":"uint32"},{"name":"b","type":"string"}]}""");
var twoFields = SchemaField.ParseNode(twoFieldsDoc.RootElement).Fields;
using var onlyADoc = JsonDocument.Parse("""{"a":5}""");
using var extraCDoc = JsonDocument.Parse("""{"a":5,"b":"x","c":1}""");
var onlyA = new FieldMap();
onlyA.SetU32("a", 5);
foreach (var (what, act, want) in new (string, Action, string)[]
{
    ("decoding data that lacks a field", () => Worker.DecodeFieldMap(onlyADoc.RootElement, twoFields), "field \"b\" is missing from the data"),
    ("decoding data with a field not in the schema", () => Worker.DecodeFieldMap(extraCDoc.RootElement, twoFields), "field \"c\" is not in the schema"),
    ("encoding a FieldMap that lacks a field", () => Worker.EncodeFieldMap(onlyA, twoFields), "field \"b\" is not set"),
})
{
    string message;
    try
    {
        act();
        message = "returned";
    }
    catch (KeyNotFoundException e)
    {
        message = e.Message;
    }
    failures += Report(message == want, $"{what} throws, naming it", new[] { message });
}
var withNone = new FieldMap();
withNone.SetOptionalString("note", null);
failures += Report(withNone.GetOptionalString("note") is null, "an optional getter returns null for a present none",
    new[] { $"{withNone.GetOptionalString("note")}" });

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

abstract record Shape
{
    private Shape() { }
    public sealed record Empty() : Shape;
    public sealed record Circle(uint Radius) : Shape;
}
