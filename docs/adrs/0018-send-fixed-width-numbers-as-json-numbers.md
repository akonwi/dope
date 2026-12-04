# 0018: Send Fixed-Width Numbers as JSON Numbers

## Status

Accepted. Amends [0004](./0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md) and [0005](./0005-check-rpc-arguments-against-their-ard-types.md).

## Context

Besides `Int`, `Float64` and `Byte`, Ard has fixed-width numbers for Go interop ([Ard ADR 0072](https://github.com/akonwi/ard/blob/main/docs/adrs/0072-tier-numeric-conversions-by-lossiness.md)): `Int8`, `Int16`, `Int32`, `Int64`, `Uint`, `Uint8`, `Uint16`, `Uint32`, `Uint64`, `Uintptr` and `Float32`. Go APIs hand them out, such as `os.FileInfo`'s `Int64` size. [0004](./0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md)'s table left them out, so `dope gen` rejected them as parameters and results, and apps converted to `Int` at every procedure.

`Int` already crosses the wire: it is Go's `int`, 64 bits wide on 64-bit platforms, encoded as a JSON number, typed `number` in TypeScript, and checked as a 64-bit integer on input. A JavaScript `number` holds integers exactly only up to 2^53, so `Int` values beyond that already lose precision in the browser.

## Decision

- `Int8`, `Int16`, `Int32`, `Int64`, `Uint`, `Uint8`, `Uint16`, `Uint32`, `Uint64` and `Float32` cross the wire as JSON numbers, typed `number` in TypeScript, like `Int` and `Float64`, in any position `Int` can take except map keys (still `Str` or `Int`).
- `[Uint8]` is the same Go type as `[Byte]`, so it is a base64 string, typed `string`.
- `Uintptr` stays rejected: it is a pointer as an integer, with no meaning to another process.
- Arguments are checked against each type's width ([0005](./0005-check-rpc-arguments-against-their-ard-types.md)): an out-of-range value, a fraction for an integer type, or a negative for an unsigned one is a 400 naming the type, e.g. `size: expected Int64, got 1.5`. `Float32` rejects values beyond its range. The rpc schema gets a kind per type.
- The guide says that integers beyond 2^53 lose precision in JavaScript, for `Int` as much as `Int64`, and that such values (64-bit IDs) should be sent as `Str`.

## Alternatives Considered

- **`bigint` in TypeScript.** `JSON.parse` can't produce a `bigint`, so the client would need its own JSON parser for the affected fields, and `Int` would still be a `number`.
- **Strings on the wire.** Exact, but a different wire form from `Int`, and Go's encoder only quotes numbers through a `,string` struct tag that Ard has no attribute for.
- **Only `Int64`.** The other widths have the same encoding and need only their range checks, so leaving them out would keep the same conversion chore for no gain.
- **No range check.** An out-of-range value would pass the check and fail in `encoding/json`, which dope treats as an out-of-date schema (a 500), not bad input.

## Consequences

- Values from Go APIs can be returned and taken without conversions.
- Precision past 2^53 is the app's concern, as it already was for `Int`.
- The rpc schema has more kinds; it is internal and versioned with dope ([0009](./0009-release-the-cli-and-library-under-one-version.md)).

## Related

- [docs/rpc.md](../rpc.md#types-on-the-wire)
- [0004: Encode RPC Values as JSON with Integer Enums and No Unions](./0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md)
- [0005: Check RPC Arguments Against Their Ard Types](./0005-check-rpc-arguments-against-their-ard-types.md)
