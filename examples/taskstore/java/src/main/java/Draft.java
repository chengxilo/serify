// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


import io.serify.WorkerLib;
import io.serify.WorkerLib.SerifyField;

import java.io.ByteArrayOutputStream;
import java.util.List;

/** A task the server has not assigned an id to yet: {@code Draft} in cases/taskstore.serify. */
@WorkerLib.SerifyModel
public final class Draft {
    @SerifyField public String title = "";
    @SerifyField public String priority = "normal";
    @SerifyField public List<String> tags = List.of();
    @SerifyField("due_at") public Long dueAt;

    public void put(ByteArrayOutputStream out) {
        Wire.putStr(out, title);
        Wire.putEnum(out, Wire.PRIORITIES, priority);
        Wire.putTags(out, tags);
        Wire.putOptionalI64(out, dueAt);
    }

    public static Draft take(Wire.Reader r) {
        var d = new Draft();
        d.title = r.str();
        d.priority = r.enumOf(Wire.PRIORITIES);
        d.tags = r.tags();
        d.dueAt = r.optionalI64();
        return d;
    }
}
