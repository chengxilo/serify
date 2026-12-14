# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule WorkerLib do
  @moduledoc """
  WorkerLib - Elixir implementation of the cross-language serialization test framework.

  FieldMap is a plain Elixir map with string keys.
  Struct fields are nested maps. list<struct> fields are lists of maps.

  ## Worker setup

  Build the worker as an escript:

      escript: [main_module: MyWorker]
  """

  # The protocol revision this library speaks. The runner requires an exact
  # match and refuses to start a worker reporting anything else.
  @protocol_version 3

  # A BEAM float is always finite: arithmetic that would yield NaN or ±Inf
  # raises, and `<<f::float>>` will not match their bit patterns.
  @domains %{"float16" => "[finite]", "bfloat16" => "[finite]", "float32" => "[finite]", "float64" => "[finite]"}

  defmodule Variant do
    @moduledoc """
    One arm of a sum: a tag and its decoded payload (nil for a unit variant).
    A sum field holds a `%Variant{}`.
    """
    defstruct [:tag, value: nil]
  end

  defmodule Some do
    @moduledoc """
    The present value of an option whose element is itself an option, so that
    some(none) stays apart from none: an option<option<T>> holds nil,
    `%Some{value: nil}` or `%Some{value: x}`. Every other option holds its value
    bare.
    """
    @enforce_keys [:value]
    defstruct [:value]
  end

  defmodule Type do
    @moduledoc """
    One data type: a model, and the formats whose functions speak it.

    `model` is the module the format functions take and return — anything with
    `from_field_map/1` and `to_field_map/1`, which `use WorkerLib.Serify.Model`
    generates. serify converts on either side, so the field map never reaches
    the worker:

        %Type{model: LedgerEntry, formats: %{
          "binary" => {&LedgerEntry.marshal/1, &LedgerEntry.unmarshal/1}}}

    `model: nil` is the other path, for a type with no natural struct (the
    audit fixtures mutate a field map on purpose): the functions then take and
    return the field map itself.
    """
    defstruct [:model, formats: %{}]
  end

  @doc """
  Single-type worker: handles whatever type/format the runner asks for.
  """
  def run(serialize_fn, deserialize_fn) do
    run_suite(%{"*" => %{"*" => {serialize_fn, deserialize_fn}}})
  end

  @doc """
  Multi-type worker. `suite` maps a type name to a `%WorkerLib.Type{}` — which
  carries the model its format functions speak — or to the older format name ->
  `{serialize, deserialize}` map, which still works and is what a type with no
  natural struct wants. A (type, format) that is not registered is reported to
  the runner as SKIPPED rather than failing the run.
  """
  def run_suite(suite) do
    Process.put(:serify_runner, connect_to_runner())
    loop(suite, nil, nil, nil, false, "")
  end

  @doc """
  Look one (type, format) up across both registration spellings, returning the
  field-map-level `{serialize, deserialize}` the run loop calls, or nil. `"*"`
  matches any type/format and backs the single-type `run/2` above.

  Public, and separate from the run loop, so it can be tested without a runner: an
  unresolved (type, format) is reported SKIPPED, so a registration shape this
  silently fails to understand produces a *green* conformance run made entirely
  of SKIPs — indistinguishable from a worker that honestly does not implement
  the type. In Elixir that is not a hypothetical: a struct *is* a map, so the
  `%Type{}` clause below has to come before the `is_map` one or every
  model-registered type falls through it into a `Map.get(%Type{}, "binary")`
  that answers nil.
  """
  def resolve_registered(suite, type, format) do
    case Map.get(suite, type) || Map.get(suite, "*") do
      %Type{} = t -> resolve_type(t, format)
      formats when is_map(formats) -> Map.get(formats, format) || Map.get(formats, "*")
      _ -> nil
    end
  end

  defp resolve_type(%Type{model: nil, formats: formats}, format) do
    Map.get(formats, format) || Map.get(formats, "*")
  end

  defp resolve_type(%Type{model: model, formats: formats}, format) do
    case Map.get(formats, format) || Map.get(formats, "*") do
      {ser, deser} ->
        {
          fn
            fm when is_map(fm) and not is_struct(fm) -> fm |> model.from_field_map() |> ser.()
            other ->
              raise ArgumentError,
                    "model #{inspect(model)} is a record, but the type under test is not one " <>
                      "(#{inspect(other)}): register it with no model, its functions taking the value itself"
          end,
          fn data -> data |> deser.() |> model.to_field_map() end
        }

      _ ->
        nil
    end
  end

  @addr_env "SERIFY_ADDR"
  @token_env "SERIFY_TOKEN"

  # The protocol has a stream of its own because anything the worker prints to
  # stdout would corrupt it there.
  defp connect_to_runner do
    addr = System.get_env(@addr_env)
    token = System.get_env(@token_env)

    if addr in [nil, ""] or token in [nil, ""] do
      raise "#{@addr_env} and #{@token_env} are not set: a worker runs under the serify runner, which sets them"
    end

    [_, host, port] = Regex.run(~r/^(.*):(\d+)$/, addr)

    # nodelay: one small message per round trip, and Nagle's algorithm would
    # hold each behind the ACK of the last.
    case :gen_tcp.connect(String.to_charlist(host), String.to_integer(port),
           [:binary, packet: :raw, active: false, nodelay: true]) do
      {:ok, socket} ->
        :ok = :gen_tcp.send(socket, [token, "\n"])
        socket

      {:error, reason} ->
        raise "connect to the runner at #{addr}: #{inspect(reason)}"
    end
  end

  # Raw packets, split here: :gen_tcp's line mode truncates a line longer than
  # its receive buffer.
  defp read_line(buffer) do
    case :binary.split(buffer, "\n") do
      [line, rest] ->
        {line, rest}

      [_] ->
        case :gen_tcp.recv(Process.get(:serify_runner), 0) do
          {:ok, data} -> read_line(buffer <> data)
          {:error, :closed} -> :eof
          {:error, reason} -> raise "read a request from the runner: #{inspect(reason)}"
        end
    end
  end

  defp loop(suite, ser, deser, schema, audit_enabled, buffer) do
    case read_line(buffer) do
      :eof -> :ok
      {line, buffer} ->
        line = String.trim(line)

        {ser, deser, schema, audit_enabled} =
          if line == "" do
            {ser, deser, schema, audit_enabled}
          else
            case Jason.decode(line) do
              {:ok, %{"op" => "ping"}} ->
                emit(%{"op" => "ping", "status" => "OK", "protocol_version" => @protocol_version, "domains" => @domains})
                {ser, deser, schema, audit_enabled}

              {:ok, %{"op" => "bind"} = msg} ->
                handle_bind(suite, msg)

              {:ok, msg} ->
                {schema, audit_enabled} = handle(msg, schema, ser, deser, audit_enabled)
                {ser, deser, schema, audit_enabled}

              {:error, error} ->
                # Answered rather than dropped: the runner would otherwise wait
                # out its timeout.
                emit(%{"op" => "", "status" => "ERROR",
                       "error" => "malformed request: #{Exception.message(error)}"})
                {ser, deser, schema, audit_enabled}
            end
          end

        loop(suite, ser, deser, schema, audit_enabled, buffer)
    end
  end

  defp handle_bind(suite, msg) do
    schema = parse_schema_node(Map.fetch!(msg, "schema"), "")
    set_definitions(Map.get(msg, "definitions") || %{})
    audit_enabled = Map.get(msg, "audit", false)

    pair = resolve_registered(suite, Map.get(msg, "type", ""), Map.get(msg, "format", ""))

    case {pair, unsupported_kinds(schema)} do
      {{ser, deser}, []} ->
        emit(%{"op" => "bind", "status" => "OK"})
        {ser, deser, schema, audit_enabled}

      {{_, _}, kinds} ->
        emit(%{"op" => "bind", "status" => "UNSUPPORTED", "kinds" => kinds})
        {nil, nil, schema, audit_enabled}

      _ ->
        emit(%{"op" => "bind", "status" => "SKIPPED"})
        {nil, nil, schema, audit_enabled}
    end
  end

  # Audit helpers, private as in every other binding. Nothing here mutates:
  # BEAM binaries are immutable.

  # Compares two maps and returns the keys whose values differ.
  # `after` is a reserved word in Elixir and cannot be a parameter name.
  defp dict_diffs(before, after_fm) do
    keys = MapSet.new(Map.keys(before)) |> MapSet.union(MapSet.new(Map.keys(after_fm)))
    keys |> Enum.filter(fn k ->
      Map.get(before, k) != Map.get(after_fm, k)
    end) |> Enum.sort()
  end

  # Names, in a finding, a value under test that is not a record: with no fields
  # to name, the finding is about the whole value.
  @root_finding "(root)"

  # The encoded value under test as the map the audit diffs: a record's fields,
  # or any other value as a single entry.
  defp audit_view(%{type: "struct"} = schema, root), do: encode_value(schema, root)
  defp audit_view(schema, root), do: %{@root_finding => encode_value(schema, root)}

  # Reports which field-map entries alias the input buffer — always none on the
  # BEAM: a binary is immutable, so there is nothing to flip and nothing that
  # could alias it.
  defp detect_zero_copy(_fm, _buf), do: []

  defp handle(%{"op" => "serialize", "id" => id, "data" => data}, schema, ser, _deser, audit_enabled) do
    result =
      try do
        fm = decode_value(schema, data)

        before = if audit_enabled, do: audit_view(schema, fm), else: nil

        bytes = ser.(fm)
        hex = Base.encode16(bytes, case: :lower)

        audit = if audit_enabled do
          a = %{}

          # Mutation: compare before/after
          after_map = audit_view(schema, fm)
          diffs = dict_diffs(before, after_map)
          a = if diffs != [], do: Map.put(a, "mutations", diffs), else: a

          # Output zero-copy is not detectable (or possible) on the BEAM:
          # binaries are immutable, so the output cannot mutably alias model
          # fields and there is no in-place flip to observe.

          # Stability: serialize again
          a = try do
            ser.(fm)
          rescue
            e -> Map.merge(a, %{"stable" => false, "stable_error" => Exception.message(e)})
          else
            bytes2 ->
              if hex != Base.encode16(bytes2, case: :lower), do: Map.put(a, "stable", false), else: a
          end

          a
        else
          nil
        end

        {:ok, hex, audit}
      rescue
        e -> {:error, Exception.message(e)}
      end
    case result do
      {:ok, hex, audit} ->
        resp = %{"id" => id, "op" => "serialize", "status" => "OK", "hex" => hex}
        resp = if audit != nil and map_size(audit) > 0, do: Map.put(resp, "audit", audit), else: resp
        emit(resp)
      {:error, e} -> emit(%{"id" => id, "op" => "serialize", "status" => "ERROR", "error" => e})
    end
    {schema, audit_enabled}
  end

  defp handle(%{"op" => "deserialize", "id" => id, "hex" => hex}, schema, _ser, deser, audit_enabled) do
    result =
      try do
        bytes = Base.decode16!(hex, case: :mixed)
        buf_snapshot = if audit_enabled, do: bytes, else: nil

        fm = deser.(bytes)
        data = encode_value(schema, fm)

        audit = if audit_enabled do
          a = %{}

          # Input-buffer mutation
          a = if buf_snapshot != bytes do
            Map.put(a, "input_mutated", true)
          else
            a
          end

          # Deser-stability (binaries are immutable — no clone needed)
          a = try do
            deser.(buf_snapshot)
          rescue
            e -> Map.merge(a, %{"deser_stable" => false, "deser_stable_error" => Exception.message(e)})
          else
            fm2 ->
              if encode_value(schema, fm2) == data, do: a, else: Map.put(a, "deser_stable", false)
          end

          # Zero-copy
          zc = detect_zero_copy(fm, bytes)
          if zc != [], do: Map.put(a, "zero_copy_fields", zc), else: a
        else
          nil
        end

        {:ok, data, audit}
      rescue
        e -> {:error, Exception.message(e)}
      end
    case result do
      {:ok, d, audit} ->
        resp = %{"id" => id, "op" => "deserialize", "status" => "OK", "data" => d}
        resp = if audit != nil and map_size(audit) > 0, do: Map.put(resp, "audit", audit), else: resp
        emit(resp)
      {:error, e} -> emit(%{"id" => id, "op" => "deserialize", "status" => "ERROR", "error" => e})
    end
    {schema, audit_enabled}
  end

  defp handle(%{"op" => "exit"}, _schema, _ser, _deser, _audit), do: System.halt(0)
  defp handle(msg, schema, _ser, _deser, audit_enabled) do
    op = Map.get(msg, "op", "")
    emit(%{"id" => Map.get(msg, "id", ""), "op" => op, "status" => "ERROR",
           "error" => "unknown op #{inspect(op)}"})
    {schema, audit_enabled}
  end

  @doc false
  def parse_schema_fields(raw_fields) do
    Enum.map(raw_fields, fn f -> parse_schema_node(f, f["name"]) end)
  end

  @doc """
  Parses one schema node: a named field, or, named "", the type under test.
  """
  def parse_schema_node(f, name) do
    %{
      name:     name,
      type:     Map.fetch!(f, "type"),
      fields:   parse_schema_fields(Map.get(f, "fields", [])),
      variants: parse_schema_variants(Map.get(f, "variants", [])),
      tags:     Map.get(f, "tags", %{}),
      key:      if(f["key"], do: parse_schema_node(f["key"], "k"))
    }
  end

  # Every kind this library implements: the names a schema type string starts with.
  @kinds MapSet.new(~w(uint8 uint16 uint32 uint64 uint128 int8 int16 int32 int64 int128
                       float32 float64 bool string bytes struct optional list array map enum sum
                       int bits float16 bfloat16 set bag omap ref))

  @doc """
  Every kind in the schema this library does not implement, sorted. An unknown
  kind's parameters are not looked into, since nothing here knows their shape.
  """
  def unsupported_kinds(schema) do
    schema |> field_kinds() |> Enum.reject(&MapSet.member?(@kinds, &1)) |> Enum.uniq() |> Enum.sort()
  end

  defp field_kinds(sf) do
    payloads = for %{payload: p} when p != nil <- sf.variants, do: p
    keys = if sf[:key], do: [sf.key], else: []
    type_kinds(sf.type) ++ Enum.flat_map(sf.fields ++ payloads ++ keys, &field_kinds/1)
  end

  defp type_kinds(type) do
    {base, params} =
      case String.split(type, "<", parts: 2) do
        [base] -> {base, []}
        [base, rest] -> {base, split_top_level(String.replace_suffix(rest, ">", ""))}
      end

    cond do
      not MapSet.member?(@kinds, base) -> [base]
      base in ["enum", "sum", "ref"] -> []
      base == "array" -> params |> Enum.take(1) |> Enum.flat_map(&type_kinds(String.trim(&1)))
      true -> Enum.flat_map(params, &type_kinds(String.trim(&1)))
    end
  end

  # Splits on every comma not nested inside <> or [].
  defp split_top_level(s) do
    {parts, current, _depth} =
      s
      |> String.graphemes()
      |> Enum.reduce({[], "", 0}, fn
        c, {parts, cur, d} when c in ["<", "["] -> {parts, cur <> c, d + 1}
        c, {parts, cur, d} when c in [">", "]"] -> {parts, cur <> c, d - 1}
        ",", {parts, cur, 0} -> {[cur | parts], "", 0}
        c, {parts, cur, d} -> {parts, cur <> c, d}
      end)

    Enum.reverse([current | parts])
  end

  # One arm of a sum: a tag and its payload schema (nil for a unit variant).
  defp parse_schema_variants(raw_variants) do
    Enum.map(raw_variants || [], fn v ->
      payload =
        case v["payload"] do
          nil -> nil
          p -> parse_schema_node(p, p["name"])
        end

      %{name: v["name"], payload: payload}
    end)
  end

  defp find_schema_variant(sf, tag) do
    case Enum.find(Map.get(sf, :variants, []), &(&1.name == tag)) do
      nil -> raise ArgumentError, ~s(unknown variant "#{tag}")
      sv  -> sv
    end
  end

  # The one-key object a sum, an option or an enum travels as.
  defp single_tag(v) when is_map(v) and map_size(v) == 1, do: v |> Map.to_list() |> hd()
  defp single_tag(v), do: raise(ArgumentError, "expected a one-key object, got #{inspect(v)}")

  @doc """
  Decodes the "data" of a request, a value of the type under test: a field map
  for a record, a %Variant{} for a sum, the arm's name for an enum.
  """
  def decode_value(root, data), do: decode_field(root, data)

  @doc "The inverse of `decode_value/2`."
  def encode_value(root, v), do: encode_field(root, v)

  def decode_field_map(data, schema) do
    names = MapSet.new(schema, & &1.name)
    if k = Enum.find(Map.keys(data), &(&1 not in names)) do
      raise KeyError, message: "field #{inspect(k)} is not in the schema"
    end
    Enum.reduce(schema, %{}, fn sf, acc ->
      case Map.fetch(data, sf.name) do
        {:ok, v} -> Map.put(acc, sf.name, decode_field(sf, v))
        :error   -> raise KeyError, message: "field #{inspect(sf.name)} is missing from the data"
      end
    end)
  end

  @doc """
  Makes `defs`, the bind message's definitions, what each ref<Name> resolves
  against. The run loop binds one schema at a time, in one process, so only the
  bound schema's definitions are ever in use.
  """
  def set_definitions(defs) do
    Process.put(:serify_definitions, Map.new(defs, fn {k, v} -> {k, parse_schema_node(v, "")} end))
  end

  # A node whose type is ref<Name> stands for the definition Name, under its own
  # name.
  defp resolve_ref(%{type: "ref<" <> rest} = sf) do
    name = String.replace_suffix(rest, ">", "")

    case Map.fetch(Process.get(:serify_definitions, %{}), name) do
      {:ok, def} -> %{def | name: Map.get(sf, :name)}
      :error -> raise ArgumentError, "ref<#{name}> refers to a definition the bind message does not hold"
    end
  end

  defp decode_field(%{type: "ref<" <> _} = sf, v), do: decode_field(resolve_ref(sf), v)
  # An omap, or a map whose key no JSON object can carry, travels as [key,
  # value] entries and is held as a list of {key, value} tuples, in order.
  defp decode_field(%{key: key_sf} = sf, v) when not is_nil(key_sf) do
    val_sf = entry_value_schema(sf)

    Enum.map(v, fn
      [k, x] -> {decode_field(key_sf, k), decode_field(val_sf, x)}
      other -> raise ArgumentError, "an entry is a [key, value] pair, got #{inspect(other)}"
    end)
  end
  # Held as the list it travels as; the order is the runner's to ignore.
  defp decode_field(%{type: "set<" <> rest} = sf, v), do: decode_field(%{sf | type: "list<" <> rest}, v)
  defp decode_field(%{type: "bag<" <> rest} = sf, v), do: decode_field(%{sf | type: "list<" <> rest}, v)
  defp decode_field(%{type: "uint8"},  v), do: trunc(v)
  defp decode_field(%{type: "uint16"}, v), do: trunc(v)
  defp decode_field(%{type: "uint32"}, v), do: trunc(v)
  defp decode_field(%{type: t}, v) when t in ["uint64", "uint128"], do: String.to_integer(v)
  defp decode_field(%{type: "int8"},  v), do: trunc(v)
  defp decode_field(%{type: "int16"}, v), do: trunc(v)
  defp decode_field(%{type: "int32"}, v), do: trunc(v)
  defp decode_field(%{type: t}, v) when t in ["int64", "int128"], do: String.to_integer(v)
  defp decode_field(%{type: "float32"}, v) do
    <<f::little-float-32>> = Base.decode16!(v, case: :mixed)
    f
  end
  # float16 natively; bfloat16 as the float32 whose top 16 bits it is.
  defp decode_field(%{type: "float16"}, v) do
    <<f::float-little-16>> = half_bytes(v)
    f
  end
  defp decode_field(%{type: "bfloat16"}, v) do
    <<f::float-little-32>> = <<0, 0>> <> half_bytes(v)
    f
  end
  defp decode_field(%{type: "float64"}, v) do
    <<d::little-float-64>> = Base.decode16!(v, case: :mixed)
    d
  end
  defp decode_field(%{type: "bool"},   v), do: v
  defp decode_field(%{type: "string"}, v), do: v
  defp decode_field(%{type: "bytes"},  v), do: Base.decode16!(v, case: :mixed)
  # int: a decimal string of any size, held as a BEAM integer.
  defp decode_field(%{type: "int"}, v) do
    if is_binary(v) and Regex.match?(~r/\A-?[0-9]+\z/, v),
      do: String.to_integer(v),
      else: raise(ArgumentError, "int must be a decimal string, got #{inspect(v)}")
  end
  # bits: a string of 0 and 1, held as the list of booleans a list<bool> is.
  defp decode_field(%{type: "bits"}, v) do
    if is_binary(v) and Regex.match?(~r/\A[01]*\z/, v),
      do: for(<<c <- v>>, do: c == ?1),
      else: raise(ArgumentError, "bits must be a string of 0 and 1, got #{inspect(v)}")
  end
  defp decode_field(%{type: "struct", fields: nested_schema}, v) do
    decode_field_map(v, nested_schema)
  end
  defp decode_field(%{type: "list<string>"}, v), do: v
  defp decode_field(%{type: "optional<" <> rest} = sf, v) do
    case single_tag(v) do
      {"none", nil} -> nil
      {"none", p} -> raise ArgumentError, "option none carries #{inspect(p)}, not null"
      {"some", p} ->
        case String.replace_suffix(rest, ">", "") do
          "optional<" <> _ = inner -> %Some{value: decode_field(%{sf | type: inner}, p)}
          inner -> decode_field(%{sf | type: inner}, p)
        end
      {tag, _} -> raise ArgumentError, ~s(an option is none or some, not "#{tag}")
    end
  end
  # An array<T,N> is a list whose length the schema fixes, so it shares the
  # list clause outright and adds only the length check.
  defp decode_field(%{type: "array<" <> rest} = sf, v) do
    {elem, n} = split_array(rest)
    out = decode_field(%{sf | type: "list<#{elem}>"}, v)

    if length(out) != n do
      raise ArgumentError, "array: expected #{n} elements, got #{length(out)}"
    end

    out
  end
  defp decode_field(%{type: "list<struct>", fields: nested_schema}, v) do
    Enum.map(v, fn item -> decode_field_map(item, nested_schema) end)
  end
  defp decode_field(%{type: "list<" <> rest}, v) do
    inner = String.trim_trailing(rest, ">")
    Enum.map(v, fn item -> decode_field(%{type: inner, fields: []}, item) end)
  end
  # enum<a,b,c>: {arm: null}, like a sum's unit arm, held as the arm's name.
  defp decode_field(%{type: "enum<" <> rest}, v) do
    arms = rest |> String.replace_suffix(">", "") |> String.split(",") |> Enum.map(&String.trim/1)

    case single_tag(v) do
      {arm, nil} ->
        if arm in arms, do: arm, else: raise(ArgumentError, ~s("#{arm}" is not an arm of enum<#{rest}))

      {arm, p} ->
        raise ArgumentError, ~s(enum arm "#{arm}" carries #{inspect(p)}, not null)
    end
  end

  # sum<a, b: T>: {tag: payload} on the wire (payload null for a unit variant);
  # the payload is decoded through the variant's own schema.
  defp decode_field(%{type: "sum<" <> _rest} = sf, v) do
    {tag, payload} = single_tag(v)

    case {find_schema_variant(sf, tag).payload, payload} do
      {nil, nil} -> %Variant{tag: tag}
      {nil, p} -> raise ArgumentError, ~s(variant "#{tag}" carries nothing, got #{inspect(p)})
      {psf, p} -> %Variant{tag: tag, value: decode_field(psf, p)}
    end
  end

  # Every value goes through decode_field, so a map supports exactly the value
  # types a bare field does.
  defp decode_field(%{type: "map<" <> rest} = sf, v) do
    {_key_type, val_type} = split_map_types("map<#{rest}")
    val_sf = %{type: val_type, fields: Map.get(sf, :fields, []), variants: []}
    Map.new(v, fn {k, item} -> {k, decode_field(val_sf, item)} end)
  end
  defp decode_field(_sf, v), do: v

  # Split the inside of "array<T,N>" into its element type and length.
  defp split_array(rest) do
    inner = String.trim_trailing(rest, ">")
    {elem, count} = inner |> String.split(",") |> Enum.split(-1)
    {elem |> Enum.join(",") |> String.trim(), count |> hd() |> String.trim() |> String.to_integer()}
  end

  defp entry_value_schema(sf) do
    {_key_type, val_type} = split_map_types(sf.type)
    %{type: val_type, fields: sf.fields, variants: [], key: nil}
  end

  defp split_map_types(typ) do
    [_base, rest] = String.split(typ, "<", parts: 2)
    inner = String.replace_suffix(rest, ">", "")
    {key_type, val_type} = split_on_comma(inner, 0, 0)
    {String.trim(key_type), String.trim(val_type)}
  end

  defp split_on_comma(s, _depth, idx) when idx >= byte_size(s), do: {s, ""}
  defp split_on_comma(s, depth, idx) do
    case String.at(s, idx) do
      ch when ch in ["<", "["] -> split_on_comma(s, depth + 1, idx + 1)
      ch when ch in [">", "]"] -> split_on_comma(s, depth - 1, idx + 1)
      "," when depth == 0 ->
        {String.slice(s, 0, idx), String.slice(s, idx + 1, byte_size(s) - idx - 1)}
      _ -> split_on_comma(s, depth, idx + 1)
    end
  end

  defp half_bytes(v) do
    case Base.decode16!(v, case: :mixed) do
      <<_::binary-size(2)>> = b -> b
      _ -> raise ArgumentError, "expected 2 bytes of hex, got #{inspect(v)}"
    end
  end

  # v rounded to a bfloat16, ties to even: a bfloat16 is a float32's top 16
  # bits. A BEAM float is never a NaN, so no NaN arrives here.
  defp bfloat16_bits(v) do
    <<bits::little-32>> = <<v::float-little-32>>
    Bitwise.bsr(bits + 0x7FFF + Bitwise.band(Bitwise.bsr(bits, 16), 1), 16) |> Bitwise.band(0xFFFF)
  end

  def encode_field_map(fm, schema) do
    Enum.reduce(schema, %{}, fn sf, acc ->
      case Map.fetch(fm, sf.name) do
        {:ok, v} -> Map.put(acc, sf.name, encode_field(sf, v))
        :error   -> raise KeyError, message: "field #{inspect(sf.name)} is not set"
      end
    end)
  end

  defp encode_field(%{type: "ref<" <> _} = sf, v), do: encode_field(resolve_ref(sf), v)
  defp encode_field(%{key: key_sf} = sf, v) when not is_nil(key_sf) do
    val_sf = entry_value_schema(sf)
    Enum.map(v, fn {k, x} -> [encode_field(key_sf, k), encode_field(val_sf, x)] end)
  end
  defp encode_field(%{type: "set<" <> rest} = sf, v), do: encode_field(%{sf | type: "list<" <> rest}, v)
  defp encode_field(%{type: "bag<" <> rest} = sf, v), do: encode_field(%{sf | type: "list<" <> rest}, v)
  defp encode_field(%{type: t}, v) when t in ["uint8","uint16","uint32","int8","int16","int32"], do: v
  defp encode_field(%{type: t}, v) when t in ["uint64","uint128","int64","int128"], do: Integer.to_string(v)
  # The wire format is the IEEE bits as little-endian hex; encode the packed
  # little-endian binary directly (re-packing the bits big-endian reverses it).
  defp encode_field(%{type: "float32"}, v), do: Base.encode16(<<v::little-float-32>>, case: :lower)
  defp encode_field(%{type: "float64"}, v), do: Base.encode16(<<v::little-float-64>>, case: :lower)
  defp encode_field(%{type: "float16"}, v), do: Base.encode16(<<v::little-float-16>>, case: :lower)
  defp encode_field(%{type: "bfloat16"}, v), do: Base.encode16(<<bfloat16_bits(v)::little-16>>, case: :lower)
  defp encode_field(%{type: "bool"},   v), do: v
  defp encode_field(%{type: "string"}, v), do: v
  defp encode_field(%{type: "bytes"},  v), do: Base.encode16(v, case: :lower)
  defp encode_field(%{type: "int"},    v), do: Integer.to_string(v)
  defp encode_field(%{type: "bits"},   v), do: for(b <- v, into: "", do: if(b, do: "1", else: "0"))
  defp encode_field(%{type: "struct", fields: nested_schema}, v) do
    encode_field_map(v, nested_schema)
  end
  defp encode_field(%{type: "list<string>"}, v), do: v
  defp encode_field(%{type: "optional<" <> _rest}, nil), do: %{"none" => nil}
  defp encode_field(%{type: "optional<" <> rest} = sf, v) do
    case {String.replace_suffix(rest, ">", ""), v} do
      {"optional<" <> _ = inner, %Some{value: x}} -> %{"some" => encode_field(%{sf | type: inner}, x)}
      {"optional<" <> _, other} -> raise ArgumentError, "expected a %Some{} for a nested option, got #{inspect(other)}"
      {inner, _} -> %{"some" => encode_field(%{sf | type: inner}, v)}
    end
  end
  defp encode_field(%{type: "array<" <> rest} = sf, v) do
    {elem, _n} = split_array(rest)
    encode_field(%{sf | type: "list<#{elem}>"}, v)
  end
  defp encode_field(%{type: "list<struct>", fields: nested_schema}, v) do
    Enum.map(v, fn item -> encode_field_map(item, nested_schema) end)
  end
  defp encode_field(%{type: "list<" <> rest}, v) do
    inner = String.trim_trailing(rest, ">")
    Enum.map(v, fn item -> encode_field(%{type: inner, fields: []}, item) end)
  end
  defp encode_field(%{type: "enum<" <> _rest}, v), do: %{v => nil}

  # Inverse of the sum decode clause: a %Variant{} becomes {tag: payload}.
  defp encode_field(%{type: "sum<" <> _rest} = sf, %Variant{} = var) do
    case find_schema_variant(sf, var.tag).payload do
      nil -> %{var.tag => nil}
      psf -> %{var.tag => encode_field(psf, var.value)}
    end
  end

  defp encode_field(%{type: "map<" <> rest} = sf, v) do
    {_key_type, val_type} = split_map_types("map<#{rest}")
    val_sf = %{type: val_type, fields: Map.get(sf, :fields, []), variants: []}
    v |> Enum.sort_by(fn {k, _} -> k end) |> Map.new(fn {k, item} -> {k, encode_field(val_sf, item)} end)
  end
  defp encode_field(_sf, v), do: v

  defp emit(obj) do
    :ok = :gen_tcp.send(Process.get(:serify_runner), [Jason.encode!(obj), "\n"])
  end

end

defmodule WorkerLib.Serify.Model do
  @moduledoc """
  Ecto-style schema for Serify models.

  Usage:
      defmodule MyApp.User do
        use WorkerLib.Serify.Model

        serify_field :user_id, :u64
        serify_field :name,    :string
        serify_field :email,   :string, key: "email_addr"
        serify_field :address, :struct, module: Address
        serify_field :labels,  :map, of: :string
        serify_field :scores,  :map, of: {:struct, GameScore}
      end

  This generates:
    - to_field_map/1  (struct → map)
    - from_field_map/1  (map → struct)
  """

  defmacro __using__(_opts) do
    quote do
      import unquote(__MODULE__), only: :macros
      Module.register_attribute(__MODULE__, :serify_fields, accumulate: true)
      @before_compile unquote(__MODULE__)
    end
  end

  # Must return the generated AST directly. Wrapping the call in `quote` would
  # merely evaluate it inside the user's module body and throw the AST away,
  # defining nothing.
  defmacro __before_compile__(env) do
    env.module
    |> Module.get_attribute(:serify_fields)
    |> Enum.reverse()
    |> def_serify_functions(env.module)
  end

  defmacro serify_field(name, type, opts \\ []) do
    quote do
      @serify_fields {unquote(name), unquote(type), unquote(opts)}
    end
  end

  # Generate to_field_map / from_field_map at compile time.
  def def_serify_functions(fields, _mod) do
    to_clauses =
      for {name, type, opts} <- fields do
        key = Keyword.get(opts, :key, to_string(name))
        to_clause(name, type, key, opts)
      end

    from_clauses =
      for {name, type, opts} <- fields do
        key = Keyword.get(opts, :key, to_string(name))
        from_clause(name, type, key, opts)
      end

    quote do
      def to_field_map(struct) do
        fm = %{}
        unquote_splicing(to_clauses)
        fm
      end

      def from_field_map(fm) do
        struct = %__MODULE__{}
        unquote_splicing(from_clauses)
        struct
      end
    end
  end

  defp to_clause(name, :u8, key, _opts),     do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :u16, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :u32, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :u64, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :i8, key, _opts),     do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :i16, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :i32, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :i64, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :u128, key, _opts),   do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :i128, key, _opts),   do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :int, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :bits, key, _opts),   do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :f32, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :f64, key, _opts),    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :bool, key, _opts),   do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :string, key, _opts), do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, :bytes, key, _opts),  do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, {:list, :struct}, key, opts) do
    mod = Keyword.get(opts, :module)
    quote do
      fm = Map.put(fm, unquote(key),
        Enum.map(struct.unquote(name), &unquote(mod).to_field_map/1))
    end
  end
  # Every other element type: the FieldMap carries the list as-is and the schema
  # decides the element's wire form, so one clause covers all of them.
  defp to_clause(name, {:list, _elem}, key, _opts),
    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  # An array<T,N> is carried exactly as the list<T> it is.
  defp to_clause(name, {:array, _elem}, key, _opts),
    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, {:optional, :string}, key, _opts),
    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  # Every other optional<T>: the FieldMap carries nil or the bare value, exactly
  # as it does for a string, so one clause covers all of them.
  defp to_clause(name, {:optional, elem}, key, _opts) when elem != :struct,
    do: quote(do: fm = Map.put(fm, unquote(key), struct.unquote(name)))
  defp to_clause(name, {:optional, :struct}, key, opts) do
    mod = Keyword.get(opts, :module)

    quote do
      # The `if` needs parentheses: as a bare nested call inside Map.put/3 it is
      # ambiguous and Elixir rejects it.
      fm =
        Map.put(
          fm,
          unquote(key),
          if(struct.unquote(name), do: unquote(mod).to_field_map(struct.unquote(name)))
        )
    end
  end
  defp to_clause(name, :struct, key, opts) do
    mod = Keyword.get(opts, :module)
    quote do
      fm = Map.put(fm, unquote(key), unquote(mod).to_field_map(struct.unquote(name)))
    end
  end
  defp to_clause(name, :sum, key, _opts) do
    quote do
      fm = Map.put(fm, unquote(key), WorkerLib.Serify.Model.variant_of(struct.unquote(name)))
    end
  end
  defp to_clause(name, :map, key, opts) do
    of = Keyword.get(opts, :of, :string)
    case of do
      {:struct, mod} ->
        quote do
          fm = Map.put(fm, unquote(key),
            Map.new(struct.unquote(name), fn {k, v} ->
              {k, unquote(mod).to_field_map(v)}
            end))
        end
      _ ->
        quote do
          fm = Map.put(fm, unquote(key), struct.unquote(name))
        end
    end
  end

  # sum: a tagged tuple is already a tagged union
  #
  # Elixir has no sum type to declare, and needs none — `{:sms, "hi"}` *is* a tag
  # and a payload, and `:silent` on its own is a unit variant. So `serify_field(
  # :channel, :sum)` is the whole binding: no arm list, no converter, no
  # registration. The arity rule every other serify binding spells out falls out
  # of the shape:
  #
  #     :silent               -> a unit variant, no payload
  #     {:sms, "hi"}          -> that value is the payload
  #     {:invoice, %{...}}    -> a map payload is the struct holding N fields

  @doc false
  def variant_of(nil), do: raise(ArgumentError, "sum field is unset")
  def variant_of(tag) when is_atom(tag), do: %WorkerLib.Variant{tag: Atom.to_string(tag), value: nil}
  def variant_of({tag, value}) when is_atom(tag),
    do: %WorkerLib.Variant{tag: Atom.to_string(tag), value: value}

  def variant_of(other) do
    raise ArgumentError,
          "a sum must be an atom (unit variant) or a {tag, payload} tuple, got #{inspect(other)}"
  end

  @doc false
  def field!(fm, key) do
    case Map.fetch(fm, key) do
      {:ok, v} -> v
      :error -> raise KeyError, message: "field #{inspect(key)} not found"
    end
  end

  @doc false
  # to_existing_atom, not to_atom: the worker's own code names every tag it can
  # handle, so those atoms exist by the time this runs — and an unknown tag from
  # the wire then raises instead of growing the atom table without bound.
  def variant_to_term(%WorkerLib.Variant{tag: tag, value: nil}), do: existing_tag(tag)
  def variant_to_term(%WorkerLib.Variant{tag: tag, value: value}), do: {existing_tag(tag), value}

  def variant_to_term(other),
    do: raise(ArgumentError, "expected a variant, got #{inspect(other)}")

  defp existing_tag(tag) do
    String.to_existing_atom(tag)
  rescue
    ArgumentError -> reraise ArgumentError, [message: "unknown variant #{inspect(tag)}"], __STACKTRACE__
  end

  defp from_clause(name, :u8, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :u16, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :u32, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :u64, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :i8, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :i16, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :i32, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :i64, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :u128, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :i128, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :int, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :bits, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :f32, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :f64, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :bool, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :string, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, :bytes, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, {:list, :struct}, key, opts) do
    mod = Keyword.get(opts, :module)
    quote do
      struct = Map.put(struct, unquote(name),
        WorkerLib.Serify.Model.field!(fm, unquote(key))
        |> Enum.map(&unquote(mod).from_field_map/1))
    end
  end
  # Mirror of the to_clause catch-all: one clause for every non-struct element
  # type, since the FieldMap already holds the list in its decoded form.
  defp from_clause(name, {:list, _elem}, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, {:array, _elem}, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, {:optional, :string}, key, _opts),
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, {:optional, elem}, key, _opts) when elem != :struct,
    do: quote(do: struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key))))
  defp from_clause(name, {:optional, :struct}, key, opts) do
    mod = Keyword.get(opts, :module)
    quote do
      struct = Map.put(struct, unquote(name),
        case WorkerLib.Serify.Model.field!(fm, unquote(key)) do
          nil -> nil
          v   -> unquote(mod).from_field_map(v)
        end)
    end
  end
  defp from_clause(name, :struct, key, opts) do
    mod = Keyword.get(opts, :module)
    quote do
      struct = Map.put(struct, unquote(name),
        unquote(mod).from_field_map(WorkerLib.Serify.Model.field!(fm, unquote(key))))
    end
  end
  defp from_clause(name, :sum, key, _opts) do
    quote do
      struct =
        Map.put(struct, unquote(name),
          WorkerLib.Serify.Model.variant_to_term(WorkerLib.Serify.Model.field!(fm, unquote(key))))
    end
  end
  defp from_clause(name, :map, key, opts) do
    of = Keyword.get(opts, :of, :string)
    case of do
      {:struct, mod} ->
        quote do
          struct = Map.put(struct, unquote(name),
            WorkerLib.Serify.Model.field!(fm, unquote(key))
            |> Map.new(fn {k, v} -> {k, unquote(mod).from_field_map(v)} end))
        end
      _ ->
        quote do
          struct = Map.put(struct, unquote(name), WorkerLib.Serify.Model.field!(fm, unquote(key)))
        end
    end
  end
end

