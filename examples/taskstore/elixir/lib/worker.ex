# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule Worker do
  @moduledoc """
  The conformance worker: serify's entire footprint in the Elixir follower.

  It registers the two types that cross the socket and hands each the very
  functions Client calls — `Request.marshal/1` is not a test double.
  """

  def main(_args) do
    WorkerLib.run_suite(%{
      "request" => %WorkerLib.Type{
        model: Request,
        formats: %{"binary" => {&Request.marshal/1, &Request.unmarshal/1}}
      },
      "response" => %WorkerLib.Type{
        model: Response,
        formats: %{"binary" => {&Response.marshal/1, &Response.unmarshal/1}}
      }
    })
  end
end
