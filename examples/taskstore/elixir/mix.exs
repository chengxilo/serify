# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule Taskstore.MixProject do
  use Mix.Project

  def project do
    [
      app: :taskstore,
      version: "0.1.0",
      elixir: "~> 1.17",
      # name: the escript is called `worker` rather than `taskstore` so that
      # worker.yaml's run command matches every other example — and so the
      # repo's .gitignore, which ignores **/worker, keeps the build out of git.
      escript: [main_module: Worker, name: "worker"],
      deps: deps()
    ]
  end

  def application do
    [extra_applications: [:logger]]
  end

  defp deps do
    [{:serify, path: "../../../lib/elixir"}]
  end
end
