// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

// C# example worker.
//
// This file is the whole worker: it names the types it can handle, one
// serializer/deserializer pair per format. Everything else lives in the files
// beside it — those stand in for the types an application already owns, each
// carrying its own schema binding and byte layout.
//
// This worker registers every type in the suite.

using System.Collections.Generic;
using Serify;

// Named Program, not Worker, so `Serify.Worker.RunSuite` below stays unambiguous.
internal static class Program
{
    private static void Main()
    {
        Serify.Worker.RunSuite(new Dictionary<string, TypeEntry>
        {
            ["customer"] = TypeEntry.Model<CustomerRecord>(new()
            {
                ["binary"] = (c => c.Marshal(), CustomerRecord.Unmarshal),
                ["json"] = (c => c.ToJson(), CustomerRecord.FromJson),
            }),
            ["order"] = TypeEntry.Model<OrderRecord>(new()
            {
                ["binary"] = (o => o.Marshal(), OrderRecord.Unmarshal),
            }),
            ["ledger"] = TypeEntry.Model<LedgerEntry>(new()
            {
                ["binary"] = (e => e.Marshal(), LedgerEntry.Unmarshal),
            }),
            ["stake"] = TypeEntry.Model<Stake>(new()
            {
                ["binary"] = (s => s.Marshal(), Stake.Unmarshal),
            }),
            ["signals"] = TypeEntry.Model<SignalCapture>(new()
            {
                ["binary"] = (c => c.Marshal(), SignalCapture.Unmarshal),
            }),
            ["notification"] = TypeEntry.Model<NotificationRecord>(new()
            {
                ["binary"] = (r => r.Marshal(), NotificationRecord.Unmarshal),
            }),
            ["telemetry"] = TypeEntry.Model<TelemetryFrame>(new()
            {
                ["binary"] = (f => f.Marshal(), TelemetryFrame.Unmarshal),
            }),
        });
    }
}
