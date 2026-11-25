# 0006: Push Live Updates Through In-Process Hubs

## Status

Accepted

## Context

Pages and browser code both need to see changes made elsewhere: another tab, another user, a background task. Datastar applies patches sent over a server-sent event stream, and Dram serves those streams. Browser code using the RPC client ([0003](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)) only heard from the server when it asked.

Ard's channels and `select`, including `time::After` and a stream's `done()` receiver (Dram ADR 0005), are enough to build a publish/subscribe point in Ard with no Go glue.

## Decision

### Hubs

`live::Hub` is a broadcast point. `publish()` wakes every subscriber and increments the hub's `revision()`. Each subscriber has a one-slot channel, so bursts of publishes coalesce into one pending wake-up and a slow subscriber never blocks the publisher. Copies of a hub share its subscribers.

A hub carries no payload. Subscribers re-read the state they show. Hubs are meant to live in the domain module next to the state they guard, so every change, from a Datastar route or an RPC call, publishes to the same hub.

### Datastar streams

`live::stream(request, response, hub, render)` keeps an event stream open, calls `render` now and after every publish, and sends a keepalive comment every 15 seconds. It ends, and unsubscribes, when `render` reports the client gone, when the request context ends, or when the server drains (Dram ADR 0005). Datastar reconnects.

### Typed subscriptions

An rpc function returning `live::Watch<T>` (built with `live::watch(hub, compute)`) is a subscription instead of a one-shot call. The generator recognizes `Watch` by its AIR type, a generic instance of dope's `live::Watch`, not by name.

- It is served at `GET /_rpc/<module>.<function>?args=<JSON>`, so the client can use `EventSource`, which reconnects after network drops.
- The server sends the current value as a JSON `value` event on every (re)connect and after every publish. Encoding failures are a `failure` event.
- Arguments are checked like POST arguments ([0005](./0005-check-rpc-arguments-against-their-ard-types.md)).
- The generated method takes `(args, onValue, options?)` and returns an unsubscribe function.

`EventSource` can't set headers, so subscriptions are plain GETs without the JSON content-type guard POST procedures have ([0013](./0013-layer-csrf-guards-on-drams-secure-defaults.md)). A watch must not change state.

## Consequences

- Datastar pages and RPC clients observe the same changes, whichever side made them.
- Each subscriber recomputes its view after a publish. Intermediate states during a burst may be skipped; the last one is always delivered.
- Hubs live in one process. An app running several instances doesn't propagate publishes between them. Backing a hub with an external broker (for example Postgres `LISTEN/NOTIFY` or Redis) is not part of dope.
- Each open stream holds a connection and a goroutine for its lifetime.

## Related

- [docs/live.md](../live.md)
- [Dram ADR 0005: Add a Server Lifecycle and Observers](https://github.com/akonwi/dram/blob/main/docs/adrs/0005-add-server-lifecycle-and-observers.md)
- [Ard ADR 0032: Select on Channels](https://github.com/akonwi/ard/blob/main/docs/adrs/0032-select-on-channels.md)
