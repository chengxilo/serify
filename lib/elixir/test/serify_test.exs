# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule WorkerLibTest do
  use ExUnit.Case, async: true

  alias WorkerLib.Type

  # A model with a byte layout of its own: one u32, little-endian.
  defmodule Rec do
    use WorkerLib.Serify.Model

    defstruct [:n]

    serify_field(:n, :u32)

    def marshal(%__MODULE__{n: n}), do: <<n::little-32>>
    def unmarshal(<<n::little-32>>), do: %__MODULE__{n: n}
  end

  defp as_type do
    %{"rec" => %Type{model: Rec, formats: %{"binary" => {&Rec.marshal/1, &Rec.unmarshal/1}}}}
  end

  defp as_map do
    %{"rec" => %{"binary" => {fn _fm -> <<>> end, fn _data -> %{} end}}}
  end

  # Every library decodes each wire value and encodes it back, and must give
  # the value it came from.
  test "the shared vectors round-trip" do
    path = Path.join([__DIR__, "..", "..", "vectors", "vectors.json"])

    for v <- path |> File.read!() |> Jason.decode!() do
      schema = WorkerLib.parse_schema_node(v["schema"], "")
      out = WorkerLib.encode_value(schema, WorkerLib.decode_value(schema, v["data"]))
      assert out == v["data"], "#{v["name"]} did not round-trip"
    end
  end

  # Each vector's schema is one the library implements, and kinds.json names
  # what it must report missing.
  test "unsupported kinds match the shared lists" do
    read = fn file -> Path.join([__DIR__, "..", "..", "vectors", file]) |> File.read!() |> Jason.decode!() end

    for v <- read.("vectors.json") do
      assert WorkerLib.unsupported_kinds(WorkerLib.parse_schema_node(v["schema"], "")) == [], v["name"]
    end

    for k <- read.("kinds.json") do
      assert WorkerLib.unsupported_kinds(WorkerLib.parse_schema_node(k["schema"], "")) == k["unsupported"],
             k["name"]
    end
  end

  # ── resolve_registered ──────────────────────────────────────────────────
  #
  # The test a conformance run cannot replace. An unresolved (type, format) is
  # reported SKIPPED, so a spelling resolve_registered fails to understand
  # yields a *green* run made entirely of SKIPs, indistinguishable from a
  # worker that honestly does not implement the type.

  test "resolve_registered handles both registration shapes" do
    for {name, suite} <- [{"Type", as_type()}, {"map", as_map()}] do
      assert {ser, deser} = WorkerLib.resolve_registered(suite, "rec", "binary"),
             "#{name} registration resolved to nothing"

      assert is_function(ser, 1), "#{name} registration lost its serializer"
      assert is_function(deser, 1), "#{name} registration lost its deserializer"
    end
  end

  # The specific way this goes wrong in Elixir and nowhere else: %Type{} passes
  # is_map/1, so a resolver whose is_map clause is tried first reaches
  # Map.get(%Type{}, "binary"), gets nil, and reports SKIPPED. This asserts the
  # struct clause wins.
  test "a %Type{} is not mistaken for a format map, which is_map cannot tell apart" do
    assert is_map(%Type{model: Rec, formats: %{}}),
           "premise of this test: a struct is a map"

    assert Map.get(%Type{model: Rec, formats: %{"binary" => {&Rec.marshal/1, &Rec.unmarshal/1}}},
             "binary"
           ) == nil,
           "premise of this test: reading a format off the struct answers nil"

    assert {_, _} = WorkerLib.resolve_registered(as_type(), "rec", "binary")
  end

  test "unknown type or format resolves to nil" do
    assert WorkerLib.resolve_registered(as_type(), "rec", "json") == nil
    assert WorkerLib.resolve_registered(as_type(), "nope", "binary") == nil
    assert WorkerLib.resolve_registered(as_map(), "nope", "binary") == nil
  end

  # ── the model conversion itself ─────────────────────────────────────────

  test "a model-backed format converts field map <-> model on both sides" do
    {ser, deser} = WorkerLib.resolve_registered(as_type(), "rec", "binary")

    assert ser.(%{"n" => 7}) == <<7, 0, 0, 0>>
    assert deser.(<<9, 0, 0, 0>>) == %{"n" => 9}
  end

  test "decoding data that lacks a field, or encoding a field map that lacks one, raises" do
    schema = WorkerLib.parse_schema_node(
      %{"type" => "struct", "fields" => [%{"name" => "a", "type" => "uint32"}, %{"name" => "b", "type" => "string"}]}, "").fields
    assert_raise KeyError, ~s(field "b" is missing from the data), fn -> WorkerLib.decode_field_map(%{"a" => 5}, schema) end
    assert_raise KeyError, ~s(field "c" is not in the schema), fn -> WorkerLib.decode_field_map(%{"a" => 5, "b" => "x", "c" => 1}, schema) end
    assert_raise KeyError, ~s(field "b" is not set), fn -> WorkerLib.encode_field_map(%{"a" => 5}, schema) end
  end

  test "a model read from a field map that lacks one of its fields raises, naming it" do
    assert_raise KeyError, ~s(field "n" not found), fn -> Rec.from_field_map(%{}) end
  end

  test "a %Type{} with no model hands the functions the field map itself" do
    suite = %{
      "raw" => %Type{
        model: nil,
        formats: %{"binary" => {fn fm -> Map.fetch!(fm, "s") end, fn d -> %{"s" => d} end}}
      }
    }

    {ser, deser} = WorkerLib.resolve_registered(suite, "raw", "binary")
    assert ser.(%{"s" => "through"}) == "through"
    assert deser.("back") == %{"s" => "back"}
  end

  # ── the "*" wildcard, which backs the single-type WorkerLib.run/2 ────────

  test "the * wildcard still matches any (type, format)" do
    suite = %{"*" => %{"*" => {fn _ -> "w" end, fn _ -> %{} end}}}
    assert {_, _} = WorkerLib.resolve_registered(suite, "anything", "anyhow")
  end

  # An option travels as the sum none | some(T) and an enum as {arm: null}; the
  # bare forms fail.
  test "options and enums travel tagged" do
    schema =
      WorkerLib.parse_schema_fields([
        %{"name" => "o", "type" => "optional<uint64>"},
        %{"name" => "e", "type" => "enum<red,green>"}
      ])

    for wire <- [%{"o" => %{"some" => "5"}, "e" => %{"green" => nil}}, %{"o" => %{"none" => nil}, "e" => %{"red" => nil}}] do
      assert wire |> WorkerLib.decode_field_map(schema) |> WorkerLib.encode_field_map(schema) == wire
    end

    for bad <- [
          %{"o" => "5", "e" => %{"red" => nil}},
          %{"o" => nil, "e" => %{"red" => nil}},
          %{"o" => %{"maybe" => "5"}, "e" => %{"red" => nil}},
          %{"o" => %{"none" => nil}, "e" => "red"},
          %{"o" => %{"none" => nil}, "e" => %{"blue" => nil}}
        ] do
      assert_raise ArgumentError, fn -> WorkerLib.decode_field_map(bad, schema) end
    end
  end

  # A sum under test travels bare: functions with no model take the %Variant{}.
  test "a sum under test decodes to a Variant" do
    schema =
      WorkerLib.parse_schema_node(
        %{
          "type" => "sum<empty, circle: uint32>",
          "variants" => [%{"name" => "empty"}, %{"name" => "circle", "payload" => %{"name" => "circle", "type" => "uint32"}}]
        },
        ""
      )

    v = WorkerLib.decode_value(schema, %{"circle" => 9})
    assert %WorkerLib.Variant{tag: "circle", value: 9} = v
    assert WorkerLib.encode_value(schema, v) == %{"circle" => 9}
  end

  # The vectors of kinds only some libraries implement: each whose kinds this one
  # implements round-trips.
  test "the partial vectors round-trip" do
    path = Path.join([__DIR__, "..", "..", "vectors", "partial", "vectors.json"])

    # A BEAM float is never NaN or infinite, so those vectors cannot decode.
    beam_unrepresentable = ["half/specials"]

    ran =
      for v <- path |> File.read!() |> Jason.decode!(),
          v["name"] not in beam_unrepresentable,
          schema = WorkerLib.parse_schema_node(v["schema"], ""),
          WorkerLib.unsupported_kinds(schema) == [] do
        WorkerLib.set_definitions(v["definitions"] || %{})
        assert WorkerLib.encode_value(schema, WorkerLib.decode_value(schema, v["data"])) == v["data"], v["name"]
      end

    assert ran != [], "int and bits are implemented, so their vectors run"
  end
end
