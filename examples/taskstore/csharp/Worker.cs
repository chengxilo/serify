// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


// The conformance worker: serify's entire footprint in the C# follower.
//
// It registers the two types that cross the socket and hands each the very
// functions Client.cs calls — Request.Marshal is not a test double.

using System.Collections.Generic;
using Serify;

// Named Program, not Worker, so `Serify.Worker.RunSuite` below stays unambiguous.
internal static class Program
{
    private static void Main()
    {
        Serify.Worker.RunSuite(new Dictionary<string, TypeEntry>
        {
            ["request"] = TypeEntry.Model<Request>(new()
            {
                ["binary"] = (r => r.Marshal(), Request.Unmarshal),
            }),
            ["response"] = TypeEntry.Model<Response>(new()
            {
                ["binary"] = (r => r.Marshal(), Response.Unmarshal),
            }),
        });
    }
}
