# hello — the smallest serify example

One type, one format, three workers. Start here.

```
hello/
├── cases/.serify        the type, shared by every worker
├── cases/user.serify    the test data
├── go/main.go           the reference worker
├── python/worker.py
└── rust/src/main.rs
```

## Run it

From the repository root:

```sh
serify run --cases examples/hello/cases examples/hello/go examples/hello/python examples/hello/rust
```

```
│ case id         │ format │ operation   │  go  │ python │ rust │
├─────────────────┼────────┼─────────────┼──────┼────────┼──────┤
│ user/typical    │ binary │ serialize   │ PASS │  PASS  │ PASS │
│                 │        │ deserialize │ PASS │  PASS  │ PASS │
│ ...
```

Each worker serializes every case, and its bytes are compared with go's (the
reference, named in the suite block of `cases/.serify`). Each worker also decodes go's bytes
back into the case's values.

## What a worker contains

Each worker has three parts:

1. **The type**, `User`, with an annotation that maps its fields to the
   `User` in `cases/.serify`: struct tags in Go, `@serify_model` in Python,
   `#[derive(SerifyModel)]` in Rust.
2. **Its byte layout**, `marshal`/`unmarshal`. serify does not prescribe a
   layout. It checks that every worker produces the same one.
3. **Registration**: `serify.Run` / `run_suite`, which tells serify which
   serializer/deserializer pair belongs to which type and format.

In a real project the type and its layout are code you already have. serify adds
only the annotation and the registration.

## Break it

In `python/worker.py`, change `len(name)` to `len(self.name)`, which is the
character count rather than the byte count, and run again. `typical` and
`empty_name` still pass. `unicode` fails, because "李雷" is 2 characters but 6
bytes.

## Next

- [`../appdata/`](../appdata/): every schema feature (`list`, `map`, `sum`,
  `int128`, …) in all nine languages. Use it as a reference.
- [`../taskstore/`](../taskstore/): serify on a real project, a CRUD server and
  eight clients.
- [`../audit/`](../audit/): what `serify run --audit` finds that byte
  comparison cannot.
