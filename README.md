<div align="center"> 
<img src="docs/logo.svg" width="43%" alt="logo"/>

[![release](https://img.shields.io/github/v/release/chengxilo/serify?logo=github&label=release)](https://github.com/chengxilo/serify/releases/latest)
[![license](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

[![Go](https://img.shields.io/github/v/tag/chengxilo/serify?logo=go&logoColor=white&label=go&color=00ADD8)](https://pkg.go.dev/github.com/chengxilo/serify/lib/go/serify)
[![crates.io](https://img.shields.io/crates/v/serify?logo=rust&logoColor=white&label=crates.io)](https://crates.io/crates/serify)
[![PyPI](https://img.shields.io/pypi/v/serify?logo=pypi&logoColor=white&label=pypi)](https://pypi.org/project/serify/)
[![npm](https://img.shields.io/npm/v/%40chengxilo%2Fserify?logo=npm&logoColor=white&label=npm)](https://www.npmjs.com/package/@chengxilo/serify)
[![NuGet](https://img.shields.io/nuget/v/Serify?logo=nuget&logoColor=white&label=nuget)](https://www.nuget.org/packages/Serify)
[![Hex.pm](https://img.shields.io/hexpm/v/serify?logo=elixir&logoColor=white&label=hex.pm)](https://hex.pm/packages/serify)
[![Maven Central](https://img.shields.io/maven-central/v/io.github.chengxilo/serify?logo=apachemaven&logoColor=white&label=maven%20central)](https://central.sonatype.com/artifact/io.github.chengxilo/serify)
</div>

# What is Serify

Serify is a cross-language serialization test framework. Declare your types and
test values once; serify checks that every language's implementation produces
the same bytes, or, where the format leaves the bytes free (JSON's whitespace
and float spelling, a map's entry order), decodes to the same values.

Reach for it when the same data is written and read by code in more than one
language that no single code generator produced:

- **One wire format, hand-written in each language**: a game protocol, a device
  frame, a CRUD server and its clients.
- **One standard format through each language's own library**: JSON, MessagePack,
  CBOR. These disagree where it hurts: an int64 above 2⁵³, a uint64, NaN and
  ±Inf, -0.0, null against a missing field.

serify is a conformance harness, not a tool for writing a good serializer. It
assumes you already have one language whose tests you trust, and makes that the
reference every other language is held to. The two things it exists to spare you
are the alternatives: a golden file full of JSON or hex that no one can read, and
the same test suite reimplemented in nine languages that you then have to keep in
agreement by hand.


## Contents

- [How it works](#how-it-works)
- [Install](#install-serify-cli)
- [Quick start](#quick-start)
  - [A worked project](#a-worked-project)
- [Supported languages](#supported-languages)
  - [Go](#go-writing-a-worker)
  - [Rust](#rust)
  - [Python](#python)
  - [Node / TypeScript](#node--typescript)
  - [C#](#c)
  - [C++](#c-1)
  - [Elixir](#elixir)
  - [Java](#java)
  - [PHP](#php)
- [Case definition syntax](#case-definition-syntax)
  - [Directory layout](#directory-layout)
  - [Declaring types](#declaring-types)
  - [Field types](#field-types)
  - [Refinements](#refinements)
  - [Writing a test](#writing-a-test)
  - [Writing values](#writing-values)
  - [Deriving a case](#deriving-a-case)
  - [Expected bytes](#expected-bytes)
  - [Testing formats](#testing-formats)
  - [Sum types](#sum-types)
- [Audit mode](#audit-mode)
  - [A worked example](#a-worked-example)
- [`serify validate`](#serify-validate)
- [`serify import ssz`](#serify-import-ssz)
- [Generated cases](#generated-cases)
- [Protocol](#protocol)
- [Local CI](#local-ci)

## How it works

1. You write `worker` for your target languages — a small program that connects back to the runner and answers its serialize/deserialize requests.
2. `serify` CLI drives all workers through the same test cases and compares their outputs byte-for-byte.

<div align="center">
<img src="docs/how-it-works.svg" alt="serify: cases feed the runner, the runner drives every language worker over the same protocol, the report compares them" width="100%"/>
</div>

<sub>Diagram source: [`docs/how-it-works.drawio`](docs/how-it-works.drawio) — open it (or the SVG above, which
carries the same XML) in [draw.io](https://app.diagrams.net/) and re-export the SVG after editing.</sub>

## Install Serify CLI

```bash
go install github.com/chengxilo/serify/cmd/serify@latest
```

Or download a prebuilt binary for your platform from the
[releases page](https://github.com/chengxilo/serify/releases).

## Quick start

The example workers in this repository refer to their library by relative path
(`replace => ../../../`, `path = "../../../lib/rust/serify"`, `file:../../../lib/node`,
…), so they build from a clone without waiting on a registry. A worker of your
own outside the repository takes the published package instead — see
[Supported languages](#supported-languages).

```bash
git clone https://github.com/chengxilo/serify && cd serify
go install ./cmd/serify

# The smallest example: one type, three workers. --cases is the suite directory
# (its .serify files); the rest are worker directories.
serify run --cases examples/hello/cases examples/hello/go examples/hello/python examples/hello/rust
```

[`examples/hello/`](examples/hello/) is one file per language, about 50 lines
each — read it first. To start your own worker, copy one *beside* the others, so
its `../../../lib/<lang>` path to the library still resolves, and run it against
a reference worker in a **different** language:

```bash
cp -r examples/hello/python examples/hello/my-worker
serify run --cases examples/hello/cases examples/hello/go examples/hello/my-worker
```

For every schema feature (`list`, `map`, `sum`, `int128`, …) in all nine
languages, see [`examples/appdata/`](examples/appdata/):

```bash
# --ref names the worker the others are compared against.
serify run --ref go --cases examples/appdata/cases examples/appdata/go examples/appdata/rust
```

> Results are reported per language, so only one worker per language can run at a
> time; passing two of the same language is rejected. Compare across languages,
> which is what the harness is for.

### A worked project

`examples/appdata/cases` is a type zoo — it exists to cover every corner of the schema
language, which makes it a reference rather than a story.
[`examples/taskstore/`](examples/taskstore/) is the story: a small CRUD server
over TCP. Go writes the server; all eight other languages write a client against
it, and serify checks that every client agrees with the server byte for byte.

```bash
# The server, and a client in whichever language you like
(cd examples/taskstore/go && go run ./cmd/server &)
(cd examples/taskstore/go && go run ./cmd/client create "Buy milk" normal errand,home)
(cd examples/taskstore/python && python3 client.py list)
(cd examples/taskstore/rust && target/release/client list)

# The same codecs the server and clients use, compared case by case
serify run --cases examples/taskstore/cases examples/taskstore/*/
```

The workers there are not test doubles: each registers the very function its
client and the server call, so a green table means the bytes on the socket are
the bytes that were checked. Its [README](examples/taskstore/README.md) walks
the whole thing through — including what a real disagreement looks like when
serify catches one, and which of the nine languages can keep the harness out of
their codec entirely.

## Supported languages

Each library is published to its language's own registry. C++ is the exception:
it is a single header, and it ships in the GitHub release rather than through a
package manager.

The example workers in this repository deliberately do **not** take the
published packages — they use a relative path into `lib/`, so a change to a
library is exercised by the conformance suite before it is released.

| Language | Example worker    | Install                                     | Published                                                                                     | How the example takes it |
|----------|-------------------|---------------------------------------------|-----------------------------------------------------------------------------------------------|--------------------------|
| Go       | `examples/appdata/go`     | `go get github.com/chengxilo/serify/lib/go/serify` | [pkg.go.dev](https://pkg.go.dev/github.com/chengxilo/serify/lib/go/serify)                | `replace` directive |
| Rust     | `examples/appdata/rust`   | `cargo add serify`                          | [crates.io/serify](https://crates.io/crates/serify)                                             | `path = "../../../lib/rust/serify"` |
| Python   | `examples/appdata/python` | `pip install serify`                        | [pypi.org/serify](https://pypi.org/project/serify/)                                             | `sys.path` entry for `lib/python` |
| Node/TS  | `examples/appdata/node`   | `npm install @chengxilo/serify`             | [npmjs.com/@chengxilo/serify](https://www.npmjs.com/package/@chengxilo/serify)                   | `file:../../../lib/node` |
| C#       | `examples/appdata/csharp` | `dotnet add package Serify`                 | [nuget.org/Serify](https://www.nuget.org/packages/Serify)                                       | compiled into the worker project |
| C++      | `examples/appdata/cpp`    | vendor `serify.hpp`                         | [`serify.hpp` in the release](https://github.com/chengxilo/serify/releases/latest)              | `-I lib/cpp` |
| Elixir   | `examples/appdata/elixir` | `{:serify, "~> 0.1"}`                       | [hex.pm/serify](https://hex.pm/packages/serify)                                                 | path dependency on `lib/elixir` |
| Java     | `examples/appdata/java`   | `io.github.chengxilo:serify`                | [Maven Central](https://central.sonatype.com/artifact/io.github.chengxilo/serify)               | local Maven module |
| PHP      | `examples/appdata/php`    | `composer require chengxilo/serify`         | not yet on [Packagist](https://packagist.org/)                                                  | `require_once lib/php/src/*.php` |

All ten ship from this repository under one shared version and one tag; the
current release is [`v0.1.0`](https://github.com/chengxilo/serify/releases/tag/v0.1.0).

### Go

Struct tags are the binding: field names map to schema keys by
snake_case conversion (`Username` → `username`), nested structs map
recursively, and `serify:"key"` renames a field. You supply the byte layout
as ordinary functions and register them per format:

```go
import (
    "github.com/chengxilo/serify/lib/go/serify"
)

type UserRecord struct {
    UserID   uint64 `serify:"user_id"`
    Username string
    Score    float32
}

// serialize/deserialize are your byte layout.
func serialize(u *UserRecord) ([]byte, error) {
    /* your byte layout */
    return nil, nil
}

func deserialize(u *UserRecord, data []byte) error {
    /* its inverse */
    return nil
}

func main() {
    serify.Run(serify.Suite{
        Types: map[string]serify.Type{
            "user": {
                Model: &UserRecord{},
                Formats: map[string]serify.Format{
                    "binary": {Serializer: serialize, Deserializer: deserialize},
                },
            },
        },
    })
}
```

A serializer is any `func(*T) ([]byte, error)` (and a deserializer any
`func(*T, []byte) error` or `func([]byte) (*T, error)`), so if your struct
already implements `encoding.BinaryMarshaler` / `BinaryUnmarshaler` you can pass
the method expressions directly:

```go
Formats: map[string]serify.Format{
    "binary": {
        Serializer:   (*UserRecord).MarshalBinary,
        Deserializer: (*UserRecord).UnmarshalBinary,
    },
},
```

Multiple types and multiple formats are supported:

```go
serify.Run(serify.Suite{
    Types: map[string]serify.Type{
        "user": {Model: &User{}, Formats: map[string]serify.Format{
            "binary": {Serializer: ..., Deserializer: ...},
            "json":   {Serializer: ..., Deserializer: ...},
        }},
        "order": {Model: &Order{}, Formats: map[string]serify.Format{
            "binary": {Serializer: ..., Deserializer: ...},
        }},
    },
})
```

See [`examples/appdata/go/`](examples/appdata/go/) for more detail.

### Rust

The `serify` crate derives the schema binding (`#[derive(SerifyModel)]`,
renames via `#[serify(rename = "key")]`); you supply the byte layout as
ordinary functions and register them per format:

```rust
use serify::{run_suite, Format, SerifyModel, Suite, Type};

#[derive(SerifyModel)]
struct UserRecord {
    user_id: u64,
    username: String,
    score: f32,
}

// marshal/unmarshal are your byte layout — the same job the Go
// serialize/deserialize above do.

fn main() {
    run_suite(Suite::new().with_type(
        "user",
        Type::new().with_format(
            "binary",
            Format::model::<UserRecord>()
                .serializer(UserRecord::marshal)
                .deserializer(UserRecord::unmarshal),
        ),
    ));
}
```

See [`examples/appdata/rust/`](examples/appdata/rust/) for the full worker.

### Python

`@serify_model` reads the dataclass annotations (renames via
`metadata={"serify": "key"}`) and generates the field-map conversion:

```python
from dataclasses import dataclass

from serify import Format, Type, run_suite, serify_model


@serify_model
@dataclass
class UserRecord:
    user_id: int
    username: str
    score: float

    def marshal(self) -> bytes:
        ...  # your byte layout

    @classmethod
    def unmarshal(cls, data: bytes) -> "UserRecord":
        ...  # its inverse


if __name__ == "__main__":
    run_suite({
        "user": Type(UserRecord, {
            "binary": Format(UserRecord.marshal, UserRecord.unmarshal),
        }),
    })
```

A format can speak a different class from its type's with
`Format(marshal, unmarshal, model=OtherClass)`.

See [`examples/appdata/python/`](examples/appdata/python/) for the full worker.

### Node / TypeScript

`@Serify.Model()` plus one `@Serify.field()` per property is the binding
(renames via `@Serify.field({ rename: "key" })`):

```typescript
import { Serify, runSuite, type } from '@chengxilo/serify';

@Serify.Model()
export class UserRecord {
  @Serify.field() user_id: bigint = 0n;
  @Serify.field() username = '';
  @Serify.field() score = 0;

  marshal(): Buffer {
    /* your byte layout */
  }
  static unmarshal(data: Buffer): UserRecord {
    /* its inverse */
  }
}

runSuite({
  user: type(UserRecord, {
    binary: {
      serialize: (u: UserRecord) => u.marshal(),
      deserialize: (d: Buffer) => UserRecord.unmarshal(d),
    },
  }),
});
```

See [`examples/appdata/node/`](examples/appdata/node/) for the full worker.

### C#

`[SerifyModel]` plus one `[SerifyField]` per property is the binding (rename
by passing the key: `[SerifyField("user_id")]`):

```csharp
using System.Collections.Generic;
using Serify;

[SerifyModel]
internal sealed class UserRecord
{
    [SerifyField("user_id")] public ulong UserId { get; set; }
    [SerifyField] public string Username { get; set; } = "";
    [SerifyField] public float Score { get; set; }

    public byte[] Marshal() { /* your byte layout */ }
    public static UserRecord Unmarshal(byte[] data) { /* its inverse */ }
}

internal static class Program
{
    private static void Main()
    {
        Serify.Worker.RunSuite(new Dictionary<string, TypeEntry>
        {
            ["user"] = TypeEntry.Model<UserRecord>(new()
            {
                ["binary"] = (u => u.Marshal(), UserRecord.Unmarshal),
            }),
        });
    }
}
```

See [`examples/appdata/csharp/`](examples/appdata/csharp/) for the full worker.

### C++

`SERIFY_TO` / `SERIFY_FROM` macro blocks are the binding (renames via
`SERIFY_FIELD_RENAMED(name, kind, "key")`):

```cpp
#include "serify.hpp"

struct UserRecord {
    uint64_t user_id{};
    std::string username;
    float score{};
};

SERIFY_TO(UserRecord,
    SERIFY_FIELD(user_id, u64)
    SERIFY_FIELD(username, string)
    SERIFY_FIELD(score, f32)
)
SERIFY_FROM(UserRecord,
    SERIFY_FROM_FIELD(user_id, u64)
    SERIFY_FROM_FIELD(username, string)
    SERIFY_FROM_FIELD(score, f32)
)

// user_marshal / user_unmarshal are your byte layout — the same job the Go
// serialize/deserialize above do.

int main() {
    using namespace serify;
    SuiteMap suite;
    suite["user"]["binary"] = model_format<UserRecord>(user_marshal, user_unmarshal);
    run_suite(suite);
}
```

A zero-copy decoder keeps views rather than copies: declare the field as
`std::string_view`, `serify::BytesView` (`std::span<const uint8_t>` under
C++20) or `std::vector<std::string_view>`, and bind it with the kinds
`string_view`, `bytes_view` and `list_string_view`. `--audit` then reports when
such a field still views the buffer it was decoded from, or the buffer a
serializer returned.

See [`examples/appdata/cpp/`](examples/appdata/cpp/) for the full worker.

### Elixir

`use WorkerLib.Serify.Model` plus one `serify_field` per field is the binding
(renames via `key:`):

```elixir
defmodule UserRecord do
  use WorkerLib.Serify.Model

  defstruct [:user_id, :username, :score]

  serify_field(:user_id, :u64)
  serify_field(:username, :string)
  serify_field(:score, :f32)

  # marshal/1 and unmarshal/1 are your byte layout — Elixir's bitstring syntax
  # makes one whole wire format read as a single <<...>> literal.
end

defmodule Worker do
  def main(_args) do
    WorkerLib.run_suite(%{
      "user" => %WorkerLib.Type{
        model: UserRecord,
        formats: %{"binary" => {&UserRecord.marshal/1, &UserRecord.unmarshal/1}}
      }
    })
  end
end
```

See [`examples/appdata/elixir/`](examples/appdata/elixir/) for the full worker.

### Java

`@SerifyModel` plus one `@SerifyField` per field is the binding (rename by
passing the key):

```java
import io.serify.WorkerLib;
import io.serify.WorkerLib.ModelFormatPair;
import io.serify.WorkerLib.TypeEntry;
import java.util.Map;

@WorkerLib.SerifyModel
public final class UserRecord {
    @SerifyField("user_id") public Long userId = 0L;
    @SerifyField public String username = "";
    @SerifyField public Float score = 0f;

    public byte[] marshal() { /* your byte layout */ }
    public static UserRecord unmarshal(byte[] data) { /* its inverse */ }
}

WorkerLib.runSuite(Map.of(
    "user", TypeEntry.model(UserRecord.class, Map.of(
        "binary", new ModelFormatPair<>(UserRecord::marshal, UserRecord::unmarshal)))));
```

See [`examples/appdata/java/`](examples/appdata/java/) for the full worker.

### PHP

`#[SerifyModel]` plus one `#[SerifyField]` per property is the binding (rename
by passing the key):

```php
use Serify\Attributes\SerifyField;
use Serify\Attributes\SerifyModel;
use Serify\Type;
use Serify\Worker;

#[SerifyModel]
class UserRecord
{
    #[SerifyField('user_id')] public int $userId = 0;
    #[SerifyField] public string $username = '';
    #[SerifyField] public float $score = 0.0;

    public function marshal(): string { /* your byte layout */ }
    public static function unmarshal(string $data): self { /* its inverse */ }
}

Worker::runSuite([
    'user' => new Type(UserRecord::class, [
        'binary' => [fn(UserRecord $u): string => $u->marshal(), UserRecord::unmarshal(...)],
    ]),
]);
```

See [`examples/appdata/php/`](examples/appdata/php/) for the full worker.

## Case definition syntax

A suite is a **directory of `.serify` files**: they declare the suite's
settings, its types, the tests that give those types values, and the gaps its
workers declare. A type describes the *logical* shape of your data — the actual
byte layout is decided by each worker's serializer, which is exactly what serify
tests. Syntax highlighting for VS Code is in [`editors/vscode/`](editors/vscode/).

### Directory layout

```text
cases/
  .serify           # makes the directory a suite: settings, formats, shared types
  user.serify       # a type and its test
  order.serify
```

- A directory is a suite when it holds a file named `.serify`. Every `.serify`
  file in it is read, and everything declared in any of them is in scope in all
  of them; there is no `import`. A small suite can be `.serify` alone.
- A type needs a test only to be **tested**: one that is only ever nested in
  others (an `Address`) needs none.
- On the wire and in test ids a type goes by its declared name in snake_case:
  `LineItem` → `line_item`.
- The suite declares its reference language and its formats in `.serify`:

  ```
  suite {
    reference: go       // the worker every other worker is compared against
  }
  format binary
  format json
  ```

  `--ref` overrides the reference, and is required only for a suite that
  declares none.

### Declaring types

```
// cases/user.serify
type Address = {
  street: string,
  zip:    uint32,
}

type User = {
  user_id:  uint64,
  username: string,
  score:    float32,
  tags:     list<string>[..8],   // at most eight
  address:  Address,             // a declared type: a nested struct
  nickname: option<string>,
  status:   Status,
}

type Status  = active | suspended | closed               // arms that carry nothing: an enum
type Channel = silent | sms(string) | push(uint64)      // a sum
```

`type Name = { field: type, … }` declares a record, `type Name = a | b(T)` a
sum, and `type Name = <type>` another name for a type. Type names start with an
uppercase letter, field and arm names with a lowercase one, and `//` starts a
comment. A trailing comma is allowed, and a sum may start with `|` so its arms
can go one per line.

### Field types

| Category          |                         Types                          |
|-------------------|--------------------------------------------------------|
| Unsigned          | `uint8` `uint16` `uint32` `uint64` `uint128`           |
| Signed            | `int8` `int16` `int32` `int64` `int128`                |
| Float             | `float32` `float64` `float16` `bfloat16`               |
| Other             | `bool` `string` `bytes`                                |
| Unbounded         | `int`, `bits`                                          |
| List              | `list<T>` — variable length                            |
| Fixed-length list | `list<T>[N]`                                           |
| Option            | `option<T>` — a value or `null`                        |
| Map               | `map<K, V>` — `K` of any type                          |
| Set, bag          | `set<T>`, `bag<T>` — order free; a set's elements distinct |
| Ordered map       | `omap<K, V>` — the entry order is part of the value    |
| Declared type     | its name (e.g. `Address`)                              |

Containers nest freely: `map<string, list<uint32>>`, `option<Address>`,
`list<uint8>[16]`, and so on. A type may refer to itself
(`type Tree = { value: int32, children: list<Tree> }`) so long as it has a
finite value: `type Node = { next: Node }` is rejected, `{ next: option<Node> }`
is not.

Every library carries every kind above. A kind added later arrives one library
at a time, and a worker whose library lacks it answers that it does not, which a
suite declares as a `kind` gap (see [Testing formats](#testing-formats)).

### Refinements

A type can be narrowed with `[…]` and `~ /…/`. A case value outside it is a load
error, reported before any worker runs; refinements constrain the cases and
never reach the workers.

| Refinement | Example |
|---|---|
| an integer's value: a range, or a union of ranges | `uint8[0..100]`, `uint32[0..0xD7FF, 0xE000..0x10FFFF]`, `int64[..-1]` |
| a length: of a string (in Unicode characters), bytes, bits, a list, set, bag, map or omap | `string[1..64]`, `bytes[32]`, `bits[..2048]`, `map<string, uint8>[1..]` |
| a pattern the whole string must match ([RE2](https://github.com/google/re2/wiki/Syntax)) | `string[3] ~ /[A-Z]+/` |
| no NaN and no infinity | `float64[finite]` |

A bound can be written as a power, `2^64-1` or `-2^63`. An alias carries its
refinement to every use (`type Pct = uint8[0..100]`), and a use can narrow it
further (`Pct[0..50]`).

The language is specified in full in [`docs/spec/idl.md`](docs/spec/idl.md).
The constructs no library carries yet — tuples, empty records, `never` — are
rejected by name rather than reported as unknown.

### Writing a test

```
// cases/user.serify, below the types
test User {
  formats: binary(bytes), json(semantic)   // each format names its comparison oracle:
                                           //   bytes    — compared byte-for-byte
                                           //   semantic — compared by decoded value
  /// an ordinary account
  case basic = {
    user_id:  42,
    username: "Alice",
    score:    3.14,
    tags:     ["admin", "user"],
    address:  { street: "Main St", zip: 10001 },
    nickname: null,
    status:   active,
  }
}
```

A `///` comment above a case is its description. Each case has a name, and its
**global id is `type/format/case`** (e.g. `user/binary/basic`) — the format is
part of it because the same case runs once per format (a case that only rejects
bytes, below, runs in the formats it has bytes for). That id is what appears
in the report and is sent to the workers as the request `id`.

### Writing values

A value is read against its type, so the type decides what a bare word means:

| Type                       | How to write it           |             Example                                 |
|----------------------------|---------------------------|-----------------------------------------------------|
| integers (any width)       | decimal, `0x` hex, or a power | `amount: 170141183460469231731687303715884105727`, `max: 2^64-1`, `mask: 0xff` |
| `float32` / `float64`      | a number, `nan`, `inf`, `-inf` | `score: 3.14`, `zero: -0.0`                     |
| `bool`                     | `true` / `false`          | `active: true`                                      |
| `string`                   | `"…"` (escapes `\"` `\\` `\n` `\t` `\u{263A}`) | `username: "Alice"`             |
| `bytes`                    | `0x` and two hex digits a byte, or a list of 0..255 | `digest: 0x00ff`, `pin: [0xde, 173]`, empty `[]` |
| `bits`                     | a string of `0` and `1`   | `flags: "101100000001"`                             |
| `list<T>` / `list<T>[N]`   | `[…]`                     | `counts: [1, 2, 3, 4]`                              |
| `option<T>`                | the value, or `null`; `some(…)` where a nested option needs it | `nickname: null`; `some(null)` is some(none) |
| record                     | `{ field: value, … }`     | `address: { street: "x", zip: 1 }`                  |
| `map<K, V>`                | `{ key: value, … }`, keys written as values of `K` | `scores: { "math": 95 }`, `seen: { 7: true }` |
| an arm that carries nothing | the arm's name           | `status: active`                                    |
| an arm with a payload      | `arm(value)`              | `channel: sms("hi")`                                |

A mistake is reported with its position: `cases/user.serify:14:15: value 300 out
of range for uint8`.

### Deriving a case

A case that differs from an earlier one in a few fields says only those:

```
  case renamed = basic with { username: "Bob", nickname: "b" }
```

`basic` must be an earlier case of the same test, and each field named must be
one `basic` sets; the fields are replaced whole.

### Expected bytes

By default a worker's bytes are compared with the reference worker's, which
cannot catch a mistake every worker shares. A case can pin down the bytes a
format must produce, written by hand below the case:

```
  case basic = { id: 42, name: "Ada", active: true }
    expect binary {
      u32le 42       // id
      u32le 3        // name length in bytes
      utf8 "Ada"     // name
      01             // active: bare hex
    }
    expect json { utf8 '{"active":true,"id":42,"name":"Ada"}' }
```

A bare word is hex (`2a000000`); a primitive is a type and a value: `u8`/`i8`,
`u16le` … `i128be`, `f32le`/`f64be` (with `nan`, `inf`, `-inf`) and `utf8`
(`"…"` with the usual escapes, or `'…'` taken literally). Every worker decodes
these bytes instead of the reference's, and under the `bytes` oracle every
worker, the reference included, must produce them. A mismatch is reported
against the line of the block where it starts, by that line's comment.

A case with no value holds bytes that every decoder must reject instead:

```
  case truncated
    reject binary {
      u32le 42       // id
      u32le 3        // name length
      utf8 "Ad"      // two of the three bytes
    }
```

It runs only in the formats it has bytes for, and only its deserialize round. A
worker passes by answering with an error; decoding the bytes to a value fails,
and so does crashing or hanging. A crash also ends that worker's run, and its
later results name the case it died on. See
[`docs/spec/expected-bytes.md`](docs/spec/expected-bytes.md).

### Testing formats

Every test **must name its formats** explicitly (there is no implicit default —
a test with cases but no `formats:` line is rejected at load time), each must be
declared with `format` in `.serify`, and **every format must name its oracle** —
`bytes` to compare the serialized bytes, `semantic` to compare the decoded
value. That is mandatory too, and for
the same reason: it decides whether a disagreement between two workers is a
failure or is allowed wire freedom, which is not something to leave implicit.

A format whose output cannot be read back, such as a hash, is marked
`one_way`: `ssz_root(bytes, one_way)`. Its cases are only serialized, against
the reference's bytes or the case's `expect` block, so a worker registers only a
serializer for it.

Each worker is re-bound once per format and its cases run again under that
format, so a single run compares every language for each format. A worker that
doesn't implement a type or format reports it as skipped, and that **fails the
run** unless the suite declares the gap, with a reason, in a `gaps` block. A
declared gap reads `GAP` in the table and is listed apart from the passes:

```
gaps elixir {
  case Telemetry.float_nan: "a BEAM float is always finite"   // never sent to this worker
  format Customer.json: "no JSON library in this worker yet"
  type Ledger: "…"                // every format, both directions
  deserialize Order: "…"          // one direction of a type
  kind int: "…"                   // every type holding a kind the worker's library lacks
}
```

A worker's library that lacks a kind says so when it is bound to a type holding
it, before any case runs, and every case of that type is a skip that a `kind`
gap (or a gap for the type) must declare.

A `case` gap is for a value the language cannot hold. Each worker's library
reports, when it starts, its **domain** for each scalar it cannot hold whole (a
BEAM float: `float64[finite]`), and before any case runs serify checks every
case value against every worker's domain. A value outside one stops the run,
naming the case, the field and the language, unless its case is declared a gap
for that language; a `case` gap whose values the language can hold stops it too.

A worker that is expected to fail some tests lists them in a `known_failures`
block; each becomes XFAIL, and one that passes after all becomes XPASS (for the
cases a run generates, see [Known failures of generated
cases](#known-failures-of-generated-cases)):

```
known_failures python {
  Order.json.max_id: "json loses precision above 2^53; fix tracked in #12"
}
```

The reference worker cannot declare gaps: every other worker is compared
against it.

Note that byte-for-byte parity across languages only holds for formats with a
fully-specified wire layout — that is what the `bytes` oracle asserts. Text formats
like JSON often differ between implementations (float formatting, whitespace), and
any type holding a `map<K,V>` differs by construction, since a map is unordered
and workers do not sort it. Those want the `semantic` oracle, which compares the
decoded value instead. See `docs/protocol.md` § Comparison oracles.

### Sum types

A sum's value is *exactly one* of its arms. An arm without a payload is written
as its bare name; one with a payload is written `name(T)`:

```
type Money   = { currency: string, amount_minor: int64 }
type Channel =
  | silent             // no payload
  | sms(string)        // a scalar payload
  | push(uint64)
  | invoice(Money)     // a record payload
type Notification = { notification_id: uint32, channel: Channel, urgent: bool }
```

Referenced from a record, a sum **is** the field's type — there is no wrapping
struct, and the arm sits directly at `channel`. A sum whose arms all carry
nothing is an enum: on the wire it travels as a unit arm does, and a worker's
code gets just the arm's name.

A sum can be tested on its own, and its cases are then arms:

```
test Channel {
  formats: binary(bytes)
  case pushed = push(12345)
  case quiet = silent          // an arm with no payload is written bare
}
```

The bind schema is the type under test itself, so a tested sum travels bare,
with no field around it. Its model is the language's own sum type where the
library has a model binding for one: a Rust `enum`, a Java `sealed interface`, a
C# record hierarchy, or, in Go, a `serify.Converter` for the whole type whose
carrier is the `*serify.Variant`. Otherwise the format's functions take the
value itself: a `Variant` in Python, Node, Elixir, PHP and Go, and in C++ through
the `FormatPair`'s `serialize_variant` / `deserialize_variant`. The tag ordinal
is **not** on the wire — only the name is — so each worker chooses its own byte
encoding for the tag, usually the declaration order.

Do **not** model a sum as a `kind` tag plus flat payload fields: every inactive
field then needs a default on the round-trip, and nothing stops a case from
setting a payload that does not belong to the declared tag.

A `sum` binds onto whatever sum type the language already has, so six of the
nine need **nothing declared** — the binding reads the arms off the type itself:
a Rust `enum`, a Java `sealed interface`, a Python union of dataclasses, a PHP
property union type, a C# `abstract record` hierarchy, an Elixir tagged tuple.
The three that cannot be introspected name their arms instead: C++
`SERIFY_SUM(T, "a", "b")` (no reflection), Node `@Serify.sum([A, B])` (union
types are erased at runtime), Go a `serify.Converter` (implementations of an
interface cannot be enumerated).

All nine share one arity rule: **0 fields → unit variant, 1 field → that value is
the payload, N fields → the payload is a struct**; tags are the arm's type name
in snake_case. See `examples/appdata/*/notification.*` for a worked example per language.

## Audit mode

Pass `--audit` to `serify run` to enable unsafe-behaviour detection inside every worker. The runner sends `"audit": true` in the bind message; each worker library then runs additional checks and reports findings as **warnings** (not failures — they appear in the report with status `WARN` and do not cause a non-zero exit).

Six unsafe behaviours are detected:

| Detection | How |
|-----------|-----|
| **Serialize mutation** | Snapshot FieldMap before serialization, compare after |
| **Serialize instability** | Call serializer twice, compare hex output |
| **Output zero-copy** | XOR-flip the returned buffer, re-extract the model, compare |
| **Deserialize zero-copy** | XOR-flip input buffer after deserialization, check which FieldMap entries change |
| **Input-buffer mutation** | Snapshot buffer before deserialization, compare after |
| **Deserialize instability** | Re-deserialize from a fresh clone of the input, diff FieldMaps |

All 9 worker libraries (Go, Rust, Python, Node, C#, C++, Java, Elixir, PHP) implement these. Output zero-copy is the one exception: it only applies where a model field can view part of the output buffer, so Elixir and PHP omit it (their binaries and strings cannot), and C++ reports it through a `BytesView` or `std::string_view` model field.

Elixir and PHP carry none of these risks: a BEAM term is immutable and a PHP string is a value, so a serializer cannot edit its caller's data and a decoded field cannot keep viewing the input. Audit runs on them too and has nothing to find.

### A worked example

[`examples/audit/`](examples/audit/) is what this looks like on plausible code
rather than on a table. Three codecs share one byte layout, so a conformance run
passes all three and cannot tell them apart:

```bash
serify run          --cases examples/audit/cases examples/audit/go examples/audit/rust
#   → 48 PASS, WARN: 0

serify run --audit  --cases examples/audit/cases examples/audit/go examples/audit/rust
#   → 48 PASS, WARN: 12, still exit 0
```

The two findings are deliberately different in kind. One codec aliases the
buffer it decodes from — a real optimization, and a lifetime constraint the
format cannot express. The other scrubs the caller's payload while serializing
it, which is simply a bug. Its README walks through both, plus why the same
unsafe code is silent on some cases and not others.

The Go worker there registers an ordinary struct with ordinary methods: audit
does not require you to drop down to a `FieldMap` to be checked.

## `serify validate`

```bash
serify validate                        # validate ./cases
serify validate --cases examples/appdata/cases # validate a named directory
serify validate --cases examples/appdata/cases examples/appdata/go   # also detect a worker
```

Checks a suite without running workers: its `.serify` declarations (names, refinements, what the protocol can carry), every test's formats, every case's value against its type and refinements, and its gaps and known failures. Useful as a pre-commit check.

Positional arguments are **worker directories**, exactly as in `serify run`; the case directory is named with `--cases`. Passing a case directory positionally is rejected with a message pointing at the flag.

## `serify import ssz`

Writes a suite from Ethereum's consensus specs and the `ssz_static` vectors of
[consensus-spec-tests](https://github.com/ethereum/consensus-spec-tests), for one
preset and fork:

```bash
serify import ssz --specs consensus-specs \
  --tests consensus-spec-tests/tests/minimal/phase0/ssz_static \
  --preset minimal --fork phase0 --reference go --out cases
```

The types come from the specs' `class X(Container)` definitions, with each custom
type and preset constant resolved (`List[Validator, VALIDATOR_REGISTRY_LIMIT]` →
`list<Validator>[..1099511627776]`). Each vector becomes a case: its
`value.yaml` the value, its `serialized.ssz_snappy`, decompressed, the bytes the
`ssz` format must produce, and its `roots.yaml` the bytes of the one-way
`ssz_root` format, its `hash_tree_root`. `--type` (repeatable) imports only the
types named and what they use. All of phase0 under the minimal preset is 27
types and 3,321 cases.

## Generated cases

`serify run` can add cases of its own, so workers are compared on values and
bytes no one wrote down. Nothing is written to disk: the same `--seed` (1 by
default) repeats a run's cases, and a generated case that fails is shown in the
report as a suite would write it, to paste into the suite and keep.

```bash
serify run --ref rust --random 200 --malformed 20000 --seed 7 workers/rust workers/node
```

`--type` (repeatable) tests only the types named, which keeps a run of large
types short.

### Random values

`--random N` adds `random_1` … `random_N` to the cases of each type. Each value
is drawn from its type and every refinement on it. Integers favour the edges of
their range and come in every magnitude, not only uniform ones (a uniform
`uint64` is almost never below 2^53). Floats include ±0, NaN, the infinities,
subnormals and the largest finite value, unless a refinement says `[finite]`. A
string, bytes, bits, list, set, bag or map is at most `--max-len` long (16 by
default) where its type allows; a fixed length is kept. A recursive type stops
growing past a few levels. A string with a pattern cannot be drawn yet.

The values carry no expected bytes, so the reference worker's output is what
every other worker is held to. They are drawn inside what every worker's
library can hold, as its ping reports (Elixir's floats have no NaN or infinity,
for one), so they never need case gaps. A test block with no cases of its own
is tested on random values alone.

A random value that fails is shrunk: the first that fails for each type,
format, worker and operation is replaced, in the report, by the simplest value
found that fails the same way, the same worker failing the same operation.
serify records every choice that drew the value and tries shorter and smaller
choices, as [Hypothesis](https://hypothesis.works) does: collections lose
elements, integers move toward 0, strings get shorter, options become `null`,
sums take their first arm. Every value tried is one the generator could have
drawn, so it fits the type and its refinements. `--shrink` caps the values
tried (1000 by default; 0 turns shrinking off):

```
[user/binary/random_3 / go / serialize]
  ...
  to keep this case, add it to the suite's test block:
    case random_3 = { id: 3714392018, name: "Ҿ", active: true }

  shrunk, in 93 checks, to a simpler case that fails the same way:
  ...
    to keep this case, add it to the suite's test block:
      case random_3 = { id: 1000, name: "\u{a0}", active: true }
```

Probes are not shrunk: each is already one change away from a case's bytes.

### Malformed bytes

`--malformed N` probes each type, in each format that is read back, with up to
N byte strings one change away from the bytes its cases decode from. One change
is a bit flipped, a byte set to `00` or `ff`, a 4-byte word set to 0,
`ffffffff`, the length or one past it, the bytes cut short, a byte removed, or a
`00` byte added. serify tries every change of the shortest encoding first, then
of the next shortest, and samples the encoding the budget runs out in. Each
probe sends a whole byte string to every worker, so short encodings are the
cheap ones: with `--random`, a small `--max-len` makes more of them.

Every worker decodes each probe, and the reference's verdict is what the others
are held to:

- bytes the reference rejects, every decoder must reject;
- bytes the reference accepts and writes back unchanged, every decoder must
  decode to the same value;
- bytes the reference accepts but writes back otherwise are a warning on the
  reference, since a decoder of a format compared by its bytes should reject
  them; the others may reject them, or decode them to the same value.

The probes are `malformed_1`, `malformed_2`, …; a failing one names the case its
bytes came from and the change made to them. The terminal table gives each
type's random values and probes one row each, with the worst status among them.

### Known failures of generated cases

A generated case's number picks other bytes under another seed or budget, so a
known failure cannot name one. It names the kind instead, `random` or
`malformed`, and covers every case of that kind of the type in that format:

```
known_failures python {
  Order.binary.malformed: "accepts trailing bytes; fix tracked in #31"
}
```

Each of those cases the worker fails is an XFAIL, and one it passes is a PASS.
When the run generated cases of the kind and the worker failed none of them,
the declaration is one XPASS. It covers every failure of that kind of the
type in that format, so a new bug there goes unreported while it stands: run
once without it to see them all. `random` and `malformed` are not case names a
suite may use.

## Protocol

The NDJSON wire protocol is documented in [`docs/protocol.md`](docs/protocol.md).

## Local CI

```bash
# Run the full CI pipeline locally (requires Docker)
act

# Run a single job
act -j test-go
act -j conformance --matrix language:rust
```

## Acknowledgments

- Got this idea from [Apache Iggy](https://github.com/apache/iggy)
- Implementation inspired by [Protobuf Conformance Tests](https://github.com/protocolbuffers/protobuf/blob/main/conformance/README.md)
- And thanks to whoever read this far!
