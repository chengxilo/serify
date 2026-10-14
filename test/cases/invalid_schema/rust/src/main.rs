// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

//! A trivial worker for the `invalid_schema` fixture. Its only job is to build:
//! the fixture's case YAML declares no `formats:`, so `serify` rejects the
//! schema during config parsing and this worker is never actually invoked.
//! Mirrors the Go `Dumb` worker (a single `id: string`, one `byte` format).

use serify::{run_suite, Format, SerifyModel, Suite, Type};

#[derive(SerifyModel)]
struct Dumb {
    id: String,
}

fn main() {
    run_suite(Suite::new().with_type(
        "invalid_schema",
        Type::new().with_format(
            "byte",
            Format::new()
                .serializer(|fm| Ok(Dumb::from_field_map(fm)?.id.into_bytes()))
                .deserializer(|data| {
                    let id = String::from_utf8(data.to_vec()).map_err(|e| e.to_string())?;
                    Ok(Dumb { id }.to_field_map())
                }),
        ),
    ));
}
