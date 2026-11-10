// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


import io.serify.WorkerLib;
import io.serify.WorkerLib.SerifyField;

import java.io.ByteArrayOutputStream;
import java.util.ArrayList;
import java.util.List;

/** The body of a list response: {@code TaskPage} in cases/taskstore.serify. */
@WorkerLib.SerifyModel
public final class TaskPage {
    @SerifyField public List<Task> items = List.of();
    @SerifyField public int total;

    public void put(ByteArrayOutputStream out) {
        Wire.putU32(out, items.size());
        for (var t : items) t.put(out);
        Wire.putU32(out, total);
    }

    public static TaskPage take(Wire.Reader r) {
        var p = new TaskPage();
        int n = r.u32();
        var items = new ArrayList<Task>(n);
        for (int i = 0; i < n; i++) items.add(Task.take(r));
        p.items = items;
        p.total = r.u32();
        return p;
    }
}
