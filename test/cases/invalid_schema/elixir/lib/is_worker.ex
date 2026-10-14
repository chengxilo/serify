# Copyright 2026 Chengxi Luo
# SPDX-License-Identifier: Apache-2.0

defmodule ISWorker do
  def main(_), do: WorkerLib.run_suite(%{"invalid_schema"=>%{"byte"=>{&ser/1,&deser/1}}})
  defp ser(fm), do: fm["id"]
  defp deser(data), do: %{"id"=>data}
end
