// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


import io.serify.WorkerLib;
import io.serify.WorkerLib.SerifyField;

import java.io.ByteArrayOutputStream;

/** A failed request: {@code ApiError} in cases/taskstore.serify. */
@WorkerLib.SerifyModel
public final class ApiError {
    @SerifyField public String code = "not_found";
    @SerifyField public String message = "";

    public void put(ByteArrayOutputStream out) {
        Wire.putEnum(out, Wire.ERROR_CODES, code);
        Wire.putStr(out, message);
    }

    public static ApiError take(Wire.Reader r) {
        var e = new ApiError();
        e.code = r.enumOf(Wire.ERROR_CODES);
        e.message = r.str();
        return e;
    }
}
