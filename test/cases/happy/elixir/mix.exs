# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule HappyWorker.MixProject do
  use Mix.Project

  def project do
    [
      app: :worker,
      version: "0.1.0",
      elixir: "~> 1.17",
      escript: [main_module: HappyWorker],
      deps: deps()
    ]
  end

  def application do
    [extra_applications: [:logger]]
  end

  defp deps do
    [
      {:serify, path: "../../../../lib/elixir"},
      {:jason, "~> 1.4"}
    ]
  end
end
