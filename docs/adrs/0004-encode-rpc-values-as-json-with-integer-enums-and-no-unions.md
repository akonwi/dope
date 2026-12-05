# 0004: Encode RPC Values as JSON with Integer Enums and No Unions

## Status

Accepted. Amended by [0018](./0018-send-fixed-width-numbers-as-json-numbers.md), which adds Ard's fixed-width numbers (`Int64` and others) as JSON numbers. Amended by [0020](./0020-name-wire-types-by-module-namespace.md), which names wire types by their module's namespace.

## Context

RPC procedures ([0003](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)) exchange JSON with browser code. Ard values encode through Go's JSON support (Ard ADR 0064 adds `#json` field attributes), and dope has to decide which Ard types may cross the wire and how each appears in JSON and TypeScript.

What Ard's encoding gives:

- Enums encode as their integer discriminants.
- `T?` encodes as the value or `null`; `#json(omit: none)` leaves an absent field out.
- A union encodes as its active member alone, untagged, so a client can't tell the members apart. Unions and `Result` values encode but don't decode.
- Generic struct instances such as `Page<Todo>` have concrete fields in AIR, with a link to the generic definition.
- Types may come from dependency packages, which AIR lowers under internal module paths; the checker can map those back to the path the app imports them by, but only for packages the app depends on directly.

A tagged union encoding was prototyped in dope and then removed.

## Decision

| Ard | JSON | TypeScript |
|---|---|---|
| `Int`, `Float64` | number | `number` |
| `Str`, `Bool` | string, boolean | `string`, `boolean` |
| `[T]`, `[Str: V]`, `[Int: V]` | array, object | `T[]`, `Record<string, V>` |
| `[Byte]` | base64 string | `string` |
| `Any` | any JSON value | `unknown` |
| `T?` | value or `null` | `T \| null`; an optional property as an argument |
| `#json(omit: none)` field | absent when none | `field?: T` |
| struct | object, honoring `#json` | `interface` |
| generic struct instance `Page<Todo>` | object | `interface Page<T>`, used as `Page<Todo>` |
| enum | integer discriminant | a union of the integers, plus a `const` object of names |
| union | not supported | |

Procedure results are wrapped: `{"ok": value}`, `{"ok": null}` for `Void`, and `{"err": error}` for the error of a `T!E` function. Domain errors are values with status 200, not HTTP errors. The client unwraps plain results (`Promise<T>`) and returns `T!E` results as `{ ok: T } | { err: E }`, which TypeScript narrows.

- **Enums stay integers.** The generated client exports a frozen object of names (`Priority.high`) so browser code doesn't use bare numbers.
- **Unions are rejected** everywhere, as parameters and results, with an error suggesting the alternative: a struct with a kind field (an enum) and the fields every kind needs.
- **Generic structs** are allowed with concrete type arguments. The client declares each generic definition once.
- **Dependency types** are allowed. `gen/rpc.ard` imports them by the alias the app's `ard.toml` gives their package. A type from a package the app doesn't depend on directly can be returned but not taken as a parameter, because the generated argument struct can't name it.
- Map keys must be `Str` or `Int`. Private structs and enums, functions, and other types that can't round-trip are rejected.

## Alternatives Considered

- **Tagged unions.** A dope-side encoder that tagged each member was built and removed. It added machinery to the server and the client, for a shape a struct with a kind field expresses with a plainer TypeScript API. Ard itself has no tagged JSON encoding for unions.
- **Enums by name.** Considered; integers were kept. They are what Ard encodes, so the server needs no custom encoding.

## Consequences

- An app's wire types are ordinary Ard types; most need no annotations.
- Enum values are positional. Reordering or inserting enum variants changes the wire values, which breaks clients built against the old order.
- APIs that would use a union model it as a struct with a kind enum.
- Server and client agree on field names through `#json`; renaming a field without `#json(name: ...)` changes the wire format.

## Related

- [docs/rpc.md](../rpc.md)
- [0005: Check RPC Arguments Against Their Ard Types](./0005-check-rpc-arguments-against-their-ard-types.md)
- [Ard ADR 0064: Add JSON struct-field attributes](https://github.com/akonwi/ard/blob/main/docs/adrs/0064-add-json-struct-field-attributes.md)
