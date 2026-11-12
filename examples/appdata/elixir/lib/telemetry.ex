# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule TelemetryFrame do
  @moduledoc """
  Mirrors Telemetry in examples/appdata/cases/.serify: one reading from a
  field device.

  A BEAM float is always finite: arithmetic that would produce NaN or ±Inf
  raises, and a float segment refuses those bit patterns. The two cases that
  carry them, float_nan and float_inf, are declared in
  the gaps elixir block in examples/appdata/cases/.serify and never sent here; every other case,
  -0.0 included, runs. A float32 field is a double here: the `float-32` segment
  narrows on the way out and widens on the way back.

  Go is the --ref language and owns the layout; see examples/appdata/go/wire.go.
  """
  use WorkerLib.Serify.Model

  defstruct [
    :device_id, :ipv6, :local_ip, :firmware, :boot_count, :rssi_dbm,
    :temperature_dc, :clock_drift_ms, :battery_volts, :latitude, :longitude,
    :humidity_pct, :accel_mg, :visible_cells, :packet_counts, :gps_fix, :signature
  ]

  serify_field(:device_id, :u64)
  serify_field(:ipv6, :u128)
  serify_field(:local_ip, {:array, :u8})
  serify_field(:firmware, :string)
  serify_field(:boot_count, :u16)
  serify_field(:rssi_dbm, :i8)
  serify_field(:temperature_dc, :i16)
  serify_field(:clock_drift_ms, :i32)
  serify_field(:battery_volts, :f32)
  serify_field(:latitude, :f64)
  serify_field(:longitude, :f64)
  serify_field(:humidity_pct, {:optional, :f32})
  serify_field(:accel_mg, {:array, :i16})
  serify_field(:visible_cells, {:list, :u32})
  serify_field(:packet_counts, :map, of: :u64)
  serify_field(:gps_fix, :bool)
  serify_field(:signature, :bytes)

  def marshal(%__MODULE__{} = t) do
    humidity =
      case t.humidity_pct do
        nil -> <<0>>
        h -> <<1, h::little-float-32>>
      end

    # Entry order is the map's own: telemetry declares `oracle: semantic`.
    counts =
      for {k, v} <- t.packet_counts, into: <<>> do
        <<byte_size(k)::little-32, k::binary, v::little-64>>
      end

    IO.iodata_to_binary([
      <<t.device_id::little-64, t.ipv6::little-128>>,
      # array<T,N> carries no count: N is fixed by the schema.
      :binary.list_to_bin(t.local_ip),
      <<byte_size(t.firmware)::little-32, t.firmware::binary>>,
      <<t.boot_count::little-16, t.rssi_dbm::signed-8, t.temperature_dc::signed-little-16,
        t.clock_drift_ms::signed-little-32, t.battery_volts::little-float-32,
        t.latitude::little-float-64, t.longitude::little-float-64>>,
      humidity,
      for(v <- t.accel_mg, into: <<>>, do: <<v::signed-little-16>>),
      <<length(t.visible_cells)::little-32>>,
      for(v <- t.visible_cells, into: <<>>, do: <<v::little-32>>),
      <<map_size(t.packet_counts)::little-32>>,
      counts,
      <<if(t.gps_fix, do: 1, else: 0)::8, byte_size(t.signature)::little-32>>,
      t.signature
    ])
  end

  def unmarshal(data) do
    <<device_id::little-64, ipv6::little-128, ip::binary-size(4),
      fw_len::little-32, firmware::binary-size(fw_len),
      boot_count::little-16, rssi_dbm::signed-8, temperature_dc::signed-little-16,
      clock_drift_ms::signed-little-32, battery_volts::little-float-32,
      latitude::little-float-64, longitude::little-float-64, rest::binary>> = data

    {humidity_pct, rest} =
      case rest do
        <<0, rest::binary>> -> {nil, rest}
        <<1, h::little-float-32, rest::binary>> -> {h, rest}
      end

    <<x::signed-little-16, y::signed-little-16, z::signed-little-16,
      n_cells::little-32, rest::binary>> = rest
    <<cells::binary-size(n_cells * 4), n_counts::little-32, rest::binary>> = rest
    visible_cells = for <<v::little-32 <- cells>>, do: v

    {packet_counts, rest} =
      Enum.reduce(1..n_counts//1, {%{}, rest}, fn _, {acc, <<n::little-32, k::binary-size(n), v::little-64, r::binary>>} ->
        {Map.put(acc, k, v), r}
      end)

    <<gps_fix::8, sig_len::little-32, signature::binary-size(sig_len), _::binary>> = rest

    %__MODULE__{
      device_id: device_id,
      ipv6: ipv6,
      local_ip: :binary.bin_to_list(ip),
      firmware: firmware,
      boot_count: boot_count,
      rssi_dbm: rssi_dbm,
      temperature_dc: temperature_dc,
      clock_drift_ms: clock_drift_ms,
      battery_volts: battery_volts,
      latitude: latitude,
      longitude: longitude,
      humidity_pct: humidity_pct,
      accel_mg: [x, y, z],
      visible_cells: visible_cells,
      packet_counts: packet_counts,
      gps_fix: gps_fix == 1,
      signature: signature
    }
  end
end
