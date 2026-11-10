// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


import io.serify.WorkerLib;
import io.serify.WorkerLib.SerifyField;

import java.io.ByteArrayOutputStream;

/**
 * One response frame: {@code Response} in cases/taskstore.serify. {@code requestId} echoes the
 * request's, so a client with several in flight can tell them apart.
 */
@WorkerLib.SerifyModel
public final class Response {
    @SerifyField("request_id") public int requestId;
    @SerifyField public ApiResult result = new ApiResult.Accepted();

    public byte[] marshal() {
        var out = new ByteArrayOutputStream();
        Wire.putU32(out, requestId);

        if (result instanceof ApiResult.Accepted) {
            out.write(0);
        } else if (result instanceof ApiResult.Found f) {
            out.write(1);
            f.value().put(out);
        } else if (result instanceof ApiResult.Listing l) {
            out.write(2);
            l.value().put(out);
        } else if (result instanceof ApiResult.Failed e) {
            out.write(3);
            e.value().put(out);
        } else {
            throw new IllegalArgumentException("unhandled result " + result);
        }
        return out.toByteArray();
    }

    public static Response unmarshal(byte[] data) {
        var r = new Wire.Reader(data);
        var resp = new Response();
        resp.requestId = r.u32();
        resp.result = switch (r.u8()) {
            case 0 -> new ApiResult.Accepted();
            case 1 -> new ApiResult.Found(Task.take(r));
            case 2 -> new ApiResult.Listing(TaskPage.take(r));
            case 3 -> new ApiResult.Failed(ApiError.take(r));
            default -> throw new IllegalArgumentException("unknown result tag");
        };
        return resp;
    }
}
