# 0022: Decode Datastar Signals Into Fresh Values

## Status

Accepted.

## Context

`read_signals` decodes into the caller's mutable value. A field type error
can leave that value partially updated, even though decoding failed.

## Decision

Add `ds::decode_signals<T>(request)` for new code. It decodes into a fresh
value with the same GET/DELETE query and other-method body semantics, and
returns no value on error. It rejects top-level JSON `null`. Keep
`read_signals` for in-place updates where omitted fields should retain
caller-provided defaults, and keep `signals` as the attribute builder.

## Consequences

Callers of the typed helper cannot accidentally use a partial value. A
fresh decode leaves omitted fields at their zero values, so apply defaults
and validate required fields in application code.

## Related

- [HTML and Datastar](../html-datastar.md#signals)
