# 0005: Check RPC Arguments Against Their Ard Types

## Status

Accepted. Amended by [0018](./0018-send-fixed-width-numbers-as-json-numbers.md), which checks fixed-width numbers against their widths.

## Context

RPC arguments arrive as JSON from code dope doesn't control: the generated client, but also scripts, tests, and attackers. Decoding them with Go's `encoding/json` into the generated argument structs alone was too lenient:

- Missing and `null` fields were zero-filled, so a required `Str` became `""`.
- Any integer was accepted for an enum. Ard's exhaustive `match` then misreads an out-of-range discriminant.
- Duplicate keys silently kept the last value.
- Field names matched case-insensitively (`"Title"` filled `title`).
- Errors were reported in Go terms, not in terms of the procedure's Ard types.

`encoding/json` can't be made strict from the outside. Ard's `Maybe.UnmarshalJSON` decodes its payload with a fresh `json.Unmarshal`, so `Decoder.DisallowUnknownFields` stops applying at every `T?`, and every top-level argument is a `T?` in the generated struct. `encoding/json/v2` was still behind `GOEXPERIMENT=jsonv2`. (Amended: since Ard 0.49.1, `Maybe` decodes with the caller's decoder, so `DisallowUnknownFields` does reach inside `T?`. The other problems above remain, and unknown input is dropped rather than rejected, so the decision stands.)

The first strict design rejected unknown arguments and fields too. The user changed that: unknown input is dropped, so a client and server can change an API gradually.

## Decision

`dope gen` writes a schema of every procedure's parameter types, taken from AIR, into `gen/rpc.ard`. The generated handler calls `dope::decode_args` (or `decode_query_args` for subscriptions), which checks the JSON against the schema in Go (`ffi/rpcargs`) and only then decodes it with `encoding/json`.

- **Rejected with 400:** malformed JSON; a value of the wrong type at any depth; a missing or `null` value for a type that isn't `T?`; an enum discriminant outside the enum's variants; duplicate arguments, fields or map keys; a non-integer key in `[Int: V]`; invalid base64 for `[Byte]`; numbers an `Any` can't hold.
- **Accepted:** `T?` values may be omitted or `null`. An empty body means no arguments.
- **Dropped:** unknown arguments and struct fields. They are removed before decoding, so field names are case-sensitive: `"Title"` is an unknown field, not `title`.
- **Errors** are `{"error": message, "path": path}` with status 400. `message` names the value and what was expected (`todo.priority: expected Priority (0, 1 or 2), got 7`). `path` locates it and is left out when the body as a whole is wrong. The generated client throws `RpcError` with `status` and `path`; subscriptions report the same 400 to `onError`.
- The first problem is reported, not all of them.
- Domain errors are unaffected: they stay typed `{"err": ...}` values ([0004](./0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md)).

Every procedure gets an argument struct, including procedures without parameters, so every call is checked the same way.

## Alternatives Considered

- **`encoding/json` with `DisallowUnknownFields`.** Doesn't reach inside `T?` values (before Ard 0.49.1), and doesn't fix zero-filling or enum ranges.
- **`encoding/json/v2`.** Not available without an experiment flag.
- **Rejecting unknown arguments and fields.** The first design; replaced by dropping them for gradual API changes.

## Consequences

- A procedure receives only values its Ard types describe. Enums are always valid variants.
- Error messages are stable, path-aware, and in Ard terms, usable in forms and logs.
- Clients may send arguments a server doesn't take yet, or no longer takes. A misspelled optional argument is silently dropped rather than reported.
- Each body is parsed twice, once to check and once to decode. Bodies are bounded by Dram (1 MiB by default).
- The schema format is internal to dope and can change with any release, since the CLI and library are released together ([0009](./0009-release-the-cli-and-library-under-one-version.md)).

## Related

- [docs/rpc.md](../rpc.md#bad-input)
- [docs/internals.md](../internals.md)
- [0003: Define RPC Procedures by Convention and Type the Client from the Compiler](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)
