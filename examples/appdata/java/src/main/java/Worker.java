// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

import io.serify.WorkerLib;
import io.serify.WorkerLib.ModelFormatPair;
import io.serify.WorkerLib.TypeEntry;

import java.util.Map;

/**
 * Java example worker.
 *
 * <p>This file is the whole worker: it names the types it can handle, one
 * serializer/deserializer pair per format. Everything else lives in the files
 * beside it — those stand in for the types an application already owns, each
 * carrying its own schema binding and byte layout.
 *
 * <p>This worker registers every type in the suite.
 */
public final class Worker {

    public static void main(String[] args) {
        WorkerLib.runSuite(Map.of(
                "customer", TypeEntry.model(CustomerRecord.class, Map.of(
                        "binary", new ModelFormatPair<>(CustomerRecord::marshal, CustomerRecord::unmarshal),
                        "json", new ModelFormatPair<>(CustomerRecord::toJson, CustomerRecord::fromJson))),
                "order", TypeEntry.model(OrderRecord.class, Map.of(
                        "binary", new ModelFormatPair<>(OrderRecord::marshal, OrderRecord::unmarshal))),
                "ledger", TypeEntry.model(LedgerEntry.class, Map.of(
                        "binary", new ModelFormatPair<>(LedgerEntry::marshal, LedgerEntry::unmarshal))),
                "stake", TypeEntry.model(Stake.class, Map.of(
                        "binary", new ModelFormatPair<>(Stake::marshal, Stake::unmarshal))),
                "signals", TypeEntry.model(SignalCapture.class, Map.of(
                        "binary", new ModelFormatPair<>(SignalCapture::marshal, SignalCapture::unmarshal))),
                "notification", TypeEntry.model(Notification.class, Map.of(
                        "binary", new ModelFormatPair<>(Notification::marshal, Notification::unmarshal))),
                "telemetry", TypeEntry.model(TelemetryFrame.class, Map.of(
                        "binary", new ModelFormatPair<>(TelemetryFrame::marshal, TelemetryFrame::unmarshal)))));
    }

    private Worker() {}
}
