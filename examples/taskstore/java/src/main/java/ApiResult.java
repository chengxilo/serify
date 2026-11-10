// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0


/**
 * What the server answers with: the {@code Result} sum in cases/taskstore.serify.
 *
 * <p>The arms are named for the outcome rather than the operation, because
 * several operations share one: create, read and update all answer Found.
 */
public sealed interface ApiResult
        permits ApiResult.Accepted, ApiResult.Found, ApiResult.Listing, ApiResult.Failed {

    /** a delete that worked: nothing to send back */
    record Accepted() implements ApiResult {}

    record Found(Task value) implements ApiResult {}

    record Listing(TaskPage value) implements ApiResult {}

    record Failed(ApiError value) implements ApiResult {}
}
