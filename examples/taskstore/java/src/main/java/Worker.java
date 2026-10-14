// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


import io.serify.WorkerLib;
import io.serify.WorkerLib.ModelFormatPair;
import io.serify.WorkerLib.TypeEntry;

import java.util.Map;

/**
 * The conformance worker: serify's entire footprint in the Java follower.
 *
 * <p>It registers the two types that cross the socket and hands each the very
 * functions Client.java calls — {@code Request::marshal} is not a test double.
 */
public final class Worker {
    public static void main(String[] args) {
        WorkerLib.runSuite(Map.of(
                "request", TypeEntry.model(Request.class, Map.of(
                        "binary", new ModelFormatPair<>(Request::marshal, Request::unmarshal))),
                "response", TypeEntry.model(Response.class, Map.of(
                        "binary", new ModelFormatPair<>(Response::marshal, Response::unmarshal)))));
    }

    private Worker() {}
}
