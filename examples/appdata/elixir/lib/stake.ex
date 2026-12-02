# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule Stake do
  import Bitwise
  @moduledoc """
  Mirrors Stake in examples/appdata/cases/.serify, an SSZ-shaped container. An
  `int` reaches the model as a BEAM integer and `bits` as the list of booleans a
  list<bool> is; the layout is at the top of cases/stake.serify.
  """
  use WorkerLib.Serify.Model

  defstruct [:validator, :balance, :delta, :committee, :flags]

  serify_field(:validator, :u64)
  serify_field(:balance, :int)
  serify_field(:delta, :int)
  serify_field(:committee, :bits)
  serify_field(:flags, :bits)

  @flag_count 8

  def marshal(%__MODULE__{} = s) do
    if length(s.flags) != @flag_count,
      do: raise(ArgumentError, "flags: want #{@flag_count} bits, got #{length(s.flags)}")

    committee = pack_bits(s.committee, true)

    <<s.validator::little-64, s.balance::unsigned-little-256, s.delta::signed-little-256,
      byte_size(committee)::little-32>> <> committee <> pack_bits(s.flags, false)
  end

  def unmarshal(<<validator::little-64, balance::unsigned-little-256, delta::signed-little-256,
                  n::little-32, committee::binary-size(n), flags::binary-size(1)>>) do
    %__MODULE__{
      validator: validator,
      balance: balance,
      delta: delta,
      committee: unpack_bitlist(committee),
      flags: unpack_bits(flags, @flag_count)
    }
  end

  def unmarshal(other), do: raise(ArgumentError, "not a Stake: #{byte_size(other)} bytes")

  # Least-significant first; a Bitlist adds one more 1 bit after the last, which
  # carries its length.
  defp pack_bits(bits, delimited) do
    bits = if delimited, do: bits ++ [true], else: bits
    padded = bits ++ List.duplicate(false, rem(8 - rem(length(bits), 8), 8))

    for byte <- Enum.chunk_every(padded, 8), into: <<>> do
      value = byte |> Enum.with_index() |> Enum.reduce(0, fn {b, i}, acc -> if b, do: acc + (1 <<< i), else: acc end)
      <<value>>
    end
  end

  defp unpack_bits(b, n) do
    for i <- 0..(n - 1)//1, do: (:binary.at(b, div(i, 8)) >>> rem(i, 8) &&& 1) == 1
  end

  # A Bitlist's length is the position of its highest set bit, which must sit in
  # the last byte.
  defp unpack_bitlist(b) do
    last = if byte_size(b) == 0, do: 0, else: :binary.last(b)
    if last == 0, do: raise(ArgumentError, "committee: a Bitlist must end in a byte holding its delimiter bit")
    high = Enum.find(7..0//-1, &((last >>> &1 &&& 1) == 1))
    unpack_bits(b, 8 * (byte_size(b) - 1) + high)
  end
end
