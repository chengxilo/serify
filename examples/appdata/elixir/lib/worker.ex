# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule Worker do
  @moduledoc """
  Elixir example worker.

  This module is the whole worker: it names the types it can handle, one
  serializer/deserializer pair per format. Everything else lives in the modules
  beside it — those stand in for the types an application already owns, each
  carrying its own schema binding and byte layout.

  Every type is registered. Two telemetry cases carry NaN and ±Inf, which no
  BEAM float can hold; the gaps elixir block in examples/appdata/cases/.serify declares them,
  so the runner never sends them here.
  """

  def main(_args) do
    WorkerLib.run_suite(%{
      "customer" => %WorkerLib.Type{
        model: CustomerRecord,
        formats: %{
          "binary" => {&CustomerRecord.marshal/1, &CustomerRecord.unmarshal/1},
          "json" => {&CustomerRecord.to_json/1, &CustomerRecord.from_json/1}
        }
      },
      "ledger" => binary(LedgerEntry),
      "stake" => binary(Stake),
      "order" => binary(OrderRecord),
      "signals" => binary(SignalCapture),
      "telemetry" => binary(TelemetryFrame),
      "notification" => binary(NotificationRecord)
    })
  end

  # A model that carries its own byte layout, under the one format it speaks.
  # Registered as a %Type{}, so serify converts field map <-> model around
  # marshal/unmarshal and neither of them ever sees a field map.
  defp binary(model) do
    %WorkerLib.Type{
      model: model,
      formats: %{"binary" => {&model.marshal/1, &model.unmarshal/1}}
    }
  end
end
