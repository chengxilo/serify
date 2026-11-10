// Copyright 2026 Chengxi Luo
// SPDX-License-Identifier: Apache-2.0

use serify::{run_suite, Format, SerifyModel, Suite, Type};

/// Each field names a field of User in ../cases/user.serify.
#[derive(SerifyModel)]
struct User {
    id: u32,
    name: String,
    active: bool,
}

// The byte layout is the one ../go/main.go documents.
impl User {
    fn marshal(&self) -> Result<Vec<u8>, String> {
        let mut buf = Vec::new();
        buf.extend_from_slice(&self.id.to_le_bytes());
        buf.extend_from_slice(&(self.name.len() as u32).to_le_bytes());
        buf.extend_from_slice(self.name.as_bytes());
        buf.push(self.active as u8);
        Ok(buf)
    }

    fn unmarshal(data: &[u8]) -> Result<Self, String> {
        let u32_at = |at: usize| -> Result<u32, String> {
            let b = data.get(at..at + 4).ok_or("truncated")?;
            Ok(u32::from_le_bytes(b.try_into().unwrap()))
        };
        let id = u32_at(0)?;
        let n = u32_at(4)? as usize;
        let name = data.get(8..8 + n).ok_or("truncated")?;
        let name = String::from_utf8(name.to_vec()).map_err(|e| e.to_string())?;
        let active = *data.get(8 + n).ok_or("truncated")? != 0;
        Ok(User { id, name, active })
    }
}

fn main() {
    run_suite(Suite::new().with_type(
        "user",
        Type::new().with_format(
            "binary",
            Format::model::<User>()
                .serializer(User::marshal)
                .deserializer(User::unmarshal),
        ),
    ));
}
